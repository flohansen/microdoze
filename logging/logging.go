// Package logging adds request information to the context of gRPC calls and
// logs each finished call.
//
// The interceptors store the full method name as the grpc.method attr with
// [instrumentation.ContextWithAttrs], so loggers created by
// [instrumentation.NewLogger] add it to every record logged with the request
// context. Add them first in the chain, so later interceptors such as
// recovery log with the enriched context and the call log sees their
// errors:
//
//	srv := grpcserver.New(grpcserver.WithServerOptions(
//		grpc.ChainUnaryInterceptor(
//			logging.UnaryServerInterceptor(),
//			recovery.UnaryServerInterceptor(),
//		),
//		grpc.ChainStreamInterceptor(
//			logging.StreamServerInterceptor(),
//			recovery.StreamServerInterceptor(),
//		),
//	))
package logging

import (
	"context"
	"log/slog"
	"time"

	"github.com/flohansen/microdoze/instrumentation"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// LevelFunc returns the level used to log a finished call with code.
type LevelFunc func(code codes.Code) slog.Level

// UnaryServerInterceptor returns an interceptor that adds the method to the
// context of unary calls and logs each finished call with its method, status
// code, duration and error, if any.
func UnaryServerInterceptor(opts ...Option) grpc.UnaryServerInterceptor {
	o := newOptions(opts)
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := handler(withMethod(ctx, info.FullMethod), req)
		o.logCall(ctx, info.FullMethod, start, err)
		return resp, err
	}
}

// StreamServerInterceptor returns an interceptor that adds the method to the
// context of streams and logs each finished stream with its method, status
// code, duration and error, if any.
func StreamServerInterceptor(opts ...Option) grpc.StreamServerInterceptor {
	o := newOptions(opts)
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		start := time.Now()
		ctx := ss.Context()
		err := handler(srv, &serverStream{ServerStream: ss, ctx: withMethod(ctx, info.FullMethod)})
		o.logCall(ctx, info.FullMethod, start, err)
		return err
	}
}

// serverStream overrides the context of the wrapped stream.
type serverStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *serverStream) Context() context.Context {
	return s.ctx
}

func withMethod(ctx context.Context, method string) context.Context {
	return instrumentation.ContextWithAttrs(ctx, slog.String("grpc.method", method))
}

// options holds the configuration collected from [Option] values.
type options struct {
	logger    *slog.Logger
	levelFunc LevelFunc
}

// Option configures the interceptors.
type Option func(o *options)

func newOptions(opts []Option) *options {
	o := &options{levelFunc: DefaultLevel}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

// logCall logs a finished call. It logs with the context passed to the
// interceptor rather than the enriched one and adds the method explicitly, so
// the record contains it once, whether or not the logger reads context attrs.
func (o *options) logCall(ctx context.Context, method string, start time.Time, err error) {
	logger := o.logger
	if logger == nil {
		logger = slog.Default()
	}

	code := status.Code(err)
	attrs := []slog.Attr{
		slog.String("grpc.method", method),
		slog.String("grpc.code", code.String()),
		slog.Duration("duration", time.Since(start)),
	}
	if err != nil {
		attrs = append(attrs, slog.String("error", err.Error()))
	}
	logger.LogAttrs(ctx, o.levelFunc(code), "finished call", attrs...)
}

// DefaultLevel logs codes caused by the server, like Internal or
// Unavailable, at error level, codes that may need attention, like
// PermissionDenied, at warning level and all other codes, including OK and
// client errors like InvalidArgument, at info level.
func DefaultLevel(code codes.Code) slog.Level {
	switch code {
	case codes.Unknown, codes.DeadlineExceeded, codes.Internal, codes.Unavailable, codes.DataLoss:
		return slog.LevelError
	case codes.PermissionDenied, codes.ResourceExhausted, codes.FailedPrecondition,
		codes.Aborted, codes.OutOfRange, codes.Unimplemented:
		return slog.LevelWarn
	default:
		return slog.LevelInfo
	}
}

// WithLogger sets the logger used to log finished calls. It defaults to
// [slog.Default] at the time of logging.
func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		o.logger = logger
	}
}

// WithLevelFunc sets the function that picks the level of logged calls.
// It defaults to [DefaultLevel].
func WithLevelFunc(levelFunc LevelFunc) Option {
	return func(o *options) {
		o.levelFunc = levelFunc
	}
}
