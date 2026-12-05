package recovery

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (f *fakeServerStream) Context() context.Context {
	return f.ctx
}

func TestUnaryServerInterceptor(t *testing.T) {
	errHandler := errors.New("handler failed")
	errCustom := errors.New("custom")

	tests := []struct {
		name     string
		handler  grpc.UnaryHandler
		opts     []Option
		wantResp any
		wantErr  error
		wantCode codes.Code
		wantLog  bool
	}{
		{
			name:     "passes through response",
			handler:  func(ctx context.Context, req any) (any, error) { return "ok", nil },
			wantResp: "ok",
		},
		{
			name:    "passes through error",
			handler: func(ctx context.Context, req any) (any, error) { return nil, errHandler },
			wantErr: errHandler,
		},
		{
			name:     "recovers panic",
			handler:  func(ctx context.Context, req any) (any, error) { panic("boom") },
			wantCode: codes.Internal,
			wantLog:  true,
		},
		{
			name:     "recovers panic with nil",
			handler:  func(ctx context.Context, req any) (any, error) { panic(nil) },
			wantCode: codes.Internal,
			wantLog:  true,
		},
		{
			name:    "uses custom handler",
			handler: func(ctx context.Context, req any) (any, error) { panic("boom") },
			opts: []Option{WithHandler(func(ctx context.Context, p any) error {
				return errCustom
			})},
			wantErr: errCustom,
			wantLog: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			opts := append([]Option{WithLogger(slog.New(slog.NewTextHandler(&buf, nil)))}, tt.opts...)
			interceptor := UnaryServerInterceptor(opts...)

			resp, err := interceptor(context.Background(), "req", &grpc.UnaryServerInfo{FullMethod: "/svc/Method"}, tt.handler)

			assert.Equal(t, tt.wantResp, resp)
			switch {
			case tt.wantErr != nil:
				assert.ErrorIs(t, err, tt.wantErr)
			case tt.wantCode != codes.OK:
				assert.Equal(t, tt.wantCode, status.Code(err))
			default:
				assert.NoError(t, err)
			}
			if tt.wantLog {
				assert.Contains(t, buf.String(), "recovered from panic")
				assert.Contains(t, buf.String(), "method=/svc/Method")
				assert.Contains(t, buf.String(), "recovery_test.go")
			} else {
				assert.Empty(t, buf.String())
			}
		})
	}
}

func TestUnaryServerInterceptor_DoesNotExposePanicValue(t *testing.T) {
	interceptor := UnaryServerInterceptor(WithLogger(slog.New(slog.DiscardHandler)))

	_, err := interceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, func(ctx context.Context, req any) (any, error) {
		panic("secret")
	})

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret")
}

func TestUnaryServerInterceptor_HandlerReceivesPanicValue(t *testing.T) {
	var got any
	interceptor := UnaryServerInterceptor(
		WithLogger(slog.New(slog.DiscardHandler)),
		WithHandler(func(ctx context.Context, p any) error {
			got = p
			return nil
		}),
	)

	_, _ = interceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, func(ctx context.Context, req any) (any, error) {
		panic("boom")
	})

	assert.Equal(t, "boom", got)
}

func TestStreamServerInterceptor(t *testing.T) {
	errHandler := errors.New("handler failed")

	tests := []struct {
		name     string
		handler  grpc.StreamHandler
		wantErr  error
		wantCode codes.Code
		wantLog  bool
	}{
		{
			name:    "passes through nil",
			handler: func(srv any, ss grpc.ServerStream) error { return nil },
		},
		{
			name:    "passes through error",
			handler: func(srv any, ss grpc.ServerStream) error { return errHandler },
			wantErr: errHandler,
		},
		{
			name:     "recovers panic",
			handler:  func(srv any, ss grpc.ServerStream) error { panic("boom") },
			wantCode: codes.Internal,
			wantLog:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			interceptor := StreamServerInterceptor(WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))
			ss := &fakeServerStream{ctx: context.Background()}

			err := interceptor(nil, ss, &grpc.StreamServerInfo{FullMethod: "/svc/Stream"}, tt.handler)

			switch {
			case tt.wantErr != nil:
				assert.ErrorIs(t, err, tt.wantErr)
			case tt.wantCode != codes.OK:
				assert.Equal(t, tt.wantCode, status.Code(err))
			default:
				assert.NoError(t, err)
			}
			if tt.wantLog {
				assert.Contains(t, buf.String(), "recovered from panic")
				assert.Contains(t, buf.String(), "method=/svc/Stream")
			} else {
				assert.Empty(t, buf.String())
			}
		})
	}
}

func TestRecover_DefaultsToSlogDefault(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	interceptor := UnaryServerInterceptor()
	_, _ = interceptor(context.Background(), nil, &grpc.UnaryServerInfo{}, func(ctx context.Context, req any) (any, error) {
		panic("boom")
	})

	assert.Contains(t, buf.String(), "recovered from panic")
}
