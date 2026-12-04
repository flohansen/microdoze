package graceful

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeHTTPServer behaves like *http.Server: Shutdown waits for open requests
// and returns the context's error if it expires first.
type fakeHTTPServer struct {
	serveErr      error
	blockShutdown bool
	shutdownErr   error
	closeErr      error
	closeCalled   atomic.Bool
}

func (f *fakeHTTPServer) Serve(lis net.Listener) error {
	return f.serveErr
}

func (f *fakeHTTPServer) Shutdown(ctx context.Context) error {
	if f.blockShutdown {
		<-ctx.Done()
		return ctx.Err()
	}
	return f.shutdownErr
}

func (f *fakeHTTPServer) Close() error {
	f.closeCalled.Store(true)
	return f.closeErr
}

func TestHTTPServer_Serve(t *testing.T) {
	errServe := errors.New("serve failed")

	tests := []struct {
		name     string
		serveErr error
		wantErr  error
	}{
		{
			name: "nil error",
		},
		{
			name:     "server closed is ignored",
			serveErr: http.ErrServerClosed,
		},
		{
			name:     "other errors are returned",
			serveErr: errServe,
			wantErr:  errServe,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &httpServer{s: &fakeHTTPServer{serveErr: tt.serveErr}}

			err := s.Serve(nil)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestHTTPServer_Shutdown(t *testing.T) {
	errShutdown := errors.New("shutdown failed")
	errClose := errors.New("close failed")

	tests := []struct {
		name          string
		blockShutdown bool
		shutdownErr   error
		closeErr      error
		wantErr       error
		wantClose     bool
	}{
		{
			name: "graceful shutdown completes",
		},
		{
			name:        "shutdown error is returned",
			shutdownErr: errShutdown,
			wantErr:     errShutdown,
		},
		{
			name:          "forces close when context expires",
			blockShutdown: true,
			wantClose:     true,
		},
		{
			name:          "close error is returned",
			blockShutdown: true,
			closeErr:      errClose,
			wantErr:       errClose,
			wantClose:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeHTTPServer{blockShutdown: tt.blockShutdown, shutdownErr: tt.shutdownErr, closeErr: tt.closeErr}
			s := &httpServer{s: fake}

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
			defer cancel()

			err := s.Shutdown(ctx)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			assert.Equal(t, tt.wantClose, fake.closeCalled.Load())
		})
	}
}

func TestStartHTTPServer(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "ok")
		}),
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- StartHTTPServer(ctx, lis, server)
	}()

	res, err := http.Get("http://" + lis.Addr().String())
	require.NoError(t, err)
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	require.NoError(t, err)
	assert.Equal(t, "ok", string(body))

	cancel()

	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func TestStartHTTPServer_ForcesCloseAfterTimeout(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	handling := make(chan struct{})
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(handling)
			<-r.Context().Done()
		}),
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- StartHTTPServer(ctx, lis, server, WithShutdownTimeout(50*time.Millisecond))
	}()

	reqErr := make(chan error, 1)
	go func() {
		res, err := http.Get("http://" + lis.Addr().String())
		if err == nil {
			res.Body.Close()
		}
		reqErr <- err
	}()

	<-handling
	cancel()

	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
	assert.Error(t, <-reqErr, "open request must be aborted")
}
