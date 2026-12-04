package graceful

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeServer struct {
	serveErr    error
	shutdownErr error
	stopped     chan struct{}
	shutdownCtx chan context.Context
}

func newFakeServer() *fakeServer {
	return &fakeServer{
		stopped:     make(chan struct{}),
		shutdownCtx: make(chan context.Context, 1),
	}
}

func (f *fakeServer) Serve(lis net.Listener) error {
	if f.serveErr != nil {
		return f.serveErr
	}
	<-f.stopped
	return nil
}

func (f *fakeServer) Shutdown(ctx context.Context) error {
	f.shutdownCtx <- ctx
	close(f.stopped)
	return f.shutdownErr
}

func TestStartServer(t *testing.T) {
	errServe := errors.New("serve failed")
	errShutdown := errors.New("shutdown failed")

	tests := []struct {
		name        string
		serveErr    error
		shutdownErr error
		cancel      bool
		wantErrs    []error
	}{
		{
			name:   "context cancellation shuts down server",
			cancel: true,
		},
		{
			name:     "serve error shuts down server",
			serveErr: errServe,
			wantErrs: []error{errServe},
		},
		{
			name:        "shutdown error is returned",
			shutdownErr: errShutdown,
			cancel:      true,
			wantErrs:    []error{errShutdown},
		},
		{
			name:        "serve and shutdown errors are joined",
			serveErr:    errServe,
			shutdownErr: errShutdown,
			wantErrs:    []error{errServe, errShutdown},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newFakeServer()
			server.serveErr = tt.serveErr
			server.shutdownErr = tt.shutdownErr

			ctx, cancel := context.WithCancel(t.Context())
			if tt.cancel {
				cancel()
			} else {
				defer cancel()
			}

			err := StartServer(ctx, nil, server)

			if len(tt.wantErrs) == 0 {
				assert.NoError(t, err)
			}
			for _, want := range tt.wantErrs {
				assert.ErrorIs(t, err, want)
			}
			assert.Len(t, server.shutdownCtx, 1)
		})
	}
}

func TestStartServer_ShutdownTimeout(t *testing.T) {
	tests := []struct {
		name string
		opts []StartServerOption
		want time.Duration
	}{
		{
			name: "default timeout",
			want: 5 * time.Second,
		},
		{
			name: "custom timeout",
			opts: []StartServerOption{WithShutdownTimeout(time.Minute)},
			want: time.Minute,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newFakeServer()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			start := time.Now()
			require.NoError(t, StartServer(ctx, nil, server, tt.opts...))

			shutdownCtx := <-server.shutdownCtx
			deadline, ok := shutdownCtx.Deadline()
			require.True(t, ok)
			assert.WithinDuration(t, start.Add(tt.want), deadline, time.Second)
		})
	}
}
