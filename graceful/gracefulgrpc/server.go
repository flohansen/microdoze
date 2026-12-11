package gracefulgrpc

import (
	"context"
	"errors"
	"net"

	"github.com/flohansen/microdoze/v2/graceful"
	"google.golang.org/grpc"
)

var _ GRPCServer = &grpc.Server{}

// GRPCServer is the part of [google.golang.org/grpc.Server] that [Server]
// uses. It lets tests replace the server with a fake.
type GRPCServer interface {
	Serve(lis net.Listener) error
	GracefulStop()
	Stop()
}

var _ graceful.StartStopper = &Server{}

// Server adapts a [GRPCServer] to [graceful.StartStopper]. Create one with
// [NewServer].
type Server struct {
	s   GRPCServer
	lis net.Listener
}

// NewServer returns a [Server] that serves s on lis. The server takes
// ownership of lis and closes it when it stops.
func NewServer(s GRPCServer, lis net.Listener) *Server {
	return &Server{s: s, lis: lis}
}

// Start implements [graceful.StartStopper]. It serves on the listener and
// blocks until the server stops. A stop caused by [Server.Stop] returns nil;
// any other error from Serve is returned.
//
// The context is not used. RPC contexts come from the client's request, not
// from ctx.
func (s *Server) Start(ctx context.Context) error {
	if err := s.s.Serve(s.lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}

// Stop implements [graceful.StartStopper]. It waits for in-flight RPCs to
// finish. If ctx is done first, it closes all connections and returns
// ctx.Err() without waiting for handlers to return, so a handler that
// ignores cancellation cannot block shutdown.
//
// Streaming RPCs count as in flight until they end. A long-lived stream that
// the client never closes keeps Stop waiting until ctx is done.
func (s *Server) Stop(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.s.GracefulStop()
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		s.s.Stop()
		return ctx.Err()
	}
}
