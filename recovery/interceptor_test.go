package recovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const testMethod = "/test.Service/Method"

type ctxKey struct{}

// newTestLogger returns a JSON logger writing to the returned buffer.
func newTestLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewJSONHandler(&buf, nil)), &buf
}

// captureDefaultLogger sets the default logger to a JSON handler writing to
// the returned buffer until the test ends.
func captureDefaultLogger(t *testing.T) *bytes.Buffer {
	t.Helper()
	logger, buf := newTestLogger()
	orig := slog.Default()
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(orig) })
	return buf
}

// decodeLines decodes every JSON log line in buf.
func decodeLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	dec := json.NewDecoder(buf)
	for dec.More() {
		var m map[string]any
		require.NoError(t, dec.Decode(&m))
		out = append(out, m)
	}
	return out
}

func assertPanicRecord(t *testing.T, buf *bytes.Buffer, wantType, wantMessage string) {
	t.Helper()
	lines := decodeLines(t, buf)
	require.Len(t, lines, 1)
	rec := lines[0]
	assert.Equal(t, "ERROR", rec["level"])
	assert.Equal(t, "rpc handler panicked", rec["msg"])
	assert.Equal(t, wantType, rec["exception.type"])
	assert.Equal(t, wantMessage, rec["exception.message"])
	stack, ok := rec["exception.stacktrace"].(string)
	require.True(t, ok, "exception.stacktrace should be a string")
	assert.Contains(t, stack, "runtime/debug.Stack")
	assert.Contains(t, stack, "panic(", "stack trace should include the panicking frames")
}

type fakeServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *fakeServerStream) Context() context.Context { return s.ctx }

func TestUnaryServerInterceptor(t *testing.T) {
	info := &grpc.UnaryServerInfo{FullMethod: testMethod}

	t.Run("passes through response and error", func(t *testing.T) {
		logger, buf := newTestLogger()
		interceptor := UnaryServerInterceptor(WithLogger(logger))
		wantErr := errors.New("handler error")

		resp, err := interceptor(context.Background(), "req", info, func(ctx context.Context, req any) (any, error) {
			return "resp", wantErr
		})

		assert.Equal(t, "resp", resp)
		assert.Same(t, wantErr, err)
		assert.Empty(t, buf.String())
	})

	t.Run("panic returns internal error", func(t *testing.T) {
		captureDefaultLogger(t)
		interceptor := UnaryServerInterceptor()

		resp, err := interceptor(context.Background(), "req", info, func(ctx context.Context, req any) (any, error) {
			panic("boom")
		})

		assert.Nil(t, resp)
		assert.Equal(t, codes.Internal, status.Code(err))
		assert.NotContains(t, err.Error(), "boom", "panic value must not leak to the client")
	})

	t.Run("panic is logged to the default logger", func(t *testing.T) {
		buf := captureDefaultLogger(t)
		interceptor := UnaryServerInterceptor()

		_, _ = interceptor(context.Background(), "req", info, func(ctx context.Context, req any) (any, error) {
			panic("boom")
		})

		assertPanicRecord(t, buf, "string", "boom")
	})

	t.Run("default logger is read at panic time", func(t *testing.T) {
		interceptor := UnaryServerInterceptor()
		buf := captureDefaultLogger(t)

		_, _ = interceptor(context.Background(), "req", info, func(ctx context.Context, req any) (any, error) {
			panic("boom")
		})

		assertPanicRecord(t, buf, "string", "boom")
	})

	t.Run("panic is logged to WithLogger", func(t *testing.T) {
		defaultBuf := captureDefaultLogger(t)
		logger, buf := newTestLogger()
		interceptor := UnaryServerInterceptor(WithLogger(logger))

		_, _ = interceptor(context.Background(), "req", info, func(ctx context.Context, req any) (any, error) {
			panic(errors.New("boom"))
		})

		assertPanicRecord(t, buf, "*errors.errorString", "boom")
		assert.Empty(t, defaultBuf.String(), "default logger should not be used")
	})

	t.Run("WithLogger nil keeps default logger", func(t *testing.T) {
		buf := captureDefaultLogger(t)
		interceptor := UnaryServerInterceptor(WithLogger(nil))

		_, err := interceptor(context.Background(), "req", info, func(ctx context.Context, req any) (any, error) {
			panic("boom")
		})

		assert.Equal(t, codes.Internal, status.Code(err))
		assertPanicRecord(t, buf, "string", "boom")
	})

	t.Run("WithRecoveryHandler is called", func(t *testing.T) {
		logger, _ := newTestLogger()
		wantErr := status.Error(codes.Unavailable, "custom")
		ctx := context.WithValue(context.Background(), ctxKey{}, "value")
		var gotCtx context.Context
		var gotPanic any
		interceptor := UnaryServerInterceptor(
			WithLogger(logger),
			WithRecoveryHandler(func(ctx context.Context, p any) error {
				gotCtx, gotPanic = ctx, p
				return wantErr
			}),
		)

		_, err := interceptor(ctx, "req", info, func(ctx context.Context, req any) (any, error) {
			panic("boom")
		})

		assert.Same(t, wantErr, err)
		assert.Equal(t, "boom", gotPanic)
		require.NotNil(t, gotCtx)
		assert.Equal(t, "value", gotCtx.Value(ctxKey{}))
	})

	t.Run("WithRecoveryHandler nil keeps default", func(t *testing.T) {
		logger, _ := newTestLogger()
		interceptor := UnaryServerInterceptor(WithLogger(logger), WithRecoveryHandler(nil))

		_, err := interceptor(context.Background(), "req", info, func(ctx context.Context, req any) (any, error) {
			panic("boom")
		})

		assert.Equal(t, codes.Internal, status.Code(err))
	})
}

func TestStreamServerInterceptor(t *testing.T) {
	info := &grpc.StreamServerInfo{FullMethod: testMethod}
	newStream := func() *fakeServerStream {
		return &fakeServerStream{ctx: context.WithValue(context.Background(), ctxKey{}, "value")}
	}

	t.Run("passes through error", func(t *testing.T) {
		logger, buf := newTestLogger()
		interceptor := StreamServerInterceptor(WithLogger(logger))
		wantErr := errors.New("handler error")

		err := interceptor(nil, newStream(), info, func(srv any, ss grpc.ServerStream) error {
			return wantErr
		})

		assert.Same(t, wantErr, err)
		assert.Empty(t, buf.String())
	})

	t.Run("panic returns internal error", func(t *testing.T) {
		captureDefaultLogger(t)
		interceptor := StreamServerInterceptor()

		err := interceptor(nil, newStream(), info, func(srv any, ss grpc.ServerStream) error {
			panic("boom")
		})

		assert.Equal(t, codes.Internal, status.Code(err))
		assert.NotContains(t, err.Error(), "boom", "panic value must not leak to the client")
	})

	t.Run("panic is logged to WithLogger", func(t *testing.T) {
		defaultBuf := captureDefaultLogger(t)
		logger, buf := newTestLogger()
		interceptor := StreamServerInterceptor(WithLogger(logger))

		_ = interceptor(nil, newStream(), info, func(srv any, ss grpc.ServerStream) error {
			panic("boom")
		})

		assertPanicRecord(t, buf, "string", "boom")
		assert.Empty(t, defaultBuf.String(), "default logger should not be used")
	})

	t.Run("WithRecoveryHandler receives stream context", func(t *testing.T) {
		logger, _ := newTestLogger()
		wantErr := status.Error(codes.Unavailable, "custom")
		var gotCtx context.Context
		var gotPanic any
		interceptor := StreamServerInterceptor(
			WithLogger(logger),
			WithRecoveryHandler(func(ctx context.Context, p any) error {
				gotCtx, gotPanic = ctx, p
				return wantErr
			}),
		)

		err := interceptor(nil, newStream(), info, func(srv any, ss grpc.ServerStream) error {
			panic("boom")
		})

		assert.Same(t, wantErr, err)
		assert.Equal(t, "boom", gotPanic)
		require.NotNil(t, gotCtx)
		assert.Equal(t, "value", gotCtx.Value(ctxKey{}))
	})
}
