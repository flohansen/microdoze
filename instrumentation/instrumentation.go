package instrumentation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/go-logr/logr"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/trace"
)

// Instrument is a component that must be shut down to release its resources
// and flush pending telemetry, such as an OpenTelemetry provider.
type Instrument interface {
	Shutdown(ctx context.Context) error
}

// Instruments is a list of [Instrument] values that are shut down together.
type Instruments []Instrument

// Shutdown shuts down all instruments concurrently, each with a timeout of
// five seconds, and returns their errors joined with [errors.Join].
func (is Instruments) Shutdown(ctx context.Context) error {
	var wg sync.WaitGroup
	errs := make([]error, len(is))

	for i, inst := range is {
		wg.Go(func() {
			errs[i] = shutdownWithTimeout(ctx, inst)
		})
	}

	wg.Wait()
	return errors.Join(errs...)
}

// cleanupOnErr shuts down the instruments after a failed setup and returns
// err joined with any shutdown error. The shutdown ignores the cancellation
// of ctx, so instruments are released even if ctx is done.
func (is Instruments) cleanupOnErr(ctx context.Context, err error) error {
	shutdownErr := is.Shutdown(context.WithoutCancel(ctx))
	return errors.Join(err, shutdownErr)
}

// ShutdownFunc shuts down everything [New] set up. It is safe to call with a
// context that is detached from the one passed to [New], for example via
// [context.WithoutCancel].
type ShutdownFunc func(ctx context.Context) error

// New sets up logging, tracing and metrics from the environment (see
// [WithFromEnv]) and installs them globally.
//
// It sets the [slog.Default] logger to one built with [NewLoggerHandler]. If
// OTEL_LOGS_EXPORTER selects an exporter, records at or above LOG_LEVEL are
// also sent to the provider from [NewLoggerProvider]. The tracer and meter
// providers from [NewTracerProvider] and [NewMeterProvider] are installed with
// [otel.SetTracerProvider] and [otel.SetMeterProvider]. OpenTelemetry's
// internal logs and errors are written to the same logger.
//
// If setup fails, providers created so far are shut down and the globals are
// left unchanged. Otherwise the caller must call the returned [ShutdownFunc]
// before exiting to flush pending telemetry.
func New(ctx context.Context) (ShutdownFunc, error) {
	options := newInstrumentationOptsFromEnv()

	var err error
	var lp *log.LoggerProvider
	var tp *trace.TracerProvider
	var mp *metric.MeterProvider

	var instruments Instruments
	if options.loggerProvider.Exporter != ExporterNone {
		lp, err = NewLoggerProvider(ctx, options.loggerProvider)
		if err != nil {
			return nil, instruments.cleanupOnErr(ctx, fmt.Errorf("new logger provider: %w", err))
		}
		instruments = append(instruments, lp)
	}
	if options.tracerProvider.Exporter != ExporterNone {
		tp, err = NewTracerProvider(ctx, options.tracerProvider)
		if err != nil {
			return nil, instruments.cleanupOnErr(ctx, fmt.Errorf("new tracer provider: %w", err))
		}
		instruments = append(instruments, tp)
	}
	if options.meterProvider.Exporter != ExporterNone {
		mp, err = NewMeterProvider(ctx, options.meterProvider)
		if err != nil {
			return nil, instruments.cleanupOnErr(ctx, fmt.Errorf("new meter provider: %w", err))
		}
		instruments = append(instruments, mp)
	}

	loggerHandler := NewLoggerHandler(options.logger)
	if lp != nil {
		loggerHandler = slog.NewMultiHandler(
			loggerHandler,
			&levelHandler{
				// The bridge takes trace ids from the context itself, but
				// knows nothing about attributes from ContextWithAttrs.
				Handler: newContextHandler(otelslog.NewHandler(
					"github.com/flohansen/microdoze/instrumentation",
					otelslog.WithLoggerProvider(lp),
				)),
				level: options.logger.Level,
			},
		)
	}

	logger := slog.New(loggerHandler)
	slog.SetDefault(logger)
	otel.SetLogger(logr.FromSlogHandler(logger.Handler()))
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		logger.Error("opentelemetry error", "error", err)
	}))

	if lp != nil {
		otel.SetLoggerProvider(lp)
	}
	if tp != nil {
		otel.SetTracerProvider(tp)
	}
	if mp != nil {
		otel.SetMeterProvider(mp)
	}

	return instruments.Shutdown, nil
}

// shutdownWithTimeout shuts down inst with a timeout of five seconds and logs
// the error, if any.
func shutdownWithTimeout(ctx context.Context, inst Instrument) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	err := inst.Shutdown(ctx)
	if err != nil {
		slog.Error("failed to shutdown instrument", "error", err)
	}

	return err
}

// instrumentationOpts holds the configuration used by [New].
type instrumentationOpts struct {
	logger         *LoggerConfig
	loggerProvider *LoggerProviderConfig
	tracerProvider *TracerProviderConfig
	meterProvider  *MeterProviderConfig
}

// newInstrumentationOptsFromEnv reads all configuration with [WithFromEnv].
func newInstrumentationOptsFromEnv() *instrumentationOpts {
	return &instrumentationOpts{
		logger:         NewLoggerConfig(WithFromEnv()),
		loggerProvider: NewLoggerProviderConfig(WithFromEnv()),
		tracerProvider: NewTracerProviderConfig(WithFromEnv()),
		meterProvider:  NewMeterProviderConfig(WithFromEnv()),
	}
}
