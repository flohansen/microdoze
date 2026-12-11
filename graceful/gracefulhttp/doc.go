// Package gracefulhttp runs a [net/http.Server] with [graceful.Start], so it
// shuts down gracefully when a context is cancelled.
//
// Wrap the server and its listener with [NewServer] and pass the result to
// [graceful.Start]. It serves until ctx is cancelled, then waits for in-flight
// requests to finish before returning:
//
//	lis, err := net.Listen("tcp", ":8080")
//	if err != nil {
//		return err
//	}
//	srv := &http.Server{Handler: mux}
//	return graceful.Start(ctx, gracefulhttp.NewServer(srv, lis))
//
// If requests are still running when the stop timeout expires, the server
// closes all connections; see [Server.Stop].
package gracefulhttp
