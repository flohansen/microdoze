package instrumentation

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

// captureDefaultLogger sets the default logger to a JSON handler at debug
// level writing to the returned buffer until the test ends.
func captureDefaultLogger(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(orig) })
	return &buf
}

func TestLoggingUnaryServerInterceptor(t *testing.T) {
	tests := []struct {
		name          string
		err           error
		wantLevel     string
		wantStatus    string
		wantErrorType string
	}{
		{
			name:       "success",
			wantLevel:  "INFO",
			wantStatus: "OK",
		},
		{
			name:       "client error has no error type",
			err:        status.Error(codes.NotFound, "missing"),
			wantLevel:  "WARN",
			wantStatus: "NOT_FOUND",
		},
		{
			name:       "cancelled uses spec spelling",
			err:        status.Error(codes.Canceled, "gone"),
			wantLevel:  "WARN",
			wantStatus: "CANCELLED",
		},
		{
			name:          "internal is logged as error",
			err:           status.Error(codes.Internal, "boom"),
			wantLevel:     "ERROR",
			wantStatus:    "INTERNAL",
			wantErrorType: "INTERNAL",
		},
		{
			name:          "server error sets error type",
			err:           status.Error(codes.DeadlineExceeded, "slow"),
			wantLevel:     "WARN",
			wantStatus:    "DEADLINE_EXCEEDED",
			wantErrorType: "DEADLINE_EXCEEDED",
		},
		{
			name:          "plain error is unknown",
			err:           errors.New("plain"),
			wantLevel:     "WARN",
			wantStatus:    "UNKNOWN",
			wantErrorType: "UNKNOWN",
		},
		{
			name:       "code outside the spec uses its number",
			err:        status.Error(codes.Code(99), "odd"),
			wantLevel:  "WARN",
			wantStatus: "99",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			buf := captureDefaultLogger(t)
			interceptor := LoggingUnaryServerInterceptor()
			info := &grpc.UnaryServerInfo{FullMethod: "/pkg.EchoService/Echo"}
			handler := func(ctx context.Context, req any) (any, error) {
				return "resp", tt.err
			}

			// act
			resp, err := interceptor(context.Background(), "req", info, handler)

			// assert
			assert.Equal(t, "resp", resp)
			assert.Equal(t, tt.err, err)
			lines := decodeLines(t, buf)
			require.Len(t, lines, 1)
			want := map[string]any{
				"level":           tt.wantLevel,
				"msg":             "rpc request",
				"rpc.status_code": tt.wantStatus,
			}
			if tt.wantErrorType != "" {
				want["error.type"] = tt.wantErrorType
			}
			assert.Equal(t, want, lines[0])
		})
	}
}

// loggingCall runs the interceptor with the default logger from
// NewLoggerHandler around a handler that logs "inside" and returns err, and
// returns the decoded log lines.
func loggingCall(t *testing.T, ctx context.Context, err error) []map[string]any {
	t.Helper()
	var buf bytes.Buffer
	orig := slog.Default()
	slog.SetDefault(slog.New(NewLoggerHandler(&LoggerConfig{Writer: &buf})))
	t.Cleanup(func() { slog.SetDefault(orig) })
	info := &grpc.UnaryServerInfo{FullMethod: "/pkg.EchoService/Echo"}
	handler := func(ctx context.Context, req any) (any, error) {
		slog.InfoContext(ctx, "inside")
		return nil, err
	}

	_, gotErr := LoggingUnaryServerInterceptor()(ctx, nil, info, handler)
	require.Equal(t, err, gotErr)
	return decodeLines(t, &buf)
}

// With the handler from NewLoggerHandler, every record logged during the call
// carries the call attributes, and the final one adds the outcome, each
// attribute exactly once.
func TestLoggingUnaryServerInterceptor_WithLoggerHandler(t *testing.T) {
	// arrange
	ctx := peer.NewContext(spanContext(t), &peer.Peer{
		Addr: &net.TCPAddr{IP: net.ParseIP("10.1.2.80"), Port: 4711},
	})

	// act
	lines := loggingCall(t, ctx, status.Error(codes.Internal, "boom"))

	// assert
	require.Len(t, lines, 2)
	call := map[string]any{
		"rpc.system.name":      "grpc",
		"rpc.method":           "pkg.EchoService/Echo",
		"network.peer.address": "10.1.2.80",
		"network.peer.port":    float64(4711),
		"trace_id":             testTraceID,
		"span_id":              testSpanID,
	}
	inside := map[string]any{"level": "INFO", "msg": "inside"}
	final := map[string]any{
		"level": "ERROR", "msg": "rpc request",
		"rpc.status_code": "INTERNAL", "error.type": "INTERNAL",
	}
	for k, v := range call {
		inside[k] = v
		final[k] = v
	}
	assert.Equal(t, inside, lines[0])
	assert.Equal(t, final, lines[1])
}

// The JSON decoder keeps the last of duplicate keys, so count them in the
// raw output.
func TestLoggingUnaryServerInterceptor_NoDuplicateKeys(t *testing.T) {
	// arrange
	var buf bytes.Buffer
	orig := slog.Default()
	slog.SetDefault(slog.New(NewLoggerHandler(&LoggerConfig{Writer: &buf})))
	t.Cleanup(func() { slog.SetDefault(orig) })
	info := &grpc.UnaryServerInfo{FullMethod: "/pkg.EchoService/Echo"}
	handler := func(context.Context, any) (any, error) { return nil, nil }

	// act
	_, err := LoggingUnaryServerInterceptor()(context.Background(), nil, info, handler)

	// assert
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(buf.String(), `"rpc.method"`))
}

func TestLoggingUnaryServerInterceptor_Peer(t *testing.T) {
	tests := []struct {
		name string
		// noPeer leaves the peer out of the context; otherwise it is added
		// with addr, which may be nil.
		noPeer      bool
		addr        net.Addr
		wantAddress any
		wantPort    any
	}{
		{
			name:   "no peer",
			noPeer: true,
		},
		{
			name: "peer without address",
		},
		{
			name:        "ipv4",
			addr:        &net.TCPAddr{IP: net.ParseIP("10.1.2.80"), Port: 4711},
			wantAddress: "10.1.2.80",
			wantPort:    float64(4711),
		},
		{
			name:        "ipv6",
			addr:        net.TCPAddrFromAddrPort(netip.MustParseAddrPort("[::1]:4711")),
			wantAddress: "::1",
			wantPort:    float64(4711),
		},
		{
			name:        "ipv4 mapped ipv6 is unmapped",
			addr:        net.TCPAddrFromAddrPort(netip.MustParseAddrPort("[::ffff:10.1.2.80]:4711")),
			wantAddress: "10.1.2.80",
			wantPort:    float64(4711),
		},
		{
			name:        "unix socket has no port",
			addr:        &net.UnixAddr{Name: "/tmp/my.sock", Net: "unix"},
			wantAddress: "/tmp/my.sock",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			ctx := context.Background()
			if !tt.noPeer {
				ctx = peer.NewContext(ctx, &peer.Peer{Addr: tt.addr})
			}

			// act
			lines := loggingCall(t, ctx, nil)

			// assert
			require.Len(t, lines, 2)
			for _, line := range lines {
				assert.Equal(t, tt.wantAddress, line["network.peer.address"])
				assert.Equal(t, tt.wantPort, line["network.peer.port"])
			}
		})
	}
}

// fakeServerStream is a grpc.ServerStream whose Context returns ctx. Calling
// any other method panics.
type fakeServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *fakeServerStream) Context() context.Context { return s.ctx }

func TestLoggingStreamServerInterceptor(t *testing.T) {
	tests := []struct {
		name          string
		err           error
		wantLevel     string
		wantStatus    string
		wantErrorType string
	}{
		{
			name:       "success",
			wantLevel:  "INFO",
			wantStatus: "OK",
		},
		{
			name:       "client error has no error type",
			err:        status.Error(codes.NotFound, "missing"),
			wantLevel:  "WARN",
			wantStatus: "NOT_FOUND",
		},
		{
			name:          "internal is logged as error",
			err:           status.Error(codes.Internal, "boom"),
			wantLevel:     "ERROR",
			wantStatus:    "INTERNAL",
			wantErrorType: "INTERNAL",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			buf := captureDefaultLogger(t)
			interceptor := LoggingStreamServerInterceptor()
			info := &grpc.StreamServerInfo{FullMethod: "/pkg.EchoService/Stream"}
			handler := func(srv any, ss grpc.ServerStream) error {
				return tt.err
			}

			// act
			err := interceptor(nil, &fakeServerStream{ctx: context.Background()}, info, handler)

			// assert
			assert.Equal(t, tt.err, err)
			lines := decodeLines(t, buf)
			require.Len(t, lines, 1)
			want := map[string]any{
				"level":           tt.wantLevel,
				"msg":             "rpc request",
				"rpc.status_code": tt.wantStatus,
			}
			if tt.wantErrorType != "" {
				want["error.type"] = tt.wantErrorType
			}
			assert.Equal(t, want, lines[0])
		})
	}
}

// The handler's stream carries the call attributes in its context, so records
// logged with it carry them too, each exactly once, and the stream's original
// context values are kept.
func TestLoggingStreamServerInterceptor_WithLoggerHandler(t *testing.T) {
	// arrange
	type ctxKey struct{}
	var buf bytes.Buffer
	orig := slog.Default()
	slog.SetDefault(slog.New(NewLoggerHandler(&LoggerConfig{Writer: &buf})))
	t.Cleanup(func() { slog.SetDefault(orig) })
	ctx := peer.NewContext(spanContext(t), &peer.Peer{
		Addr: &net.TCPAddr{IP: net.ParseIP("10.1.2.80"), Port: 4711},
	})
	ctx = context.WithValue(ctx, ctxKey{}, "value")
	info := &grpc.StreamServerInfo{FullMethod: "/pkg.EchoService/Stream"}
	var gotValue any
	handler := func(srv any, ss grpc.ServerStream) error {
		gotValue = ss.Context().Value(ctxKey{})
		slog.InfoContext(ss.Context(), "inside")
		return status.Error(codes.Internal, "boom")
	}

	// act
	err := LoggingStreamServerInterceptor()(nil, &fakeServerStream{ctx: ctx}, info, handler)

	// assert
	require.Equal(t, codes.Internal, status.Code(err))
	assert.Equal(t, "value", gotValue)
	assert.Equal(t, 2, strings.Count(buf.String(), `"rpc.method"`), "once per record")
	lines := decodeLines(t, &buf)
	require.Len(t, lines, 2)
	call := map[string]any{
		"rpc.system.name":      "grpc",
		"rpc.method":           "pkg.EchoService/Stream",
		"network.peer.address": "10.1.2.80",
		"network.peer.port":    float64(4711),
		"trace_id":             testTraceID,
		"span_id":              testSpanID,
	}
	inside := map[string]any{"level": "INFO", "msg": "inside"}
	final := map[string]any{
		"level": "ERROR", "msg": "rpc request",
		"rpc.status_code": "INTERNAL", "error.type": "INTERNAL",
	}
	for k, v := range call {
		inside[k] = v
		final[k] = v
	}
	assert.Equal(t, inside, lines[0])
	assert.Equal(t, final, lines[1])
}
