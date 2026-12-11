// Package recovery provides gRPC server interceptors that recover from panics
// in handlers and turn them into errors, so a panic fails the call instead of
// crashing the server.
//
// A panic is logged at [log/slog.LevelError] with the call's context and the
// OpenTelemetry semantic convention attributes exception.type,
// exception.message and exception.stacktrace. Unless [WithLogger] is given,
// the [log/slog.Default] logger at the time of the panic is used, so the
// logger installed by instrumentation.New is picked up even if the
// interceptor was created before it.
//
// The record carries no attributes about the call itself. Chain the
// interceptors inside instrumentation.LoggingUnaryServerInterceptor and
// instrumentation.LoggingStreamServerInterceptor: they add rpc.method,
// rpc.system.name and the peer address to the context, which the handlers
// from the instrumentation package attach to the panic record, and they log
// the failed call with the status code returned by the [RecoveryHandler]:
//
//	grpc.NewServer(
//		grpc.ChainUnaryInterceptor(
//			instrumentation.LoggingUnaryServerInterceptor(),
//			recovery.UnaryServerInterceptor(),
//		),
//		grpc.ChainStreamInterceptor(
//			instrumentation.LoggingStreamServerInterceptor(),
//			recovery.StreamServerInterceptor(),
//		),
//	)
//
// Chained outside them, a panic would skip the logging interceptor, and the
// call would not be logged.
package recovery
