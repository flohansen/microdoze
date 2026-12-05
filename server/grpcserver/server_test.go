package grpcserver

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flohansen/microdoze/graceful"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

const (
	testServiceName       = "test.Echo"
	reflectionServiceName = "grpc.reflection.v1.ServerReflection"
)

// testServiceDesc describes a service without methods, so any impl satisfies it.
var testServiceDesc = grpc.ServiceDesc{
	ServiceName: testServiceName,
	HandlerType: (*any)(nil),
}

// start serves s on a random local port and returns a health client connected
// to it, once the server reports SERVING. The returned channel receives the
// result of Serve.
func start(t *testing.T, s *Server) (healthpb.HealthClient, <-chan error) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	errCh := make(chan error, 1)
	go func() { errCh <- s.Serve(lis) }()
	t.Cleanup(s.Stop)

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	client := healthpb.NewHealthClient(conn)

	require.Eventually(t, func() bool {
		resp, err := client.Check(context.Background(), &healthpb.HealthCheckRequest{})
		return err == nil && resp.Status == healthpb.HealthCheckResponse_SERVING
	}, 2*time.Second, 10*time.Millisecond)
	return client, errCh
}

// waitFor returns the next value from ch, failing the test if none arrives
// within two seconds.
func waitFor[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting")
		var zero T
		return zero
	}
}

// healthStatus returns the status the health service of s reports for
// service. Use "" for the overall server status.
func healthStatus(t *testing.T, s *Server, service string) healthpb.HealthCheckResponse_ServingStatus {
	t.Helper()
	resp, err := s.health.Check(context.Background(), &healthpb.HealthCheckRequest{Service: service})
	require.NoError(t, err)
	return resp.Status
}

func TestNew(t *testing.T) {
	tests := []struct {
		name             string
		opts             []ServerOption
		wantHealth       bool
		wantRegistered   []string
		wantUnregistered []string
	}{
		{
			name:             "defaults",
			wantUnregistered: []string{healthpb.Health_ServiceDesc.ServiceName, reflectionServiceName},
		},
		{
			name:             "health check",
			opts:             []ServerOption{WithHealthCheck()},
			wantHealth:       true,
			wantRegistered:   []string{healthpb.Health_ServiceDesc.ServiceName},
			wantUnregistered: []string{reflectionServiceName},
		},
		{
			name:             "reflection",
			opts:             []ServerOption{WithReflection()},
			wantRegistered:   []string{reflectionServiceName},
			wantUnregistered: []string{healthpb.Health_ServiceDesc.ServiceName},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := New(tt.opts...)

			assert.Equal(t, tt.wantHealth, s.health != nil)
			services := s.GetServiceInfo()
			for _, name := range tt.wantRegistered {
				assert.Contains(t, services, name)
			}
			for _, name := range tt.wantUnregistered {
				assert.NotContains(t, services, name)
			}
		})
	}
}

func TestNew_WithServerOptionsAccumulate(t *testing.T) {
	var first, second atomic.Int32
	interceptor := func(calls *atomic.Int32) grpc.UnaryServerInterceptor {
		return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			calls.Add(1)
			return handler(ctx, req)
		}
	}
	s := New(
		WithHealthCheck(),
		WithServerOptions(grpc.ChainUnaryInterceptor(interceptor(&first))),
		WithServerOptions(grpc.ChainUnaryInterceptor(interceptor(&second))),
	)

	start(t, s)

	assert.Positive(t, first.Load())
	assert.Positive(t, second.Load())
}

func TestRegisterService_WithoutHealthCheck(t *testing.T) {
	s := New()

	s.RegisterService(&testServiceDesc, struct{}{})

	assert.Contains(t, s.GetServiceInfo(), testServiceName)
}

func TestServer_HealthLifecycle(t *testing.T) {
	services := []string{"", healthpb.Health_ServiceDesc.ServiceName, reflectionServiceName, testServiceName}
	s := New(WithHealthCheck(), WithReflection())
	s.RegisterService(&testServiceDesc, struct{}{})

	for _, service := range services {
		assert.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, healthStatus(t, s, service), "before Serve: %q", service)
	}

	_, errCh := start(t, s)

	for _, service := range services {
		assert.Equal(t, healthpb.HealthCheckResponse_SERVING, healthStatus(t, s, service), "while serving: %q", service)
	}

	s.GracefulStop()

	require.NoError(t, waitFor(t, errCh))
	for _, service := range services {
		assert.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, healthStatus(t, s, service), "after GracefulStop: %q", service)
	}
}

func TestServer_GracefulShutdownWithOpenWatchStream(t *testing.T) {
	s := New(WithHealthCheck())
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- graceful.StartGRPCServer(ctx, lis, s, graceful.WithShutdownTimeout(100*time.Millisecond))
	}()

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close()
	client := healthpb.NewHealthClient(conn)

	require.Eventually(t, func() bool {
		resp, err := client.Check(context.Background(), &healthpb.HealthCheckRequest{})
		return err == nil && resp.Status == healthpb.HealthCheckResponse_SERVING
	}, 2*time.Second, 10*time.Millisecond)

	stream, err := client.Watch(context.Background(), &healthpb.HealthCheckRequest{})
	require.NoError(t, err)
	resp, err := stream.Recv()
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_SERVING, resp.Status)

	cancel()

	resp, err = stream.Recv()
	require.NoError(t, err)
	assert.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, resp.Status)
	assert.NoError(t, waitFor(t, errCh), "open Watch stream must not block shutdown past the timeout")
}
