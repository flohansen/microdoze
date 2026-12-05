package grpcserver_test

import (
	"context"
	"fmt"
	"net"

	"github.com/flohansen/microdoze/graceful"
	"github.com/flohansen/microdoze/server/grpcserver"
	"google.golang.org/grpc"
	channelzservice "google.golang.org/grpc/channelz/service"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// checkHealth queries the health status of service on the server at addr. It
// waits until the server accepts connections.
func checkHealth(addr, service string) healthpb.HealthCheckResponse_ServingStatus {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		panic(err)
	}
	defer conn.Close()

	resp, err := healthpb.NewHealthClient(conn).Check(
		context.Background(),
		&healthpb.HealthCheckRequest{Service: service},
		grpc.WaitForReady(true),
	)
	if err != nil {
		panic(err)
	}
	return resp.GetStatus()
}

func Example() {
	srv := grpcserver.New(grpcserver.WithHealthCheck(), grpcserver.WithReflection())
	// Register application services on srv, e.g. pb.RegisterFooServer(srv, impl).
	channelzservice.RegisterChannelzServiceToServer(srv)

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- graceful.StartGRPCServer(ctx, lis, srv)
	}()

	fmt.Println("server:", checkHealth(lis.Addr().String(), ""))
	fmt.Println("channelz:", checkHealth(lis.Addr().String(), "grpc.channelz.v1.Channelz"))

	cancel()
	if err := <-done; err != nil {
		panic(err)
	}
	fmt.Println("stopped")

	// Output:
	// server: SERVING
	// channelz: SERVING
	// stopped
}

func ExampleWithServerOptions() {
	logMethod := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		fmt.Println("call:", info.FullMethod)
		return handler(ctx, req)
	}
	srv := grpcserver.New(
		grpcserver.WithHealthCheck(),
		grpcserver.WithServerOptions(grpc.ChainUnaryInterceptor(logMethod)),
	)

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go srv.Serve(lis)
	defer srv.GracefulStop()

	fmt.Println("server:", checkHealth(lis.Addr().String(), ""))

	// Output:
	// call: /grpc.health.v1.Health/Check
	// server: SERVING
}
