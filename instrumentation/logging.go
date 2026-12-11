package instrumentation

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
)

// LoggerConfig configures the handler returned by [NewLoggerHandler].
type LoggerConfig struct {
	// Level is the minimum level of records that are logged.
	Level slog.Level
	// Format selects how records are written; see [LogFormat].
	Format LogFormat
	// Writer receives the log output. If nil, [os.Stdout] is used.
	Writer io.Writer
}

// NewLoggerConfig returns a [LoggerConfig] with the given options applied in
// order, so later options win. Without options it returns the zero value.
func NewLoggerConfig(opts ...LoggerConfigOption) *LoggerConfig {
	c := &LoggerConfig{}
	for _, opt := range opts {
		opt.applyLoggerConfig(c)
	}
	return c
}

// LoggerConfigOption configures a [LoggerConfig]. [WithFromEnv] returns one.
type LoggerConfigOption interface {
	applyLoggerConfig(c *LoggerConfig)
}

// loggerConfigOptionFunc adapts a function to a [LoggerConfigOption].
type loggerConfigOptionFunc func(c *LoggerConfig)

func (fn loggerConfigOptionFunc) applyLoggerConfig(c *LoggerConfig) { fn(c) }

// LogFormat is the output format of the handler returned by
// [NewLoggerHandler].
type LogFormat int

const (
	// LogFormatJSON writes records with [slog.JSONHandler]. It is the zero
	// value, so an empty [LoggerConfig] logs JSON.
	LogFormatJSON LogFormat = iota
	// LogFormatPlain writes records with [slog.TextHandler].
	LogFormatPlain
)

// ParseLogFormat parses a [LogFormat], ignoring case. "plain" selects
// [LogFormatPlain]; anything else selects [LogFormatJSON].
func ParseLogFormat(s string) LogFormat {
	switch strings.ToLower(s) {
	case "plain":
		return LogFormatPlain
	default:
		return LogFormatJSON
	}
}

// ParseLogLevel parses a [slog.Level], ignoring case. "debug", "warn" or
// "warning", and "error" select [slog.LevelDebug], [slog.LevelWarn] and
// [slog.LevelError]; anything else selects [slog.LevelInfo].
func ParseLogLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// NewLoggerHandler returns a [slog.Handler] that writes records as configured
// by cfg. A nil cfg is treated as an empty [LoggerConfig]. Records logged with
// a context that carries a valid span get its trace_id and span_id, and
// records get the attributes added to their context with [ContextWithAttrs].
// Both are top-level attributes, even inside groups.
func NewLoggerHandler(cfg *LoggerConfig) slog.Handler {
	if cfg == nil {
		cfg = &LoggerConfig{}
	}
	if cfg.Writer == nil {
		cfg.Writer = os.Stdout
	}

	// Create the handler options and configure the log level.
	handlerOpts := &slog.HandlerOptions{Level: cfg.Level}

	// Create the logging handler using configured log format.
	var handler slog.Handler
	switch cfg.Format {
	case LogFormatPlain:
		handler = slog.NewTextHandler(cfg.Writer, handlerOpts)
	default:
		handler = slog.NewJSONHandler(cfg.Writer, handlerOpts)
	}

	// Add trace ids and attributes from the context to every log record.
	handler = newTraceHandler(handler)
	handler = newContextHandler(handler)
	return handler
}

// LoggerProviderConfig configures the provider returned by
// [NewLoggerProvider].
type LoggerProviderConfig struct {
	// Exporter selects where log records are exported to.
	Exporter Exporter
	// Protocol selects the transport when Exporter is [ExporterOTLP].
	Protocol ExporterProtocol
}

// NewLoggerProviderConfig returns a [LoggerProviderConfig] with the given
// options applied in order, so later options win. Without options it returns
// the zero value.
func NewLoggerProviderConfig(opts ...LoggerProviderConfigOption) *LoggerProviderConfig {
	c := &LoggerProviderConfig{}
	for _, opt := range opts {
		opt.applyLoggerProviderConfig(c)
	}
	return c
}

// LoggerProviderConfigOption configures a [LoggerProviderConfig].
// [WithFromEnv] returns one.
type LoggerProviderConfigOption interface {
	applyLoggerProviderConfig(c *LoggerProviderConfig)
}

// loggerProviderConfigOptionFunc adapts a function to a
// [LoggerProviderConfigOption].
type loggerProviderConfigOptionFunc func(c *LoggerProviderConfig)

func (fn loggerProviderConfigOptionFunc) applyLoggerProviderConfig(c *LoggerProviderConfig) { fn(c) }

// NewLoggerProvider returns a [sdklog.LoggerProvider] with the resource from
// [newResource]. With [ExporterOTLP] it exports records in batches over the
// configured [ExporterProtocol]; the exporter reads the remaining settings,
// such as the endpoint, from the standard OTEL_EXPORTER_OTLP_* variables.
// With [ExporterNone] or a nil cfg it exports nothing. The caller must call
// [sdklog.LoggerProvider.Shutdown] to flush pending records.
func NewLoggerProvider(ctx context.Context, cfg *LoggerProviderConfig) (*sdklog.LoggerProvider, error) {
	if cfg == nil {
		cfg = &LoggerProviderConfig{}
	}

	res, err := newResource(ctx)
	if err != nil {
		return nil, err
	}

	opts := []sdklog.LoggerProviderOption{
		sdklog.WithResource(res),
	}

	switch cfg.Exporter {
	case ExporterOTLP:
		exporter, err := newOTLPLogExporter(ctx, cfg.Protocol)
		if err != nil {
			return nil, fmt.Errorf("new otlp log exporter: %w", err)
		}
		opts = append(opts, sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter)))
	}

	return sdklog.NewLoggerProvider(opts...), nil
}

// newOTLPLogExporter returns an OTLP log exporter for protocol p.
func newOTLPLogExporter(ctx context.Context, p ExporterProtocol) (sdklog.Exporter, error) {
	switch p {
	case ExporterProtocolHTTP:
		return otlploghttp.New(ctx)
	default:
		return otlploggrpc.New(ctx)
	}
}
