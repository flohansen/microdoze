package instrumentation

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

// gRPC methods of the OTLP collector services, as recorded by otlpServer.
const (
	grpcLogsPath    = "/opentelemetry.proto.collector.logs.v1.LogsService/Export"
	grpcTracesPath  = "/opentelemetry.proto.collector.trace.v1.TraceService/Export"
	grpcMetricsPath = "/opentelemetry.proto.collector.metrics.v1.MetricsService/Export"
)

// otelEnvKeys are cleared before every test that touches the environment, so
// the developer's shell cannot change the outcome.
var otelEnvKeys = []string{
	"LOG_FORMAT", "LOG_LEVEL", "LOG_WRITER",
	"OTEL_LOGS_EXPORTER", "OTEL_TRACES_EXPORTER", "OTEL_METRICS_EXPORTER",
	"OTEL_EXPORTER_OTLP_PROTOCOL",
	"OTEL_EXPORTER_OTLP_LOGS_PROTOCOL",
	"OTEL_EXPORTER_OTLP_TRACES_PROTOCOL",
	"OTEL_EXPORTER_OTLP_METRICS_PROTOCOL",
	"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_INSECURE",
	"OTEL_RESOURCE_ATTRIBUTES", "OTEL_SERVICE_NAME",
}

// setEnv clears all known variables and sets the given ones for the test.
func setEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for _, k := range otelEnvKeys {
		t.Setenv(k, "")
		require.NoError(t, os.Unsetenv(k))
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
}

// otlpServer records OTLP export requests received over HTTP (keyed by URL
// path) and over gRPC (keyed by full method name).
type otlpServer struct {
	*httptest.Server
	// GRPCURL is the endpoint of the gRPC server, usable as
	// OTEL_EXPORTER_OTLP_ENDPOINT.
	GRPCURL string

	mu     sync.Mutex
	bodies map[string][]byte
}

func newOTLPServer(t *testing.T) *otlpServer {
	t.Helper()
	s := &otlpServer{bodies: map[string][]byte{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.record(r.URL.Path, body)
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(s.Close)

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	gs := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if m, ok := req.(proto.Message); ok {
			body, _ := proto.Marshal(m)
			s.record(info.FullMethod, body)
		}
		return handler(ctx, req)
	}))
	collogs.RegisterLogsServiceServer(gs, grpcLogs{})
	coltrace.RegisterTraceServiceServer(gs, grpcTraces{})
	colmetrics.RegisterMetricsServiceServer(gs, grpcMetrics{})
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)
	s.GRPCURL = "http://" + lis.Addr().String()

	return s
}

func (s *otlpServer) record(path string, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bodies[path] = append(s.bodies[path], body...)
}

type grpcLogs struct {
	collogs.UnimplementedLogsServiceServer
}

func (grpcLogs) Export(context.Context, *collogs.ExportLogsServiceRequest) (*collogs.ExportLogsServiceResponse, error) {
	return &collogs.ExportLogsServiceResponse{}, nil
}

type grpcTraces struct {
	coltrace.UnimplementedTraceServiceServer
}

func (grpcTraces) Export(context.Context, *coltrace.ExportTraceServiceRequest) (*coltrace.ExportTraceServiceResponse, error) {
	return &coltrace.ExportTraceServiceResponse{}, nil
}

type grpcMetrics struct {
	colmetrics.UnimplementedMetricsServiceServer
}

func (grpcMetrics) Export(context.Context, *colmetrics.ExportMetricsServiceRequest) (*colmetrics.ExportMetricsServiceResponse, error) {
	return &colmetrics.ExportMetricsServiceResponse{}, nil
}

func (s *otlpServer) body(path string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bodies[path]
}

func (s *otlpServer) paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for p := range s.bodies {
		out = append(out, p)
	}
	return out
}
