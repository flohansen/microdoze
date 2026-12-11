package instrumentation

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
)

func TestParseLogFormat(t *testing.T) {
	tests := []struct {
		in   string
		want LogFormat
	}{
		{in: "plain", want: LogFormatPlain},
		{in: "PLAIN", want: LogFormatPlain},
		{in: "json", want: LogFormatJSON},
		{in: "", want: LogFormatJSON},
		{in: "xml", want: LogFormatJSON},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			assert.Equal(t, tt.want, ParseLogFormat(tt.in))
		})
	}
}

func TestParseLogLevel(t *testing.T) {
	tests := []struct {
		in   string
		want slog.Level
	}{
		{in: "debug", want: slog.LevelDebug},
		{in: "DEBUG", want: slog.LevelDebug},
		{in: "info", want: slog.LevelInfo},
		{in: "warn", want: slog.LevelWarn},
		{in: "WARN", want: slog.LevelWarn},
		{in: "warning", want: slog.LevelWarn},
		{in: "error", want: slog.LevelError},
		{in: "", want: slog.LevelInfo},
		{in: "verbose", want: slog.LevelInfo},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			assert.Equal(t, tt.want, ParseLogLevel(tt.in))
		})
	}
}

// captureStdout replaces os.Stdout with a pipe until the returned function is
// called, which restores it and returns everything written.
func captureStdout(t *testing.T) func() string {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	orig := os.Stdout
	os.Stdout = w

	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()

	restored := false
	restore := func() string {
		if restored {
			return ""
		}
		restored = true
		os.Stdout = orig
		_ = w.Close()
		return <-done
	}
	t.Cleanup(func() { restore() })
	return restore
}

func TestNewLoggerHandler(t *testing.T) {
	tests := []struct {
		name string
		cfg  func(w io.Writer) *LoggerConfig
		// stdout checks os.Stdout instead of the buffer.
		stdout   bool
		wantLogs []string
		notLogs  []string
	}{
		{
			name:     "nil config writes json to stdout at info",
			cfg:      func(io.Writer) *LoggerConfig { return nil },
			stdout:   true,
			wantLogs: []string{`"msg":"info"`},
			notLogs:  []string{`"msg":"debug"`},
		},
		{
			name:     "no writer writes to stdout",
			cfg:      func(io.Writer) *LoggerConfig { return &LoggerConfig{} },
			stdout:   true,
			wantLogs: []string{`"msg":"info"`},
		},
		{
			name:     "zero format is json",
			cfg:      func(w io.Writer) *LoggerConfig { return &LoggerConfig{Writer: w} },
			wantLogs: []string{`"msg":"info"`},
		},
		{
			name:     "json format",
			cfg:      func(w io.Writer) *LoggerConfig { return &LoggerConfig{Format: LogFormatJSON, Writer: w} },
			wantLogs: []string{`"msg":"info"`},
		},
		{
			name:     "plain format",
			cfg:      func(w io.Writer) *LoggerConfig { return &LoggerConfig{Format: LogFormatPlain, Writer: w} },
			wantLogs: []string{"msg=info"},
			notLogs:  []string{`"msg"`},
		},
		{
			name: "level filters records",
			cfg: func(w io.Writer) *LoggerConfig {
				return &LoggerConfig{Level: slog.LevelWarn, Format: LogFormatJSON, Writer: w}
			},
			wantLogs: []string{`"msg":"warn"`},
			notLogs:  []string{`"msg":"debug"`, `"msg":"info"`},
		},
		{
			name: "debug level",
			cfg: func(w io.Writer) *LoggerConfig {
				return &LoggerConfig{Level: slog.LevelDebug, Format: LogFormatJSON, Writer: w}
			},
			wantLogs: []string{`"msg":"debug"`, `"msg":"info"`},
		},
		{
			name: "adds trace ids",
			cfg: func(w io.Writer) *LoggerConfig {
				return &LoggerConfig{Format: LogFormatJSON, Writer: w}
			},
			wantLogs: []string{`"trace_id":"` + testTraceID + `"`, `"span_id":"` + testSpanID + `"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			var buf bytes.Buffer
			var read func() string
			if tt.stdout {
				read = captureStdout(t)
			}
			logger := slog.New(NewLoggerHandler(tt.cfg(&buf)))
			ctx := spanContext(t)

			// act
			logger.DebugContext(ctx, "debug")
			logger.InfoContext(ctx, "info")
			logger.WarnContext(ctx, "warn")

			// assert
			out := buf.String()
			if tt.stdout {
				out = read()
			}
			for _, want := range tt.wantLogs {
				assert.Contains(t, out, want)
			}
			for _, not := range tt.notLogs {
				assert.NotContains(t, out, not)
			}
		})
	}
}

func TestNewLoggerProvider(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		cfg  *LoggerProviderConfig
		// emit sends a record before shutdown; only set it when an exporter
		// can reach the test server.
		emit      bool
		wantPaths []string
		// grpc points the exporter at the gRPC server instead of HTTP.
		grpc    bool
		wantErr bool
	}{
		{
			name: "nil config exports nothing",
			cfg:  nil,
			emit: true,
		},
		{
			name: "none exports nothing",
			cfg:  &LoggerProviderConfig{Exporter: ExporterNone},
			emit: true,
		},
		{
			name:      "otlp over http exports",
			cfg:       &LoggerProviderConfig{Exporter: ExporterOTLP, Protocol: ExporterProtocolHTTP},
			emit:      true,
			wantPaths: []string{"/v1/logs"},
		},
		{
			name:      "otlp over grpc exports",
			grpc:      true,
			emit:      true,
			wantPaths: []string{grpcLogsPath},
			cfg:       &LoggerProviderConfig{Exporter: ExporterOTLP, Protocol: ExporterProtocolGRPC},
		},
		{
			name:    "invalid resource attributes",
			env:     map[string]string{"OTEL_RESOURCE_ATTRIBUTES": "invalid"},
			cfg:     &LoggerProviderConfig{Exporter: ExporterOTLP},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			srv := newOTLPServer(t)
			env := map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": srv.URL}
			if tt.grpc {
				env["OTEL_EXPORTER_OTLP_ENDPOINT"] = srv.GRPCURL
				env["OTEL_EXPORTER_OTLP_INSECURE"] = "true"
			}
			for k, v := range tt.env {
				env[k] = v
			}
			setEnv(t, env)
			ctx := context.Background()

			// act
			lp, err := NewLoggerProvider(ctx, tt.cfg)

			// assert
			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, lp)
				return
			}
			require.NoError(t, err)
			if tt.emit {
				var r otellog.Record
				r.SetBody(attribute.StringValue("test-log"))
				lp.Logger("test").Emit(ctx, r)
			}
			require.NoError(t, lp.Shutdown(ctx))
			assert.ElementsMatch(t, tt.wantPaths, srv.paths())
			for _, p := range tt.wantPaths {
				body := string(srv.body(p))
				assert.True(t, strings.Contains(body, "test-log"), "body should contain the log")
				assert.True(t, strings.Contains(body, "unknown_service:"), "body should contain the service name")
			}
		})
	}
}
