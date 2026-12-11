package instrumentation

import (
	"log/slog"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWithFromEnv(t *testing.T) {
	tests := []struct {
		name               string
		env                map[string]string
		wantLogger         *LoggerConfig
		wantLoggerProvider *LoggerProviderConfig
		wantTracerProvider *TracerProviderConfig
		wantMeterProvider  *MeterProviderConfig
	}{
		{
			name:               "defaults",
			wantLogger:         &LoggerConfig{Level: slog.LevelInfo, Format: LogFormatJSON, Writer: os.Stdout},
			wantLoggerProvider: &LoggerProviderConfig{Exporter: ExporterNone, Protocol: ExporterProtocolGRPC},
			wantTracerProvider: &TracerProviderConfig{Exporter: ExporterNone, Protocol: ExporterProtocolGRPC},
			wantMeterProvider:  &MeterProviderConfig{Exporter: ExporterNone, Protocol: ExporterProtocolGRPC},
		},
		{
			name: "all set",
			env: map[string]string{
				"LOG_LEVEL":                           "debug",
				"LOG_FORMAT":                          "plain",
				"LOG_WRITER":                          "stderr",
				"OTEL_LOGS_EXPORTER":                  "otlp",
				"OTEL_TRACES_EXPORTER":                "otlp",
				"OTEL_METRICS_EXPORTER":               "otlp",
				"OTEL_EXPORTER_OTLP_LOGS_PROTOCOL":    "http/protobuf",
				"OTEL_EXPORTER_OTLP_TRACES_PROTOCOL":  "http/protobuf",
				"OTEL_EXPORTER_OTLP_METRICS_PROTOCOL": "http/protobuf",
			},
			wantLogger:         &LoggerConfig{Level: slog.LevelDebug, Format: LogFormatPlain, Writer: os.Stderr},
			wantLoggerProvider: &LoggerProviderConfig{Exporter: ExporterOTLP, Protocol: ExporterProtocolHTTP},
			wantTracerProvider: &TracerProviderConfig{Exporter: ExporterOTLP, Protocol: ExporterProtocolHTTP},
			wantMeterProvider:  &MeterProviderConfig{Exporter: ExporterOTLP, Protocol: ExporterProtocolHTTP},
		},
		{
			name:               "general protocol is the fallback",
			env:                map[string]string{"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf"},
			wantLogger:         &LoggerConfig{Level: slog.LevelInfo, Format: LogFormatJSON, Writer: os.Stdout},
			wantLoggerProvider: &LoggerProviderConfig{Exporter: ExporterNone, Protocol: ExporterProtocolHTTP},
			wantTracerProvider: &TracerProviderConfig{Exporter: ExporterNone, Protocol: ExporterProtocolHTTP},
			wantMeterProvider:  &MeterProviderConfig{Exporter: ExporterNone, Protocol: ExporterProtocolHTTP},
		},
		{
			name: "signal protocol overrides general protocol",
			env: map[string]string{
				"OTEL_EXPORTER_OTLP_PROTOCOL":        "http/protobuf",
				"OTEL_EXPORTER_OTLP_TRACES_PROTOCOL": "grpc",
			},
			wantLogger:         &LoggerConfig{Level: slog.LevelInfo, Format: LogFormatJSON, Writer: os.Stdout},
			wantLoggerProvider: &LoggerProviderConfig{Exporter: ExporterNone, Protocol: ExporterProtocolHTTP},
			wantTracerProvider: &TracerProviderConfig{Exporter: ExporterNone, Protocol: ExporterProtocolGRPC},
			wantMeterProvider:  &MeterProviderConfig{Exporter: ExporterNone, Protocol: ExporterProtocolHTTP},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			setEnv(t, tt.env)

			// act
			logger := NewLoggerConfig(WithFromEnv())
			loggerProvider := NewLoggerProviderConfig(WithFromEnv())
			tracerProvider := NewTracerProviderConfig(WithFromEnv())
			meterProvider := NewMeterProviderConfig(WithFromEnv())

			// assert
			assert.Equal(t, tt.wantLogger, logger)
			assert.Equal(t, tt.wantLoggerProvider, loggerProvider)
			assert.Equal(t, tt.wantTracerProvider, tracerProvider)
			assert.Equal(t, tt.wantMeterProvider, meterProvider)
		})
	}
}

func TestNewConfigs_WithoutOptions(t *testing.T) {
	assert.Equal(t, &LoggerConfig{}, NewLoggerConfig())
	assert.Equal(t, &LoggerProviderConfig{}, NewLoggerProviderConfig())
	assert.Equal(t, &TracerProviderConfig{}, NewTracerProviderConfig())
	assert.Equal(t, &MeterProviderConfig{}, NewMeterProviderConfig())
}

func TestNewConfigs_LaterOptionsWin(t *testing.T) {
	// arrange
	setEnv(t, map[string]string{"OTEL_TRACES_EXPORTER": "otlp"})
	none := tracerProviderConfigOptionFunc(func(c *TracerProviderConfig) { c.Exporter = ExporterNone })

	// act
	cfg := NewTracerProviderConfig(WithFromEnv(), none)

	// assert
	assert.Equal(t, ExporterNone, cfg.Exporter)
}
