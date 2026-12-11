package gracefulhttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/flohansen/microdoze/v2/graceful"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestServer_Start(t *testing.T) {
	tests := []struct {
		name     string
		serveErr error
		wantErr  *string
	}{
		{
			name:     "serve returns nil",
			serveErr: nil,
			wantErr:  nil,
		},
		{
			name:     "server closed is not an error",
			serveErr: http.ErrServerClosed,
			wantErr:  nil,
		},
		{
			name:     "wrapped server closed is not an error",
			serveErr: fmt.Errorf("serve: %w", http.ErrServerClosed),
			wantErr:  nil,
		},
		{
			name:     "serve error is returned",
			serveErr: errors.New("serve failed"),
			wantErr:  new("serve failed"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			lis := newListener(t)
			httpServer := new(mockHTTPServer)
			httpServer.On("Serve", lis).
				Return(tt.serveErr)
			s := NewServer(httpServer, lis)

			// act
			err := s.Start(t.Context())

			// assert
			if tt.wantErr != nil {
				assert.ErrorContains(t, err, *tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			httpServer.AssertExpectations(t)
		})
	}
}

func TestServer_Stop(t *testing.T) {
	tests := []struct {
		name        string
		shutdownErr error
		closeErr    error
		wantClose   bool
		wantErrs    []string
	}{
		{
			name:        "shutdown succeeds",
			shutdownErr: nil,
			wantClose:   false,
			wantErrs:    nil,
		},
		{
			name:        "shutdown error falls back to close",
			shutdownErr: context.DeadlineExceeded,
			closeErr:    nil,
			wantClose:   true,
			wantErrs:    []string{context.DeadlineExceeded.Error()},
		},
		{
			name:        "shutdown and close errors are joined",
			shutdownErr: context.DeadlineExceeded,
			closeErr:    errors.New("close failed"),
			wantClose:   true,
			wantErrs:    []string{context.DeadlineExceeded.Error(), "close failed"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			ctx := t.Context()
			httpServer := new(mockHTTPServer)
			httpServer.On("Shutdown", ctx).
				Return(tt.shutdownErr)
			if tt.wantClose {
				httpServer.On("Close").
					Return(tt.closeErr)
			}
			s := NewServer(httpServer, newListener(t))

			// act
			err := s.Stop(ctx)

			// assert
			if len(tt.wantErrs) == 0 {
				assert.NoError(t, err)
			}
			for _, wantErr := range tt.wantErrs {
				assert.ErrorContains(t, err, wantErr)
			}
			if tt.shutdownErr != nil {
				assert.ErrorIs(t, err, tt.shutdownErr)
			}
			if !tt.wantClose {
				httpServer.AssertNotCalled(t, "Close")
			}
			httpServer.AssertExpectations(t)
		})
	}
}

func TestServer_GracefulShutdown(t *testing.T) {
	// arrange
	reached := make(chan struct{})
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(reached)
		<-release
		io.WriteString(w, "done")
	})

	lis := newListener(t)
	s := NewServer(&http.Server{Handler: handler}, lis)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	startErr := make(chan error, 1)
	go func() { startErr <- graceful.Start(ctx, s) }()

	type response struct {
		body string
		err  error
	}
	respCh := make(chan response, 1)
	go func() {
		resp, err := http.Get("http://" + lis.Addr().String())
		if err != nil {
			respCh <- response{err: err}
			return
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		respCh <- response{body: string(body), err: err}
	}()

	select {
	case <-reached:
	case <-time.After(time.Second):
		t.Fatal("expected request to reach the handler")
	}

	// act
	cancel()

	// assert
	select {
	case err := <-startErr:
		t.Fatalf("expected shutdown to wait for the in-flight request, returned %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(release)

	select {
	case resp := <-respCh:
		require.NoError(t, resp.err)
		assert.Equal(t, "done", resp.body)
	case <-time.After(time.Second):
		t.Fatal("expected in-flight request to complete")
	}

	select {
	case err := <-startErr:
		assert.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("expected graceful.Start to return after shutdown")
	}

	_, err := net.Dial("tcp", lis.Addr().String())
	assert.Error(t, err, "expected listener to be closed")
}

type mockHTTPServer struct {
	mock.Mock
}

func (m *mockHTTPServer) Serve(lis net.Listener) error {
	args := m.Called(lis)
	return args.Error(0)
}

func (m *mockHTTPServer) Shutdown(ctx context.Context) error {
	args := m.Called(ctx)
	return args.Error(0)
}

func (m *mockHTTPServer) Close() error {
	args := m.Called()
	return args.Error(0)
}

func newListener(t testing.TB) net.Listener {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { lis.Close() })
	return lis
}
