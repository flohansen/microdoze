package instrumentation

import (
	"context"
	"log/slog"
	"net/netip"
	"strings"

	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	rpccode "google.golang.org/genproto/googleapis/rpc/code"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

// LoggingUnaryServerInterceptor returns a [grpc.UnaryServerInterceptor] that
// attaches the OpenTelemetry semantic convention attributes of the call to
// its context with [ContextWithAttrs]: rpc.system.name, rpc.method, and
// network.peer.address and network.peer.port if the peer is known. With the
// handlers from [NewLoggerHandler] and [New], every record the call logs with
// its context carries them.
//
// When the call returns, it is logged with the [slog.Default] logger at
// [slog.LevelInfo] on success, [slog.LevelError] for [codes.Internal] and
// [slog.LevelWarn] for every other error. That record adds the outcome:
// rpc.status_code, and error.type for codes that count as server errors.
func LoggingUnaryServerInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		ctx = ContextWithAttrs(ctx, callAttrs(ctx, info.FullMethod)...)
		resp, err := handler(ctx, req)
		logCall(ctx, err)
		return resp, err
	}
}

// LoggingStreamServerInterceptor returns a [grpc.StreamServerInterceptor]
// that does for streaming calls what [LoggingUnaryServerInterceptor] does for
// unary ones. The handler gets a [grpc.ServerStream] whose Context carries the
// attributes of the call, and the call is logged once when the handler
// returns, not for each message.
func LoggingStreamServerInterceptor() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		ctx := ss.Context()
		ctx = ContextWithAttrs(ctx, callAttrs(ctx, info.FullMethod)...)
		err := handler(srv, &serverStream{ServerStream: ss, ctx: ctx})
		logCall(ctx, err)
		return err
	}
}

// serverStream is a [grpc.ServerStream] whose Context returns ctx.
type serverStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *serverStream) Context() context.Context { return s.ctx }

// logCall logs the outcome of the call whose context is ctx and which
// returned err, as described in [LoggingUnaryServerInterceptor].
func logCall(ctx context.Context, err error) {
	code := status.Code(err)
	statusCode := grpcStatusCode(code)
	attrs := []slog.Attr{
		slog.String(string(semconv.RPCStatusCodeKey), statusCode),
	}
	if isGRPCServerError(code) {
		attrs = append(attrs, slog.String(string(semconv.ErrorTypeKey), statusCode))
	}

	lvl := slog.LevelInfo
	if err != nil {
		if code == codes.Internal {
			lvl = slog.LevelError
		} else {
			lvl = slog.LevelWarn
		}
	}

	slog.LogAttrs(ctx, lvl, "rpc request", attrs...)
}

// callAttrs returns the attributes that describe the call to fullMethod, such
// as "/pkg.Service/Method", whose context is ctx.
func callAttrs(ctx context.Context, fullMethod string) []slog.Attr {
	attrs := []slog.Attr{
		slog.String(string(semconv.RPCSystemNameKey), semconv.RPCSystemNameGRPC.Value.AsString()),
		slog.String(string(semconv.RPCMethodKey), strings.TrimPrefix(fullMethod, "/")),
	}
	return append(attrs, peerAttrs(ctx)...)
}

// grpcStatusCode returns the rpc.status_code value for c: its name in the gRPC
// specification, such as "DEADLINE_EXCEEDED", or the number for codes outside
// it. [codes.Code.String] uses a different spelling ("DeadlineExceeded"), so
// the name comes from the matching [rpccode.Code] enum instead.
func grpcStatusCode(c codes.Code) string {
	return rpccode.Code(c).String()
}

// isGRPCServerError reports whether c counts as an error on the server side
// under the gRPC semantic conventions, which decides whether error.type is
// set. Codes such as [codes.NotFound] describe the request, not a failure of
// the server, and do not count.
func isGRPCServerError(c codes.Code) bool {
	switch c {
	case codes.Unknown, codes.DeadlineExceeded, codes.Unimplemented,
		codes.Internal, codes.Unavailable, codes.DataLoss:
		return true
	default:
		return false
	}
}

// peerAttrs returns network.peer.address and network.peer.port for the peer
// in ctx (see [peer.FromContext]). An address without a port, such as a Unix
// socket, is returned as is without a port. It returns nil if ctx has no peer.
func peerAttrs(ctx context.Context) []slog.Attr {
	p, ok := peer.FromContext(ctx)
	if !ok || p.Addr == nil {
		return nil
	}

	addr := p.Addr.String()
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		return []slog.Attr{slog.String(string(semconv.NetworkPeerAddressKey), addr)}
	}
	return []slog.Attr{
		slog.String(string(semconv.NetworkPeerAddressKey), ap.Addr().Unmap().String()),
		slog.Int(string(semconv.NetworkPeerPortKey), int(ap.Port())),
	}
}
