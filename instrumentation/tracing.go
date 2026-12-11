package instrumentation

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// TracerProviderConfig configures the provider returned by [NewTracerProvider].
type TracerProviderConfig struct {
	// Exporter selects where spans are exported to.
	Exporter Exporter
	// Protocol selects the transport when Exporter is [ExporterOTLP].
	Protocol ExporterProtocol
}

// NewTracerProviderConfig returns a [TracerProviderConfig] with the given
// options applied in order, so later options win. Without options it returns
// the zero value.
func NewTracerProviderConfig(opts ...TracerProviderConfigOption) *TracerProviderConfig {
	c := &TracerProviderConfig{}
	for _, opt := range opts {
		opt.applyTracerProviderConfig(c)
	}
	return c
}

// TracerProviderConfigOption configures a [TracerProviderConfig].
// [WithFromEnv] returns one.
type TracerProviderConfigOption interface {
	applyTracerProviderConfig(c *TracerProviderConfig)
}

// tracerProviderConfigOptionFunc adapts a function to a
// [TracerProviderConfigOption].
type tracerProviderConfigOptionFunc func(c *TracerProviderConfig)

func (fn tracerProviderConfigOptionFunc) applyTracerProviderConfig(c *TracerProviderConfig) { fn(c) }

// NewTracerProvider returns a [sdktrace.TracerProvider] with the resource from
// [newResource]. With [ExporterOTLP] it exports spans in batches over the configured
// [ExporterProtocol]; the exporter reads the remaining settings, such as the
// endpoint, from the standard OTEL_EXPORTER_OTLP_* variables. With
// [ExporterNone] or a nil cfg it exports nothing. The caller must call
// [sdktrace.TracerProvider.Shutdown] to flush pending spans.
func NewTracerProvider(ctx context.Context, cfg *TracerProviderConfig) (*sdktrace.TracerProvider, error) {
	if cfg == nil {
		cfg = &TracerProviderConfig{}
	}

	res, err := newResource(ctx)
	if err != nil {
		return nil, err
	}

	opts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
	}

	switch cfg.Exporter {
	case ExporterOTLP:
		exporter, err := newOTLPTraceExporter(ctx, cfg.Protocol)
		if err != nil {
			return nil, fmt.Errorf("new otlp trace exporter: %w", err)
		}
		opts = append(opts, sdktrace.WithBatcher(exporter))
	}

	return sdktrace.NewTracerProvider(opts...), nil
}

// newOTLPTraceExporter returns an OTLP span exporter for protocol p.
func newOTLPTraceExporter(ctx context.Context, p ExporterProtocol) (sdktrace.SpanExporter, error) {
	switch p {
	case ExporterProtocolHTTP:
		return otlptracehttp.New(ctx)
	default:
		return otlptracegrpc.New(ctx)
	}
}
