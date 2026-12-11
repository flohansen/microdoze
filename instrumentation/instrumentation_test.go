package instrumentation

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/log/global"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

type fakeInstrument struct {
	err         error
	called      bool
	hasDeadline bool
	deadline    time.Time
	ctxErr      error
}

func (f *fakeInstrument) Shutdown(ctx context.Context) error {
	f.called = true
	f.deadline, f.hasDeadline = ctx.Deadline()
	f.ctxErr = ctx.Err()
	if f.ctxErr != nil {
		return f.ctxErr
	}
	return f.err
}

func TestInstruments_Shutdown(t *testing.T) {
	errA := errors.New("a failed")
	errB := errors.New("b failed")

	tests := []struct {
		name        string
		cancelled   bool
		instruments []*fakeInstrument
		wantErrs    []error
	}{
		{
			name: "no instruments",
		},
		{
			name:        "all succeed",
			instruments: []*fakeInstrument{{}, {}},
		},
		{
			name:        "joins errors",
			instruments: []*fakeInstrument{{err: errA}, {}, {err: errB}},
			wantErrs:    []error{errA, errB},
		},
		{
			name:        "passes parent cancellation",
			cancelled:   true,
			instruments: []*fakeInstrument{{}},
			wantErrs:    []error{context.Canceled},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancelled {
				cancel()
			}
			var is Instruments
			for _, inst := range tt.instruments {
				is = append(is, inst)
			}
			start := time.Now()

			// act
			err := is.Shutdown(ctx)

			// assert
			if len(tt.wantErrs) == 0 {
				assert.NoError(t, err)
			}
			for _, want := range tt.wantErrs {
				assert.ErrorIs(t, err, want)
			}
			for _, inst := range tt.instruments {
				assert.True(t, inst.called)
				require.True(t, inst.hasDeadline, "shutdown should get a timeout")
				assert.WithinDuration(t, start.Add(5*time.Second), inst.deadline, time.Second)
			}
		})
	}
}

func TestInstruments_CleanupOnErr(t *testing.T) {
	// arrange
	setupErr := errors.New("setup failed")
	shutdownErr := errors.New("shutdown failed")
	inst := &fakeInstrument{err: shutdownErr}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// act
	err := Instruments{inst}.cleanupOnErr(ctx, setupErr)

	// assert
	assert.ErrorIs(t, err, setupErr)
	assert.ErrorIs(t, err, shutdownErr)
	assert.True(t, inst.called)
	assert.NoError(t, inst.ctxErr, "cleanup should not inherit the cancellation")
}

// restoreGlobals resets everything New changes when the test ends.
func restoreGlobals(t *testing.T) {
	t.Helper()
	logger := slog.Default()
	lp := global.GetLoggerProvider()
	tp := otel.GetTracerProvider()
	mp := otel.GetMeterProvider()
	t.Cleanup(func() {
		slog.SetDefault(logger)
		if global.GetLoggerProvider() != lp {
			global.SetLoggerProvider(lp)
		}
		if otel.GetTracerProvider() != tp {
			otel.SetTracerProvider(tp)
		}
		if otel.GetMeterProvider() != mp {
			otel.SetMeterProvider(mp)
		}
		otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) {}))
	})
}

func TestNew(t *testing.T) {
	tests := []struct {
		name       string
		env        map[string]string
		wantErr    string
		wantLogger bool
		wantTracer bool
		wantMeter  bool
	}{
		{
			name: "no exporters set no providers",
		},
		{
			name: "otlp exporters set providers",
			env: map[string]string{
				"OTEL_LOGS_EXPORTER":          "otlp",
				"OTEL_TRACES_EXPORTER":        "otlp",
				"OTEL_METRICS_EXPORTER":       "otlp",
				"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
			},
			wantLogger: true,
			wantTracer: true,
			wantMeter:  true,
		},
		{
			name: "logger provider error",
			env: map[string]string{
				"OTEL_LOGS_EXPORTER":       "otlp",
				"OTEL_RESOURCE_ATTRIBUTES": "invalid",
			},
			wantErr: "new logger provider",
		},
		{
			name: "tracer provider error",
			env: map[string]string{
				"OTEL_TRACES_EXPORTER":     "otlp",
				"OTEL_RESOURCE_ATTRIBUTES": "invalid",
			},
			wantErr: "new tracer provider",
		},
		{
			name: "meter provider error",
			env: map[string]string{
				"OTEL_METRICS_EXPORTER":    "otlp",
				"OTEL_RESOURCE_ATTRIBUTES": "invalid",
			},
			wantErr: "new meter provider",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			srv := newOTLPServer(t)
			env := map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": srv.URL}
			for k, v := range tt.env {
				env[k] = v
			}
			setEnv(t, env)
			restoreGlobals(t)
			ctx := context.Background()

			// act
			shutdown, err := New(ctx)

			// assert
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				assert.Nil(t, shutdown)
			} else {
				require.NoError(t, err)
				defer func() { assert.NoError(t, shutdown(ctx)) }()
			}
			_, isLogger := global.GetLoggerProvider().(*sdklog.LoggerProvider)
			_, isTracer := otel.GetTracerProvider().(*sdktrace.TracerProvider)
			_, isMeter := otel.GetMeterProvider().(*sdkmetric.MeterProvider)
			assert.Equal(t, tt.wantLogger, isLogger)
			assert.Equal(t, tt.wantTracer, isTracer)
			assert.Equal(t, tt.wantMeter, isMeter)
		})
	}
}

func TestNew_DefaultLoggerUsesLogLevel(t *testing.T) {
	// arrange
	setEnv(t, map[string]string{"LOG_LEVEL": "warning"})
	restoreGlobals(t)
	ctx := context.Background()

	// act
	shutdown, err := New(ctx)
	require.NoError(t, err)
	defer func() { assert.NoError(t, shutdown(ctx)) }()

	// assert
	assert.False(t, slog.Default().Enabled(ctx, slog.LevelInfo))
	assert.True(t, slog.Default().Enabled(ctx, slog.LevelWarn))
}

func TestNew_LogsGoToStdoutAndExporter(t *testing.T) {
	// arrange
	srv := newOTLPServer(t)
	setEnv(t, map[string]string{
		"LOG_LEVEL":                   "info",
		"OTEL_LOGS_EXPORTER":          "otlp",
		"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
		"OTEL_EXPORTER_OTLP_ENDPOINT": srv.URL,
	})
	restoreGlobals(t)
	read := captureStdout(t)
	ctx := spanContext(t)

	shutdown, err := New(ctx)
	require.NoError(t, err)

	// act
	slog.DebugContext(ctx, "debug-msg")
	slog.InfoContext(ctx, "info-msg")
	slog.With("k", "v").DebugContext(ctx, "with-debug-msg")
	slog.With("k", "v").InfoContext(ctx, "with-info-msg")
	slog.Default().WithGroup("g").DebugContext(ctx, "group-debug-msg")
	slog.Default().WithGroup("g").InfoContext(ctx, "group-info-msg")
	slog.InfoContext(ContextWithAttrs(ctx, slog.String("ctx-key", "ctx-value")), "ctx-msg")
	require.NoError(t, shutdown(context.Background()))
	stdout := read()

	// assert
	exported := string(srv.body("/v1/logs"))
	for _, out := range []string{stdout, exported} {
		assert.Contains(t, out, "info-msg")
		assert.Contains(t, out, "with-info-msg")
		assert.Contains(t, out, "group-info-msg")
		assert.Contains(t, out, "ctx-value", "context attributes reach every sink")
		assert.NotContains(t, out, "debug-msg")
	}
	assert.Contains(t, stdout, `"trace_id":"`+testTraceID+`"`)
	assert.NotContains(t, stdout, `"g":{"trace_id"`)
}

func TestNew_OtelErrorsAreLogged(t *testing.T) {
	// arrange
	setEnv(t, nil)
	restoreGlobals(t)
	read := captureStdout(t)
	ctx := context.Background()

	shutdown, err := New(ctx)
	require.NoError(t, err)
	defer func() { assert.NoError(t, shutdown(ctx)) }()

	// act
	otel.Handle(errors.New("boom"))
	stdout := read()

	// assert
	line, _, _ := strings.Cut(stdout, "\n")
	assert.Contains(t, line, `"level":"ERROR"`)
	assert.Contains(t, line, `"msg":"opentelemetry error"`)
	assert.Contains(t, line, `"error":"boom"`)
}
