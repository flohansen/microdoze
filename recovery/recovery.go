// Package recovery turns panics in request handlers into errors, so a single
// failing request does not crash the whole server.
//
// Add the interceptors first in the chain, so they also recover panics in
// the interceptors that follow:
//
//	srv := grpcserver.New(grpcserver.WithServerOptions(
//		grpc.ChainUnaryInterceptor(recovery.UnaryServerInterceptor()),
//		grpc.ChainStreamInterceptor(recovery.StreamServerInterceptor()),
//	))
package recovery

import (
	"context"
	"log/slog"
	"runtime/debug"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// HandlerFunc returns the error sent to the client for a recovered panic p.
type HandlerFunc func(ctx context.Context, p any) error

// UnaryServerInterceptor returns an interceptor that recovers panics in unary
// handlers. It logs the panic with its stack trace and, by default, returns
// an error with code Internal that does not expose the panic value.
func UnaryServerInterceptor(opts ...Option) grpc.UnaryServerInterceptor {
	o := newOptions(opts)
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if p := recover(); p != nil {
				err = o.recover(ctx, info.FullMethod, p)
			}
		}()
		return handler(ctx, req)
	}
}

// StreamServerInterceptor returns an interceptor that recovers panics in
// stream handlers. It logs the panic with its stack trace and, by default,
// returns an error with code Internal that does not expose the panic value.
func StreamServerInterceptor(opts ...Option) grpc.StreamServerInterceptor {
	o := newOptions(opts)
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		defer func() {
			if p := recover(); p != nil {
				err = o.recover(ss.Context(), info.FullMethod, p)
			}
		}()
		return handler(srv, ss)
	}
}

// options holds the configuration collected from [Option] values.
type options struct {
	logger  *slog.Logger
	handler HandlerFunc
}

// Option configures the interceptors.
type Option func(o *options)

func newOptions(opts []Option) *options {
	o := &options{handler: defaultHandler}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

func (o *options) recover(ctx context.Context, method string, p any) error {
	logger := o.logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.ErrorContext(ctx, "recovered from panic",
		slog.String("method", method),
		slog.Any("panic", p),
		slog.String("stack", string(debug.Stack())),
	)
	return o.handler(ctx, p)
}

func defaultHandler(context.Context, any) error {
	return status.Error(codes.Internal, "internal error")
}

// WithLogger sets the logger used to log recovered panics. It defaults to
// [slog.Default] at the time of the panic.
func WithLogger(logger *slog.Logger) Option {
	return func(o *options) {
		o.logger = logger
	}
}

// WithHandler sets the function that returns the error sent to the client.
// The panic is logged regardless of the handler.
func WithHandler(handler HandlerFunc) Option {
	return func(o *options) {
		o.handler = handler
	}
}
