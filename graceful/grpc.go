package graceful

import (
	"context"
	"errors"
	"net"

	"google.golang.org/grpc"
)

var _ GRPCServer = &grpc.Server{}

// GRPCServer is the subset of *grpc.Server used by StartGRPCServer. Wrap a
// *grpc.Server to add behavior on shutdown, e.g. updating the health status
// in GracefulStop.
type GRPCServer interface {
	Serve(lis net.Listener) error
	GracefulStop()
	Stop()
}

var _ Server = &grpcServer{}

type grpcServer struct {
	s GRPCServer
}

func (g *grpcServer) Serve(lis net.Listener) error {
	if err := g.s.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}

func (g *grpcServer) Shutdown(ctx context.Context) error {
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		g.s.GracefulStop()
	}()

	select {
	case <-stopped:
		return nil
	case <-ctx.Done():
		g.s.Stop()
		return nil
	}
}

// StartGRPCServer runs server like StartServer. grpc.ErrServerStopped is not
// treated as an error. On shutdown it calls GracefulStop to wait for open RPCs
// and falls back to Stop once the shutdown timeout expires, which closes all
// remaining connections, including long-lived streams.
func StartGRPCServer(ctx context.Context, lis net.Listener, server GRPCServer, opts ...StartServerOption) error {
	return StartServer(ctx, lis, &grpcServer{s: server}, opts...)
}
