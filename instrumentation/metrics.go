package instrumentation

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
)

// MeterProviderConfig configures the provider returned by [NewMeterProvider].
type MeterProviderConfig struct {
	// Exporter selects where metrics are exported to.
	Exporter Exporter
	// Protocol selects the transport when Exporter is [ExporterOTLP].
	Protocol ExporterProtocol
}

// NewMeterProviderConfig returns a [MeterProviderConfig] with the given
// options applied in order, so later options win. Without options it returns
// the zero value.
func NewMeterProviderConfig(opts ...MeterProviderConfigOption) *MeterProviderConfig {
	c := &MeterProviderConfig{}
	for _, opt := range opts {
		opt.applyMeterProviderConfig(c)
	}
	return c
}

// MeterProviderConfigOption configures a [MeterProviderConfig].
// [WithFromEnv] returns one.
type MeterProviderConfigOption interface {
	applyMeterProviderConfig(c *MeterProviderConfig)
}

// meterProviderConfigOptionFunc adapts a function to a
// [MeterProviderConfigOption].
type meterProviderConfigOptionFunc func(c *MeterProviderConfig)

func (fn meterProviderConfigOptionFunc) applyMeterProviderConfig(c *MeterProviderConfig) { fn(c) }

// NewMeterProvider returns a [sdkmetric.MeterProvider] with the resource from
// [newResource]. With [ExporterOTLP] it exports metrics periodically over the configured
// [ExporterProtocol]; the exporter reads the remaining settings, such as the
// endpoint, from the standard OTEL_EXPORTER_OTLP_* variables. With
// [ExporterNone] or a nil cfg it exports nothing. The caller must call
// [sdkmetric.MeterProvider.Shutdown] to flush the last metrics.
func NewMeterProvider(ctx context.Context, cfg *MeterProviderConfig) (*sdkmetric.MeterProvider, error) {
	if cfg == nil {
		cfg = &MeterProviderConfig{}
	}

	res, err := newResource(ctx)
	if err != nil {
		return nil, err
	}

	opts := []sdkmetric.Option{
		sdkmetric.WithResource(res),
	}

	switch cfg.Exporter {
	case ExporterOTLP:
		exporter, err := newOTLPMetricExporter(ctx, cfg.Protocol)
		if err != nil {
			return nil, fmt.Errorf("new otlp trace exporter: %w", err)
		}
		opts = append(opts, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(exporter)))
	}

	return sdkmetric.NewMeterProvider(opts...), nil
}

// newOTLPMetricExporter returns an OTLP metric exporter for protocol p.
func newOTLPMetricExporter(ctx context.Context, p ExporterProtocol) (sdkmetric.Exporter, error) {
	switch p {
	case ExporterProtocolHTTP:
		return otlpmetrichttp.New(ctx)
	default:
		return otlpmetricgrpc.New(ctx)
	}
}
