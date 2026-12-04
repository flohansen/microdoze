package instrumentation

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"
)

func TestNewLogger_ContextAttrs(t *testing.T) {
	traceID := trace.TraceID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	spanID := trace.SpanID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}
	spanCtx := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	})

	tests := []struct {
		name       string
		ctx        func(ctx context.Context) context.Context
		log        func(ctx context.Context, logger *slog.Logger)
		wantFields map[string]any
		wantAbsent []string
	}{
		{
			name: "no span and no attrs",
			ctx:  func(ctx context.Context) context.Context { return ctx },
			log: func(ctx context.Context, logger *slog.Logger) {
				logger.InfoContext(ctx, "hello")
			},
			wantAbsent: []string{"trace_id", "span_id"},
		},
		{
			name: "span adds trace and span id",
			ctx: func(ctx context.Context) context.Context {
				return trace.ContextWithSpanContext(ctx, spanCtx)
			},
			log: func(ctx context.Context, logger *slog.Logger) {
				logger.InfoContext(ctx, "hello")
			},
			wantFields: map[string]any{
				"trace_id": traceID.String(),
				"span_id":  spanID.String(),
			},
		},
		{
			name: "attrs from context",
			ctx: func(ctx context.Context) context.Context {
				return ContextWithAttrs(ctx, slog.String("request_id", "abc"), slog.Int("user", 42))
			},
			log: func(ctx context.Context, logger *slog.Logger) {
				logger.InfoContext(ctx, "hello")
			},
			wantFields: map[string]any{
				"request_id": "abc",
				"user":       float64(42),
			},
		},
		{
			name: "nested calls accumulate attrs",
			ctx: func(ctx context.Context) context.Context {
				ctx = ContextWithAttrs(ctx, slog.String("request_id", "abc"))
				return ContextWithAttrs(ctx, slog.String("method", "GET"))
			},
			log: func(ctx context.Context, logger *slog.Logger) {
				logger.InfoContext(ctx, "hello")
			},
			wantFields: map[string]any{
				"request_id": "abc",
				"method":     "GET",
			},
		},
		{
			name: "logger attrs are kept",
			ctx: func(ctx context.Context) context.Context {
				return ContextWithAttrs(ctx, slog.String("request_id", "abc"))
			},
			log: func(ctx context.Context, logger *slog.Logger) {
				logger.With("component", "db").InfoContext(ctx, "hello")
			},
			wantFields: map[string]any{
				"request_id": "abc",
				"component":  "db",
			},
		},
		{
			name: "log call without context ignores context attrs",
			ctx: func(ctx context.Context) context.Context {
				return ContextWithAttrs(trace.ContextWithSpanContext(ctx, spanCtx), slog.String("request_id", "abc"))
			},
			log: func(ctx context.Context, logger *slog.Logger) {
				logger.Info("hello")
			},
			wantAbsent: []string{"trace_id", "span_id", "request_id"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			var buf bytes.Buffer
			logger := NewLogger(&LoggerConfig{Writer: &buf})
			ctx := tt.ctx(t.Context())

			// act
			tt.log(ctx, logger)

			// assert
			var record map[string]any
			require.NoError(t, json.Unmarshal(buf.Bytes(), &record))
			for k, v := range tt.wantFields {
				assert.Equal(t, v, record[k], k)
			}
			for _, k := range tt.wantAbsent {
				assert.NotContains(t, record, k)
			}
		})
	}
}

func TestContextWithAttrs_DoesNotModifyParent(t *testing.T) {
	// arrange
	parent := ContextWithAttrs(t.Context(), slog.String("a", "1"))

	// act
	_ = ContextWithAttrs(parent, slog.String("b", "2"))
	_ = ContextWithAttrs(parent, slog.String("c", "3"))

	// assert
	assert.Equal(t, []slog.Attr{slog.String("a", "1")}, attrsFromContext(parent))
}
