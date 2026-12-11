package instrumentation

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewMeterProvider(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		cfg  *MeterProviderConfig
		// emit records a measurement before shutdown; only set it when an
		// exporter can reach the test server.
		emit      bool
		wantPaths []string
		// grpc points the exporter at the gRPC server instead of HTTP.
		grpc    bool
		wantErr bool
	}{
		{
			name: "nil config exports nothing",
			cfg:  nil,
			emit: true,
		},
		{
			name: "none exports nothing",
			cfg:  &MeterProviderConfig{Exporter: ExporterNone},
			emit: true,
		},
		{
			name:      "otlp over http exports",
			cfg:       &MeterProviderConfig{Exporter: ExporterOTLP, Protocol: ExporterProtocolHTTP},
			emit:      true,
			wantPaths: []string{"/v1/metrics"},
		},
		{
			name:      "otlp over grpc exports",
			grpc:      true,
			emit:      true,
			wantPaths: []string{grpcMetricsPath},
			cfg:       &MeterProviderConfig{Exporter: ExporterOTLP, Protocol: ExporterProtocolGRPC},
		},
		{
			name:    "invalid resource attributes",
			env:     map[string]string{"OTEL_RESOURCE_ATTRIBUTES": "invalid"},
			cfg:     &MeterProviderConfig{Exporter: ExporterOTLP},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			srv := newOTLPServer(t)
			env := map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": srv.URL}
			if tt.grpc {
				env["OTEL_EXPORTER_OTLP_ENDPOINT"] = srv.GRPCURL
				env["OTEL_EXPORTER_OTLP_INSECURE"] = "true"
			}
			for k, v := range tt.env {
				env[k] = v
			}
			setEnv(t, env)
			ctx := context.Background()

			// act
			mp, err := NewMeterProvider(ctx, tt.cfg)

			// assert
			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, mp)
				return
			}
			require.NoError(t, err)
			if tt.emit {
				counter, err := mp.Meter("test").Int64Counter("test-counter")
				require.NoError(t, err)
				counter.Add(ctx, 1)
			}
			require.NoError(t, mp.Shutdown(ctx))
			assert.ElementsMatch(t, tt.wantPaths, srv.paths())
			for _, p := range tt.wantPaths {
				body := string(srv.body(p))
				assert.True(t, strings.Contains(body, "test-counter"), "body should contain the metric")
				assert.True(t, strings.Contains(body, "unknown_service:"), "body should contain the service name")
			}
		})
	}
}
