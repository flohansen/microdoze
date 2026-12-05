package recovery_test

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/flohansen/microdoze/recovery"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func ExampleUnaryServerInterceptor() {
	interceptor := recovery.UnaryServerInterceptor(recovery.WithLogger(slog.New(slog.DiscardHandler)))

	_, err := interceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/svc/Method"},
		func(ctx context.Context, req any) (any, error) {
			panic("boom")
		},
	)
	fmt.Println(status.Code(err))

	// Output:
	// Internal
}

// A custom handler decides which error the client receives.
func ExampleWithHandler() {
	interceptor := recovery.UnaryServerInterceptor(
		recovery.WithLogger(slog.New(slog.DiscardHandler)),
		recovery.WithHandler(func(ctx context.Context, p any) error {
			return status.Errorf(codes.Unavailable, "try again later")
		}),
	)

	_, err := interceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/svc/Method"},
		func(ctx context.Context, req any) (any, error) {
			panic("boom")
		},
	)
	fmt.Println(err)

	// Output:
	// rpc error: code = Unavailable desc = try again later
}
