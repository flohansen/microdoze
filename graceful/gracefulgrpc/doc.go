// Package gracefulgrpc runs a [google.golang.org/grpc.Server] with
// [graceful.Start], so it shuts down gracefully when a context is cancelled.
//
// Wrap the server and its listener with [NewServer] and pass the result to
// [graceful.Start]. It serves until ctx is cancelled, then waits for in-flight
// RPCs to finish before returning:
//
//	lis, err := net.Listen("tcp", ":9090")
//	if err != nil {
//		return err
//	}
//	srv := grpc.NewServer()
//	pb.RegisterGreeterServer(srv, &greeter{})
//	return graceful.Start(ctx, gracefulgrpc.NewServer(srv, lis))
//
// If RPCs are still running when the stop timeout expires, the server closes
// all connections; see [Server.Stop].
package gracefulgrpc
