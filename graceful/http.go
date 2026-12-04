package graceful

import (
	"context"
	"errors"
	"net"
	"net/http"
)

var _ HTTPServer = &http.Server{}

// HTTPServer is the subset of *http.Server used by StartHTTPServer. Wrap an
// *http.Server to add behavior on shutdown, e.g. failing readiness checks.
type HTTPServer interface {
	Serve(lis net.Listener) error
	Shutdown(ctx context.Context) error
	Close() error
}

var _ Server = &httpServer{}

type httpServer struct {
	s HTTPServer
}

func (h *httpServer) Serve(lis net.Listener) error {
	if err := h.s.Serve(lis); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (h *httpServer) Shutdown(ctx context.Context) error {
	stopped := make(chan error, 1)
	go func() {
		stopped <- h.s.Shutdown(ctx)
	}()

	select {
	case <-ctx.Done():
		return h.s.Close()
	case err := <-stopped:
		return err
	}
}

// StartHTTPServer runs server like StartServer. http.ErrServerClosed is not
// treated as an error. On shutdown it calls Shutdown to wait for open requests
// and falls back to Close once the shutdown timeout expires, which closes all
// remaining connections.
func StartHTTPServer(ctx context.Context, lis net.Listener, server HTTPServer, opts ...StartServerOption) error {
	return StartServer(ctx, lis, &httpServer{s: server}, opts...)
}
