package gracefulgrpc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/flohansen/microdoze/v2/graceful"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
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
			name:     "server stopped is not an error",
			serveErr: grpc.ErrServerStopped,
			wantErr:  nil,
		},
		{
			name:     "wrapped server stopped is not an error",
			serveErr: fmt.Errorf("serve: %w", grpc.ErrServerStopped),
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
			grpcServer := new(mockGRPCServer)
			grpcServer.On("Serve", lis).
				Return(tt.serveErr)
			s := NewServer(grpcServer, lis)

			// act
			err := s.Start(t.Context())

			// assert
			if tt.wantErr != nil {
				assert.ErrorContains(t, err, *tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			grpcServer.AssertExpectations(t)
		})
	}
}

func TestServer_Stop(t *testing.T) {
	t.Run("graceful stop completes", func(t *testing.T) {
		// arrange
		grpcServer := new(mockGRPCServer)
		grpcServer.On("GracefulStop").
			Return()
		s := NewServer(grpcServer, newListener(t))

		// act
		err := s.Stop(t.Context())

		// assert
		assert.NoError(t, err)
		grpcServer.AssertNotCalled(t, "Stop")
		grpcServer.AssertExpectations(t)
	})

	t.Run("context done forces stop", func(t *testing.T) {
		// arrange
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()

		// GracefulStop blocks until Stop is called, like grpc.Server with
		// an RPC that never finishes.
		stopped := make(chan struct{})
		grpcServer := new(mockGRPCServer)
		grpcServer.On("GracefulStop").
			Run(func(mock.Arguments) { <-stopped }).
			Return()
		grpcServer.On("Stop").
			Run(func(mock.Arguments) { close(stopped) }).
			Return()
		s := NewServer(grpcServer, newListener(t))

		// act
		err := s.Stop(ctx)

		// assert
		assert.ErrorIs(t, err, context.DeadlineExceeded)
		grpcServer.AssertExpectations(t)
	})
}

func TestServer_GracefulShutdown(t *testing.T) {
	// arrange
	reached := make(chan struct{})
	release := make(chan struct{})
	lis := newListener(t)
	s := NewServer(newBlockingGRPCServer(reached, release), lis)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	startErr := make(chan error, 1)
	go func() { startErr <- graceful.Start(ctx, s) }()

	rpcErr := make(chan error, 1)
	go func() { rpcErr <- invokeBlock(t, lis.Addr().String()) }()

	select {
	case <-reached:
	case <-time.After(time.Second):
		t.Fatal("expected RPC to reach the handler")
	}

	// act
	cancel()

	// assert
	select {
	case err := <-startErr:
		t.Fatalf("expected shutdown to wait for the in-flight RPC, returned %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(release)

	select {
	case err := <-rpcErr:
		assert.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("expected in-flight RPC to complete")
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

func TestServer_ForcedShutdown(t *testing.T) {
	// arrange
	reached := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	lis := newListener(t)
	s := NewServer(newBlockingGRPCServer(reached, release), lis)

	startErr := make(chan error, 1)
	go func() { startErr <- s.Start(t.Context()) }()

	rpcErr := make(chan error, 1)
	go func() { rpcErr <- invokeBlock(t, lis.Addr().String()) }()

	select {
	case <-reached:
	case <-time.After(time.Second):
		t.Fatal("expected RPC to reach the handler")
	}

	stopCtx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	// act
	err := s.Stop(stopCtx)

	// assert
	assert.ErrorIs(t, err, context.DeadlineExceeded)

	select {
	case err := <-rpcErr:
		assert.Equal(t, codes.Unavailable, status.Code(err))
	case <-time.After(time.Second):
		t.Fatal("expected in-flight RPC to be aborted")
	}

	select {
	case err := <-startErr:
		assert.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("expected Start to return after forced stop")
	}
}

// newBlockingGRPCServer returns a grpc.Server that answers every RPC only
// after closing reached and waiting for release.
func newBlockingGRPCServer(reached chan<- struct{}, release <-chan struct{}) *grpc.Server {
	return grpc.NewServer(grpc.UnknownServiceHandler(func(_ any, stream grpc.ServerStream) error {
		if err := stream.RecvMsg(&emptypb.Empty{}); err != nil {
			return err
		}
		close(reached)
		<-release
		return stream.SendMsg(&emptypb.Empty{})
	}))
}

func invokeBlock(t testing.TB, addr string) error {
	conn, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Invoke(t.Context(), "/test.Blocking/Block", &emptypb.Empty{}, &emptypb.Empty{})
}

type mockGRPCServer struct {
	mock.Mock
}

func (m *mockGRPCServer) Serve(lis net.Listener) error {
	args := m.Called(lis)
	return args.Error(0)
}

func (m *mockGRPCServer) GracefulStop() {
	m.Called()
}

func (m *mockGRPCServer) Stop() {
	m.Called()
}

func newListener(t testing.TB) net.Listener {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { lis.Close() })
	return lis
}
