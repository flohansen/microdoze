package instrumentation

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
)

func TestParseExporter(t *testing.T) {
	tests := []struct {
		in   string
		want Exporter
	}{
		{in: "otlp", want: ExporterOTLP},
		{in: "none", want: ExporterNone},
		{in: "", want: ExporterNone},
		{in: "console", want: ExporterNone},
		{in: "OTLP", want: ExporterNone},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			assert.Equal(t, tt.want, ParseExporter(tt.in))
		})
	}
}

func TestParseExporterProtocol(t *testing.T) {
	tests := []struct {
		in   string
		want ExporterProtocol
	}{
		{in: "http/protobuf", want: ExporterProtocolHTTP},
		{in: "http", want: ExporterProtocolHTTP},
		{in: "grpc", want: ExporterProtocolGRPC},
		{in: "http/json", want: ExporterProtocolGRPC},
		{in: "", want: ExporterProtocolGRPC},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			assert.Equal(t, tt.want, ParseExporterProtocol(tt.in))
		})
	}
}

func TestDefaultServiceName(t *testing.T) {
	assert.Equal(t, "unknown_service:"+filepath.Base(os.Args[0]), defaultServiceName())
}

func TestNewResource(t *testing.T) {
	tests := []struct {
		name            string
		env             map[string]string
		wantServiceName string
		wantErr         bool
	}{
		{
			name:            "default service name",
			wantServiceName: defaultServiceName(),
		},
		{
			name:            "service name from env",
			env:             map[string]string{"OTEL_SERVICE_NAME": "from-env"},
			wantServiceName: "from-env",
		},
		{
			name:            "service name from resource attributes",
			env:             map[string]string{"OTEL_RESOURCE_ATTRIBUTES": "service.name=from-attrs"},
			wantServiceName: "from-attrs",
		},
		{
			name:    "invalid resource attributes",
			env:     map[string]string{"OTEL_RESOURCE_ATTRIBUTES": "invalid"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			setEnv(t, tt.env)

			// act
			res, err := newResource(context.Background())

			// assert
			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, res)
				return
			}
			require.NoError(t, err)
			v, ok := res.Set().Value(semconv.ServiceNameKey)
			require.True(t, ok)
			assert.Equal(t, tt.wantServiceName, v.AsString())
			_, ok = res.Set().Value(semconv.TelemetrySDKNameKey)
			assert.True(t, ok)
		})
	}
}
