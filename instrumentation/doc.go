// Package instrumentation sets up structured logging, tracing and metrics with
// OpenTelemetry, configured from environment variables.
//
// Most services only need [New], which reads the configuration with
// [WithFromEnv], installs the [log/slog] default logger and the global
// OpenTelemetry providers, and returns a [ShutdownFunc] that flushes them:
//
//	shutdown, err := instrumentation.New(ctx)
//	if err != nil {
//		return err
//	}
//	defer shutdown(context.WithoutCancel(ctx))
//
// The building blocks [NewLoggerHandler], [NewLoggerProvider],
// [NewTracerProvider] and [NewMeterProvider] can also be used on their own.
package instrumentation
