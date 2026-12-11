package recovery

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"

	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// UnaryServerInterceptor returns a [grpc.UnaryServerInterceptor] that recovers
// from a panic in the handler. It logs the panic, then returns the error of
// the [RecoveryHandler] in its place. The default handler is
// [DefaultRecoveryHandler]. See the package documentation for the record it
// logs and where to put it in an interceptor chain.
func UnaryServerInterceptor(opts ...Option) grpc.UnaryServerInterceptor {
	options := newOptions(opts...)

	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if rec := recover(); rec != nil {
				err = options.recover(ctx, rec)
			}
		}()
		return handler(ctx, req)
	}
}

// StreamServerInterceptor returns a [grpc.StreamServerInterceptor] that
// recovers from a panic in the handler, like [UnaryServerInterceptor]. It logs
// the panic with the stream's context.
func StreamServerInterceptor(opts ...Option) grpc.StreamServerInterceptor {
	options := newOptions(opts...)

	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		defer func() {
			if rec := recover(); rec != nil {
				err = options.recover(ss.Context(), rec)
			}
		}()
		return handler(srv, ss)
	}
}

// RecoveryHandler returns the error the call fails with after its handler
// panicked with p. ctx is the context of the call.
type RecoveryHandler func(ctx context.Context, p any) error

// DefaultRecoveryHandler returns a [codes.Internal] error. Its message does
// not include p, so the panic value is never sent to the client.
func DefaultRecoveryHandler(_ context.Context, _ any) error {
	return status.Error(codes.Internal, "internal error")
}

type options struct {
	// logger is nil unless set with [WithLogger], so that [slog.Default] is
	// read when a panic is logged, not when the interceptor is created.
	logger          *slog.Logger
	recoveryHandler RecoveryHandler
}

func newOptions(opts ...Option) *options {
	o := &options{
		recoveryHandler: DefaultRecoveryHandler,
	}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

// recover logs the panic p of the call whose context is ctx and returns the
// error of the recovery handler. It must be called from the deferred function
// that recovered p, so that the stack trace includes the panicking frames.
func (o *options) recover(ctx context.Context, p any) error {
	logger := o.logger
	if logger == nil {
		logger = slog.Default()
	}

	logger.LogAttrs(ctx, slog.LevelError, "rpc handler panicked",
		slog.String(string(semconv.ExceptionTypeKey), fmt.Sprintf("%T", p)),
		slog.String(string(semconv.ExceptionMessageKey), fmt.Sprint(p)),
		slog.String(string(semconv.ExceptionStacktraceKey), string(debug.Stack())),
	)
	return o.recoveryHandler(ctx, p)
}

// Option configures [UnaryServerInterceptor] and [StreamServerInterceptor].
type Option func(opts *options)

// WithLogger returns an [Option] that logs panics with logger instead of the
// [slog.Default] logger. A nil logger is ignored.
func WithLogger(logger *slog.Logger) Option {
	return func(opts *options) {
		if logger == nil {
			return
		}
		opts.logger = logger
	}
}

// WithRecoveryHandler returns an [Option] that sets the [RecoveryHandler]
// whose error is returned after a panic. A nil handler is ignored.
func WithRecoveryHandler(handler RecoveryHandler) Option {
	return func(opts *options) {
		if handler == nil {
			return
		}
		opts.recoveryHandler = handler
	}
}
