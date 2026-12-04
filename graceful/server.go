// Package graceful runs servers until a context is cancelled and then shuts
// them down gracefully within a timeout.
package graceful

import (
	"context"
	"errors"
	"net"
	"time"
)

// Server is a server that can be shut down gracefully.
type Server interface {
	// Serve accepts connections on lis and blocks until the server stops.
	Serve(lis net.Listener) error
	// Shutdown stops the server, waiting for open requests until ctx is done.
	Shutdown(ctx context.Context) error
}

// StartServer serves on lis until ctx is cancelled or Serve returns. In both
// cases the server is shut down before StartServer returns, so connections
// accepted before Serve failed are closed as well. Shutdown gets a context
// that expires after the shutdown timeout, see WithShutdownTimeout.
//
// It returns the errors of Serve and Shutdown joined together, or nil if both
// succeed.
func StartServer(ctx context.Context, lis net.Listener, server Server, opts ...StartServerOption) error {
	options := defaultStartServerOpts()
	for _, opt := range opts {
		opt(options)
	}

	errChan := make(chan error, 1)
	go func() {
		defer close(errChan)
		if err := server.Serve(lis); err != nil {
			errChan <- err
		}
	}()

	shutdown := func() error {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), options.shutdownTimeout)
		defer shutdownCancel()
		return server.Shutdown(shutdownCtx)
	}

	select {
	case <-ctx.Done():
		err := shutdown()
		return errors.Join(<-errChan, err)
	case err := <-errChan:
		return errors.Join(err, shutdown())
	}
}

type startServerOpts struct {
	shutdownTimeout time.Duration
}

func defaultStartServerOpts() *startServerOpts {
	return &startServerOpts{
		shutdownTimeout: 5 * time.Second,
	}
}

// StartServerOption configures StartServer, StartHTTPServer and
// StartGRPCServer.
type StartServerOption func(opts *startServerOpts)

// WithShutdownTimeout sets how long the server may take to shut down before
// the shutdown is aborted. It defaults to 5s.
func WithShutdownTimeout(timeout time.Duration) StartServerOption {
	return func(opts *startServerOpts) {
		opts.shutdownTimeout = timeout
	}
}
