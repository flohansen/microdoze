package instrumentation

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewTracerProvider(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		cfg  *TracerProviderConfig
		// emit records a span before shutdown; only set it when an exporter
		// can reach the test server.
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
			cfg:  &TracerProviderConfig{Exporter: ExporterNone},
			emit: true,
		},
		{
			name:      "otlp over http exports",
			cfg:       &TracerProviderConfig{Exporter: ExporterOTLP, Protocol: ExporterProtocolHTTP},
			emit:      true,
			wantPaths: []string{"/v1/traces"},
		},
		{
			name:      "otlp over grpc exports",
			grpc:      true,
			emit:      true,
			wantPaths: []string{grpcTracesPath},
			cfg:       &TracerProviderConfig{Exporter: ExporterOTLP, Protocol: ExporterProtocolGRPC},
		},
		{
			name:    "invalid resource attributes",
			env:     map[string]string{"OTEL_RESOURCE_ATTRIBUTES": "invalid"},
			cfg:     &TracerProviderConfig{Exporter: ExporterOTLP},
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
			tp, err := NewTracerProvider(ctx, tt.cfg)

			// assert
			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, tp)
				return
			}
			require.NoError(t, err)
			if tt.emit {
				_, span := tp.Tracer("test").Start(ctx, "test-span")
				span.End()
			}
			require.NoError(t, tp.Shutdown(ctx))
			assert.ElementsMatch(t, tt.wantPaths, srv.paths())
			for _, p := range tt.wantPaths {
				body := string(srv.body(p))
				assert.True(t, strings.Contains(body, "test-span"), "body should contain the span")
				assert.True(t, strings.Contains(body, "unknown_service:"), "body should contain the service name")
			}
		})
	}
}
