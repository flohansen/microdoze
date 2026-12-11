package instrumentation_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/flohansen/microdoze/v2/instrumentation"
	"go.opentelemetry.io/contrib/bridges/otelslog"
)

func Example() {
	ctx := context.Background()

	shutdown, err := instrumentation.New(ctx)
	if err != nil {
		panic(err)
	}
	defer shutdown(context.WithoutCancel(ctx))
}

// A typical service sets up instrumentation first, runs until it receives a
// signal, and flushes pending telemetry on the way out. The shutdown context
// is detached from ctx, which is already cancelled at that point.
func ExampleNew() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	shutdown, err := instrumentation.New(ctx)
	if err != nil {
		slog.Error("failed to set up instrumentation", "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := shutdown(context.WithoutCancel(ctx)); err != nil {
			slog.Error("failed to shut down instrumentation", "error", err)
		}
	}()

	slog.InfoContext(ctx, "service started")
	<-ctx.Done()
}

// The handler can be used without [instrumentation.New], for example to log
// to stderr in a plain text format.
func ExampleNewLoggerHandler() {
	logger := slog.New(instrumentation.NewLoggerHandler(&instrumentation.LoggerConfig{
		Level:  slog.LevelDebug,
		Format: instrumentation.LogFormatPlain,
		Writer: os.Stderr,
	}))

	// Inside a span, trace_id and span_id are added at the top level, even
	// when the logger has groups.
	logger.WithGroup("request").Debug("handled", "status", 200)
}

// Integrations attach what they know about a unit of work to its context, and
// every record logged with that context carries it. Here a message consumer
// adds messaging attributes; the gRPC interceptor does the same for calls.
func ExampleContextWithAttrs() {
	slog.SetDefault(slog.New(instrumentation.NewLoggerHandler(nil)))

	consume := func(ctx context.Context, topic, partition string) {
		ctx = instrumentation.ContextWithAttrs(ctx,
			slog.String("messaging.system", "kafka"),
			slog.String("messaging.destination.name", topic),
			slog.String("messaging.destination.partition.id", partition),
		)

		// Both records carry the messaging attributes, at the top level even
		// inside the group.
		slog.InfoContext(ctx, "message received")
		slog.Default().WithGroup("order").InfoContext(ctx, "order stored", "id", 42)
	}

	consume(context.Background(), "orders", "3")
}

func ExampleNewLoggerConfig() {
	os.Setenv("LOG_LEVEL", "debug")
	os.Setenv("LOG_FORMAT", "plain")
	defer os.Unsetenv("LOG_LEVEL")
	defer os.Unsetenv("LOG_FORMAT")

	cfg := instrumentation.NewLoggerConfig(instrumentation.WithFromEnv())

	fmt.Println(cfg.Level)
	fmt.Println(cfg.Format == instrumentation.LogFormatPlain)
	// Output:
	// DEBUG
	// true
}

// The signal-specific protocol variable wins over OTEL_EXPORTER_OTLP_PROTOCOL.
func ExampleWithFromEnv() {
	os.Setenv("OTEL_TRACES_EXPORTER", "otlp")
	os.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	os.Setenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "grpc")
	defer os.Unsetenv("OTEL_TRACES_EXPORTER")
	defer os.Unsetenv("OTEL_EXPORTER_OTLP_PROTOCOL")
	defer os.Unsetenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL")

	traces := instrumentation.NewTracerProviderConfig(instrumentation.WithFromEnv())
	metrics := instrumentation.NewMeterProviderConfig(instrumentation.WithFromEnv())

	fmt.Println(traces.Exporter == instrumentation.ExporterOTLP, traces.Protocol == instrumentation.ExporterProtocolGRPC)
	fmt.Println(metrics.Exporter == instrumentation.ExporterNone, metrics.Protocol == instrumentation.ExporterProtocolHTTP)
	// Output:
	// true true
	// true true
}

// A provider can be created without installing it globally, for example to
// trace a single component.
func ExampleNewTracerProvider() {
	ctx := context.Background()

	tp, err := instrumentation.NewTracerProvider(ctx, &instrumentation.TracerProviderConfig{
		Exporter: instrumentation.ExporterOTLP,
		Protocol: instrumentation.ExporterProtocolHTTP,
	})
	if err != nil {
		panic(err)
	}
	defer tp.Shutdown(context.WithoutCancel(ctx))

	ctx, span := tp.Tracer("example").Start(ctx, "work")
	defer span.End()

	slog.InfoContext(ctx, "doing work")
}

func ExampleNewMeterProvider() {
	ctx := context.Background()

	mp, err := instrumentation.NewMeterProvider(ctx, &instrumentation.MeterProviderConfig{
		Exporter: instrumentation.ExporterOTLP,
	})
	if err != nil {
		panic(err)
	}
	defer mp.Shutdown(context.WithoutCancel(ctx))

	requests, err := mp.Meter("example").Int64Counter("requests")
	if err != nil {
		panic(err)
	}
	requests.Add(ctx, 1)
}

// Records reach the provider through the slog bridge. Combine it with
// [instrumentation.NewLoggerHandler] to log locally as well.
func ExampleNewLoggerProvider() {
	ctx := context.Background()

	lp, err := instrumentation.NewLoggerProvider(ctx, &instrumentation.LoggerProviderConfig{
		Exporter: instrumentation.ExporterOTLP,
	})
	if err != nil {
		panic(err)
	}
	defer lp.Shutdown(context.WithoutCancel(ctx))

	logger := slog.New(slog.NewMultiHandler(
		instrumentation.NewLoggerHandler(nil),
		otelslog.NewHandler("example", otelslog.WithLoggerProvider(lp)),
	))
	logger.InfoContext(ctx, "exported and written to stdout")
}

// Providers created by hand can be shut down together.
func ExampleInstruments_Shutdown() {
	ctx := context.Background()

	tp, err := instrumentation.NewTracerProvider(ctx, nil)
	if err != nil {
		panic(err)
	}
	mp, err := instrumentation.NewMeterProvider(ctx, nil)
	if err != nil {
		panic(err)
	}

	err = instrumentation.Instruments{tp, mp}.Shutdown(ctx)
	fmt.Println(err)
	// Output: <nil>
}

func ExampleParseLogLevel() {
	for _, s := range []string{"debug", "WARN", "warning", "error", "unknown"} {
		fmt.Println(s, "=>", instrumentation.ParseLogLevel(s))
	}
	// Output:
	// debug => DEBUG
	// WARN => WARN
	// warning => WARN
	// error => ERROR
	// unknown => INFO
}

func ExampleParseLogFormat() {
	fmt.Println(instrumentation.ParseLogFormat("plain") == instrumentation.LogFormatPlain)
	fmt.Println(instrumentation.ParseLogFormat("json") == instrumentation.LogFormatJSON)
	fmt.Println(instrumentation.ParseLogFormat("") == instrumentation.LogFormatJSON)
	// Output:
	// true
	// true
	// true
}

func ExampleParseExporter() {
	fmt.Println(instrumentation.ParseExporter("otlp") == instrumentation.ExporterOTLP)
	fmt.Println(instrumentation.ParseExporter("none") == instrumentation.ExporterNone)
	fmt.Println(instrumentation.ParseExporter("console") == instrumentation.ExporterNone)
	// Output:
	// true
	// true
	// true
}

// "http/json" is not supported and falls back to gRPC.
func ExampleParseExporterProtocol() {
	fmt.Println(instrumentation.ParseExporterProtocol("http/protobuf") == instrumentation.ExporterProtocolHTTP)
	fmt.Println(instrumentation.ParseExporterProtocol("grpc") == instrumentation.ExporterProtocolGRPC)
	fmt.Println(instrumentation.ParseExporterProtocol("http/json") == instrumentation.ExporterProtocolGRPC)
	// Output:
	// true
	// true
	// true
}

func ExampleParseWriter() {
	fmt.Println(instrumentation.ParseWriter("stderr") == os.Stderr)
	fmt.Println(instrumentation.ParseWriter("") == os.Stdout)
	// Output:
	// true
	// true
}
