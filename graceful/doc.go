// Package graceful runs a long-lived component, such as a server, until a
// context is cancelled and then shuts it down gracefully.
//
// A component implements [StartStopper]: its Start method runs it and blocks,
// its Stop method asks it to finish its in-flight work and return. The
// function [Start] calls the component's Start method, waits for ctx to be
// cancelled, then calls its Stop method with a context that expires after the
// stop timeout. Pair it with [os/signal.NotifyContext] to stop on SIGINT or
// SIGTERM:
//
//	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
//	defer stop()
//
//	return graceful.Start(ctx, srv, graceful.WithStopTimeout(30*time.Second))
//
// If the component's Start method fails before ctx is cancelled, [Start]
// returns that error without calling Stop.
//
// The packages [github.com/flohansen/microdoze/graceful/gracefulhttp] and
// [github.com/flohansen/microdoze/graceful/gracefulgrpc] provide a
// [StartStopper] for HTTP and gRPC servers.
package graceful
