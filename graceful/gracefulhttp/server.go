package gracefulhttp

import (
	"context"
	"errors"
	"net"
	"net/http"

	"github.com/flohansen/microdoze/v2/graceful"
)

var _ HTTPServer = &http.Server{}

// HTTPServer is the part of [net/http.Server] that [Server] uses. It lets tests
// replace the server with a fake.
type HTTPServer interface {
	Serve(lis net.Listener) error
	Shutdown(ctx context.Context) error
	Close() error
}

var _ graceful.StartStopper = &Server{}

// Server adapts an [HTTPServer] to [graceful.StartStopper]. Create one with
// [NewServer].
type Server struct {
	s   HTTPServer
	lis net.Listener
}

// NewServer returns a [Server] that serves s on lis. The server takes
// ownership of lis and closes it when it stops.
func NewServer(s HTTPServer, lis net.Listener) *Server {
	return &Server{s: s, lis: lis}
}

// Start implements [graceful.StartStopper]. It serves on the listener and
// blocks until the server stops. A stop caused by [Server.Stop] returns nil;
// any other error from Serve is returned.
//
// The context is not used. Request contexts come from the server's
// BaseContext, not from ctx.
func (s *Server) Start(ctx context.Context) error {
	if err := s.s.Serve(s.lis); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Stop implements [graceful.StartStopper]. It closes the listener and waits
// for in-flight requests to finish. If ctx is done first, it closes all
// connections and returns the shutdown error joined with any error from
// Close.
//
// Like [net/http.Server.Shutdown], it does not wait for hijacked connections
// such as WebSockets.
func (s *Server) Stop(ctx context.Context) error {
	if err := s.s.Shutdown(ctx); err != nil {
		return errors.Join(err, s.s.Close())
	}
	return nil
}
