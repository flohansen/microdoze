package graceful

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

type fakeGRPCServer struct {
	serveErr      error
	blockGraceful bool
	stopCalled    atomic.Bool
	stopped       chan struct{}
}

func newFakeGRPCServer() *fakeGRPCServer {
	return &fakeGRPCServer{stopped: make(chan struct{})}
}

func (f *fakeGRPCServer) Serve(lis net.Listener) error {
	return f.serveErr
}

func (f *fakeGRPCServer) GracefulStop() {
	if f.blockGraceful {
		<-f.stopped
	}
}

func (f *fakeGRPCServer) Stop() {
	f.stopCalled.Store(true)
	close(f.stopped)
}

func TestGRPCServer_Serve(t *testing.T) {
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
			name:     "server stopped is ignored",
			serveErr: grpc.ErrServerStopped,
		},
		{
			name:     "other errors are returned",
			serveErr: errServe,
			wantErr:  errServe,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakeGRPCServer()
			fake.serveErr = tt.serveErr
			s := &grpcServer{s: fake}

			err := s.Serve(nil)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestGRPCServer_Shutdown(t *testing.T) {
	t.Run("graceful stop completes", func(t *testing.T) {
		fake := newFakeGRPCServer()
		s := &grpcServer{s: fake}

		err := s.Shutdown(t.Context())

		assert.NoError(t, err)
		assert.False(t, fake.stopCalled.Load())
	})

	t.Run("forces stop when context expires", func(t *testing.T) {
		fake := newFakeGRPCServer()
		fake.blockGraceful = true
		s := &grpcServer{s: fake}

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()

		err := s.Shutdown(ctx)

		assert.NoError(t, err)
		assert.True(t, fake.stopCalled.Load())
	})
}

func TestStartGRPCServer(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	server := grpc.NewServer()
	healthpb.RegisterHealthServer(server, health.NewServer())

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- StartGRPCServer(ctx, lis, server)
	}()

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	defer conn.Close()

	res, err := healthpb.NewHealthClient(conn).Check(t.Context(), &healthpb.HealthCheckRequest{})
	require.NoError(t, err)
	assert.Equal(t, healthpb.HealthCheckResponse_SERVING, res.GetStatus())

	cancel()

	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}
}
