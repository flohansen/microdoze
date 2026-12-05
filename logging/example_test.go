package logging_test

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/flohansen/microdoze/instrumentation"
	"github.com/flohansen/microdoze/logging"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// newExampleLogger returns a logger like instrumentation.NewLogger that omits
// the time and duration, so the output is stable.
func newExampleLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey || a.Key == "duration" {
				return slog.Attr{}
			}
			return a
		},
	}))
}

// Records logged with the request context include the method. The finished
// call itself is discarded here.
func ExampleUnaryServerInterceptor() {
	logger := instrumentation.NewLogger(&instrumentation.LoggerConfig{
		Format: instrumentation.LogFormatPlain,
		Writer: os.Stdout,
	})
	logger = slog.New(&dropTime{logger.Handler()})
	interceptor := logging.UnaryServerInterceptor(logging.WithLogger(slog.New(slog.DiscardHandler)))

	_, _ = interceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/svc/Method"},
		func(ctx context.Context, req any) (any, error) {
			logger.InfoContext(ctx, "handling request")
			return nil, nil
		},
	)

	// Output:
	// level=INFO msg="handling request" grpc.method=/svc/Method
}

// Each finished call is logged with its method, status code, duration and
// error.
func ExampleUnaryServerInterceptor_logsCall() {
	interceptor := logging.UnaryServerInterceptor(logging.WithLogger(newExampleLogger()))

	_, _ = interceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/svc/Method"},
		func(ctx context.Context, req any) (any, error) {
			return nil, status.Error(codes.Internal, "broken")
		},
	)

	// Output:
	// level=ERROR msg="finished call" grpc.method=/svc/Method grpc.code=Internal error="rpc error: code = Internal desc = broken"
}

// dropTime removes the time from records, so the output is stable.
type dropTime struct {
	slog.Handler
}

func (h *dropTime) Handle(ctx context.Context, r slog.Record) error {
	r.Time = time.Time{}
	return h.Handler.Handle(ctx, r)
}
