package graceful_test

import (
	"context"
	"fmt"
	"net"

	"github.com/flohansen/microdoze/graceful"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// healthAwareServer sets all services to NOT_SERVING before the gRPC server
// is stopped, so clients watching the health status notice the shutdown.
type healthAwareServer struct {
	*grpc.Server
	health *health.Server
}

func (s *healthAwareServer) GracefulStop() {
	s.health.Shutdown()
	s.Server.GracefulStop()
}

func healthStatus(hs *health.Server) healthpb.HealthCheckResponse_ServingStatus {
	res, err := hs.Check(context.Background(), &healthpb.HealthCheckRequest{})
	if err != nil {
		panic(err)
	}
	return res.GetStatus()
}

// Additional behavior on shutdown, like updating the health status, can be
// added by wrapping the server.
func ExampleStartGRPCServer_healthServer() {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}

	hs := health.NewServer()
	server := grpc.NewServer()
	healthpb.RegisterHealthServer(server, hs)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- graceful.StartGRPCServer(ctx, lis, &healthAwareServer{Server: server, health: hs})
	}()

	fmt.Println("running:", healthStatus(hs))
	cancel()
	if err := <-done; err != nil {
		panic(err)
	}
	fmt.Println("stopped:", healthStatus(hs))

	// Output:
	// running: SERVING
	// stopped: NOT_SERVING
}
