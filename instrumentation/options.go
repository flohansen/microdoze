package instrumentation

import "os"

// option implements every config option interface, so a single value from
// [WithFromEnv] can be passed to each of the New*Config functions.
type option struct {
	LoggerConfigOption
	LoggerProviderConfigOption
	TracerProviderConfigOption
	MeterProviderConfigOption
}

// WithFromEnv returns an option for [NewLoggerConfig],
// [NewLoggerProviderConfig], [NewTracerProviderConfig] and
// [NewMeterProviderConfig] that reads the configuration from the environment.
//
// The logger is configured by LOG_LEVEL ([ParseLogLevel]), LOG_FORMAT
// ([ParseLogFormat]) and LOG_WRITER ([ParseWriter]). The providers use the
// standard OpenTelemetry variables: OTEL_{LOGS,TRACES,METRICS}_EXPORTER select
// the [Exporter] ([ParseExporter]), and
// OTEL_EXPORTER_OTLP_{LOGS,TRACES,METRICS}_PROTOCOL select the
// [ExporterProtocol] ([ParseExporterProtocol]), falling back to
// OTEL_EXPORTER_OTLP_PROTOCOL.
func WithFromEnv() *option {
	return &option{
		LoggerConfigOption: loggerConfigOptionFunc(func(c *LoggerConfig) {
			c.Format = ParseLogFormat(os.Getenv("LOG_FORMAT"))
			c.Level = ParseLogLevel(os.Getenv("LOG_LEVEL"))
			c.Writer = ParseWriter(os.Getenv("LOG_WRITER"))
		}),
		LoggerProviderConfigOption: loggerProviderConfigOptionFunc(func(c *LoggerProviderConfig) {
			c.Exporter = ParseExporter(os.Getenv("OTEL_LOGS_EXPORTER"))
			c.Protocol = ParseExporterProtocol(protocolFromEnv("OTEL_EXPORTER_OTLP_LOGS_PROTOCOL"))
		}),
		TracerProviderConfigOption: tracerProviderConfigOptionFunc(func(c *TracerProviderConfig) {
			c.Exporter = ParseExporter(os.Getenv("OTEL_TRACES_EXPORTER"))
			c.Protocol = ParseExporterProtocol(protocolFromEnv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"))
		}),
		MeterProviderConfigOption: meterProviderConfigOptionFunc(func(c *MeterProviderConfig) {
			c.Exporter = ParseExporter(os.Getenv("OTEL_METRICS_EXPORTER"))
			c.Protocol = ParseExporterProtocol(protocolFromEnv("OTEL_EXPORTER_OTLP_METRICS_PROTOCOL"))
		}),
	}
}

// protocolFromEnv returns the value of the signal-specific protocol variable,
// or OTEL_EXPORTER_OTLP_PROTOCOL if it is unset or empty.
func protocolFromEnv(signalKey string) string {
	if v := os.Getenv(signalKey); v != "" {
		return v
	}
	return os.Getenv("OTEL_EXPORTER_OTLP_PROTOCOL")
}
