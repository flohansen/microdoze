package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/flohansen/microdoze/instrumentation"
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

func newTestLogger(buf *bytes.Buffer) *slog.Logger {
	return instrumentation.NewLogger(&instrumentation.LoggerConfig{
		Level:  instrumentation.LogLevelDebug,
		Writer: buf,
	})
}

func parseRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var records []map[string]any
	for line := range strings.Lines(buf.String()) {
		var record map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &record))
		records = append(records, record)
	}
	return records
}

func TestUnaryServerInterceptor_AddsMethodToContext(t *testing.T) {
	var buf bytes.Buffer
	logger := newTestLogger(&buf)
	interceptor := UnaryServerInterceptor(WithLogger(logger))

	_, err := interceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/svc/Method"},
		func(ctx context.Context, req any) (any, error) {
			logger.InfoContext(ctx, "in handler")
			return nil, nil
		},
	)

	require.NoError(t, err)
	records := parseRecords(t, &buf)
	require.Len(t, records, 2)
	assert.Equal(t, "in handler", records[0]["msg"])
	assert.Equal(t, "/svc/Method", records[0]["grpc.method"])
	assert.Equal(t, "finished call", records[1]["msg"])
}

func TestUnaryServerInterceptor_LogsCall(t *testing.T) {
	errPlain := errors.New("plain")

	tests := []struct {
		name      string
		opts      []Option
		handler   grpc.UnaryHandler
		wantResp  any
		wantErr   error
		wantLevel string
		wantCode  string
	}{
		{
			name:      "logs success at info",
			handler:   func(ctx context.Context, req any) (any, error) { return "ok", nil },
			wantResp:  "ok",
			wantLevel: "INFO",
			wantCode:  "OK",
		},
		{
			name: "logs client error at info",
			handler: func(ctx context.Context, req any) (any, error) {
				return nil, status.Error(codes.InvalidArgument, "bad")
			},
			wantErr:   status.Error(codes.InvalidArgument, "bad"),
			wantLevel: "INFO",
			wantCode:  "InvalidArgument",
		},
		{
			name: "logs server error at error",
			handler: func(ctx context.Context, req any) (any, error) {
				return nil, status.Error(codes.Internal, "broken")
			},
			wantErr:   status.Error(codes.Internal, "broken"),
			wantLevel: "ERROR",
			wantCode:  "Internal",
		},
		{
			name:      "logs non-status error as unknown",
			handler:   func(ctx context.Context, req any) (any, error) { return nil, errPlain },
			wantErr:   errPlain,
			wantLevel: "ERROR",
			wantCode:  "Unknown",
		},
		{
			name: "uses custom level func",
			opts: []Option{WithLevelFunc(func(codes.Code) slog.Level { return slog.LevelDebug })},
			handler: func(ctx context.Context, req any) (any, error) {
				return nil, status.Error(codes.Internal, "broken")
			},
			wantErr:   status.Error(codes.Internal, "broken"),
			wantLevel: "DEBUG",
			wantCode:  "Internal",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			opts := append([]Option{WithLogger(newTestLogger(&buf))}, tt.opts...)
			interceptor := UnaryServerInterceptor(opts...)

			resp, err := interceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/svc/Method"}, tt.handler)

			assert.Equal(t, tt.wantResp, resp)
			assert.Equal(t, tt.wantErr, err)
			records := parseRecords(t, &buf)
			require.Len(t, records, 1)
			assert.Equal(t, "finished call", records[0]["msg"])
			assert.Equal(t, tt.wantLevel, records[0]["level"])
			assert.Equal(t, "/svc/Method", records[0]["grpc.method"])
			assert.Equal(t, tt.wantCode, records[0]["grpc.code"])
			assert.Contains(t, records[0], "duration")
			if tt.wantErr != nil {
				assert.Equal(t, tt.wantErr.Error(), records[0]["error"])
			} else {
				assert.NotContains(t, records[0], "error")
			}
		})
	}
}

func TestUnaryServerInterceptor_LogContainsMethodOnce(t *testing.T) {
	var buf bytes.Buffer
	interceptor := UnaryServerInterceptor(WithLogger(newTestLogger(&buf)))

	_, err := interceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/svc/Method"},
		func(ctx context.Context, req any) (any, error) { return nil, nil },
	)

	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(buf.String(), "grpc.method"))
}

func TestUnaryServerInterceptor_DefaultsToSlogDefault(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(newTestLogger(&buf))
	t.Cleanup(func() { slog.SetDefault(prev) })

	interceptor := UnaryServerInterceptor()
	_, _ = interceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/svc/Method"},
		func(ctx context.Context, req any) (any, error) { return nil, nil },
	)

	assert.Contains(t, buf.String(), "finished call")
}

func TestStreamServerInterceptor(t *testing.T) {
	var buf bytes.Buffer
	logger := newTestLogger(&buf)
	interceptor := StreamServerInterceptor(WithLogger(logger))
	ss := &fakeServerStream{ctx: context.Background()}

	err := interceptor(nil, ss, &grpc.StreamServerInfo{FullMethod: "/svc/Stream"},
		func(srv any, ss grpc.ServerStream) error {
			logger.InfoContext(ss.Context(), "in handler")
			return status.Error(codes.Unavailable, "gone")
		},
	)

	assert.Equal(t, codes.Unavailable, status.Code(err))
	records := parseRecords(t, &buf)
	require.Len(t, records, 2)
	assert.Equal(t, "in handler", records[0]["msg"])
	assert.Equal(t, "/svc/Stream", records[0]["grpc.method"])
	assert.Equal(t, "finished call", records[1]["msg"])
	assert.Equal(t, "ERROR", records[1]["level"])
	assert.Equal(t, "/svc/Stream", records[1]["grpc.method"])
	assert.Equal(t, "Unavailable", records[1]["grpc.code"])
}

func TestDefaultLevel(t *testing.T) {
	tests := []struct {
		code codes.Code
		want slog.Level
	}{
		{codes.OK, slog.LevelInfo},
		{codes.Canceled, slog.LevelInfo},
		{codes.InvalidArgument, slog.LevelInfo},
		{codes.NotFound, slog.LevelInfo},
		{codes.AlreadyExists, slog.LevelInfo},
		{codes.Unauthenticated, slog.LevelInfo},
		{codes.PermissionDenied, slog.LevelWarn},
		{codes.ResourceExhausted, slog.LevelWarn},
		{codes.FailedPrecondition, slog.LevelWarn},
		{codes.Aborted, slog.LevelWarn},
		{codes.OutOfRange, slog.LevelWarn},
		{codes.Unimplemented, slog.LevelWarn},
		{codes.Unknown, slog.LevelError},
		{codes.DeadlineExceeded, slog.LevelError},
		{codes.Internal, slog.LevelError},
		{codes.Unavailable, slog.LevelError},
		{codes.DataLoss, slog.LevelError},
	}

	for _, tt := range tests {
		t.Run(tt.code.String(), func(t *testing.T) {
			assert.Equal(t, tt.want, DefaultLevel(tt.code))
		})
	}
}
