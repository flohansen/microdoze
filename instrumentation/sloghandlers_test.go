package instrumentation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"
)

const (
	testTraceID = "0102030405060708090a0b0c0d0e0f10"
	testSpanID  = "0102030405060708"
)

func spanContext(t *testing.T) context.Context {
	t.Helper()
	traceID, err := trace.TraceIDFromHex(testTraceID)
	require.NoError(t, err)
	spanID, err := trace.SpanIDFromHex(testSpanID)
	require.NoError(t, err)
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	})
	return trace.ContextWithSpanContext(context.Background(), sc)
}

// decodeLines decodes every JSON line in buf, dropping the time attribute.
func decodeLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	dec := json.NewDecoder(buf)
	for dec.More() {
		var m map[string]any
		require.NoError(t, dec.Decode(&m))
		delete(m, slog.TimeKey)
		out = append(out, m)
	}
	return out
}

type errHandler struct {
	slog.Handler
	err error
}

func (h *errHandler) Handle(context.Context, slog.Record) error { return h.err }
func (h *errHandler) WithAttrs([]slog.Attr) slog.Handler        { return h }
func (h *errHandler) WithGroup(string) slog.Handler             { return h }

func TestTraceHandler_Handle(t *testing.T) {
	tests := []struct {
		name   string
		noSpan bool
		build  func(l *slog.Logger) *slog.Logger
		want   map[string]any
	}{
		{
			name:   "without span adds nothing",
			noSpan: true,
			build:  func(l *slog.Logger) *slog.Logger { return l },
			want:   map[string]any{"level": "INFO", "msg": "m", "c": float64(3)},
		},
		{
			name:  "with span adds ids",
			build: func(l *slog.Logger) *slog.Logger { return l },
			want: map[string]any{
				"level": "INFO", "msg": "m", "c": float64(3),
				"trace_id": testTraceID, "span_id": testSpanID,
			},
		},
		{
			name:  "attrs before groups stay top-level",
			build: func(l *slog.Logger) *slog.Logger { return l.With("a", 1).With("b", 2) },
			want: map[string]any{
				"level": "INFO", "msg": "m", "a": float64(1), "b": float64(2), "c": float64(3),
				"trace_id": testTraceID, "span_id": testSpanID,
			},
		},
		{
			name:  "ids are not grouped",
			build: func(l *slog.Logger) *slog.Logger { return l.WithGroup("g") },
			want: map[string]any{
				"level": "INFO", "msg": "m",
				"trace_id": testTraceID, "span_id": testSpanID,
				"g": map[string]any{"c": float64(3)},
			},
		},
		{
			name: "ids are not grouped with nested groups and attrs",
			build: func(l *slog.Logger) *slog.Logger {
				return l.With("a", 1).WithGroup("g").With("b", 2).WithGroup("h")
			},
			want: map[string]any{
				"level": "INFO", "msg": "m", "a": float64(1),
				"trace_id": testTraceID, "span_id": testSpanID,
				"g": map[string]any{"b": float64(2), "h": map[string]any{"c": float64(3)}},
			},
		},
		{
			name:   "groups without span",
			noSpan: true,
			build: func(l *slog.Logger) *slog.Logger {
				return l.With("a", 1).WithGroup("g").With("b", 2)
			},
			want: map[string]any{
				"level": "INFO", "msg": "m", "a": float64(1),
				"g": map[string]any{"b": float64(2), "c": float64(3)},
			},
		},
		{
			name:  "empty group is ignored",
			build: func(l *slog.Logger) *slog.Logger { return l.WithGroup("") },
			want: map[string]any{
				"level": "INFO", "msg": "m", "c": float64(3),
				"trace_id": testTraceID, "span_id": testSpanID,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			var buf bytes.Buffer
			logger := tt.build(slog.New(newTraceHandler(slog.NewJSONHandler(&buf, nil))))
			ctx := context.Background()
			if !tt.noSpan {
				ctx = spanContext(t)
			}

			// act
			logger.InfoContext(ctx, "m", "c", 3)

			// assert
			lines := decodeLines(t, &buf)
			require.Len(t, lines, 1)
			assert.Equal(t, tt.want, lines[0])
		})
	}
}

func TestTraceHandler_SiblingsDoNotShareGroups(t *testing.T) {
	// arrange
	var buf bytes.Buffer
	parent := slog.New(newTraceHandler(slog.NewJSONHandler(&buf, nil))).WithGroup("g")
	a := parent.WithGroup("a")
	b := parent.WithGroup("b")
	ctx := spanContext(t)

	// act
	a.InfoContext(ctx, "m", "x", 1)
	b.InfoContext(ctx, "m", "x", 2)
	parent.InfoContext(ctx, "m", "x", 3)

	// assert
	lines := decodeLines(t, &buf)
	require.Len(t, lines, 3)
	assert.Equal(t, map[string]any{"a": map[string]any{"x": float64(1)}}, lines[0]["g"])
	assert.Equal(t, map[string]any{"b": map[string]any{"x": float64(2)}}, lines[1]["g"])
	assert.Equal(t, map[string]any{"x": float64(3)}, lines[2]["g"])
}

func TestTraceHandler_WithAttrsEmptyReturnsSameHandler(t *testing.T) {
	// arrange
	h := newTraceHandler(slog.NewJSONHandler(&bytes.Buffer{}, nil))

	// act / assert
	assert.Same(t, h, h.WithAttrs(nil))
	assert.Same(t, h, h.WithGroup(""))
}

func TestTraceHandler_Enabled(t *testing.T) {
	// arrange
	h := newTraceHandler(slog.NewJSONHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: slog.LevelWarn}))

	// act / assert
	assert.False(t, h.Enabled(context.Background(), slog.LevelInfo))
	assert.True(t, h.Enabled(context.Background(), slog.LevelWarn))
	assert.False(t, h.WithGroup("g").Enabled(context.Background(), slog.LevelInfo))
}

func TestTraceHandler_ReturnsBaseHandlerError(t *testing.T) {
	wantErr := errors.New("handle failed")

	tests := []struct {
		name  string
		ctx   func(t *testing.T) context.Context
		build func(h slog.Handler) slog.Handler
	}{
		{
			name:  "without span",
			ctx:   func(*testing.T) context.Context { return context.Background() },
			build: func(h slog.Handler) slog.Handler { return h },
		},
		{
			name:  "with span",
			ctx:   spanContext,
			build: func(h slog.Handler) slog.Handler { return h },
		},
		{
			name:  "with span and group",
			ctx:   spanContext,
			build: func(h slog.Handler) slog.Handler { return h.WithGroup("g") },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			base := &errHandler{Handler: slog.NewJSONHandler(&bytes.Buffer{}, nil), err: wantErr}
			h := tt.build(newTraceHandler(base))

			// act
			err := h.Handle(tt.ctx(t), slog.Record{})

			// assert
			assert.ErrorIs(t, err, wantErr)
		})
	}
}

func TestLevelHandler(t *testing.T) {
	tests := []struct {
		name       string
		level      slog.Level
		innerLevel slog.Level
		build      func(l *slog.Logger) *slog.Logger
		wantMsgs   []string
	}{
		{
			name:       "filters below level",
			level:      slog.LevelInfo,
			innerLevel: slog.LevelDebug,
			build:      func(l *slog.Logger) *slog.Logger { return l },
			wantMsgs:   []string{"info", "warn"},
		},
		{
			name:       "inner handler level still applies",
			level:      slog.LevelDebug,
			innerLevel: slog.LevelWarn,
			build:      func(l *slog.Logger) *slog.Logger { return l },
			wantMsgs:   []string{"warn"},
		},
		{
			name:       "level is kept after WithAttrs",
			level:      slog.LevelInfo,
			innerLevel: slog.LevelDebug,
			build:      func(l *slog.Logger) *slog.Logger { return l.With("k", "v") },
			wantMsgs:   []string{"info", "warn"},
		},
		{
			name:       "level is kept after WithGroup",
			level:      slog.LevelWarn,
			innerLevel: slog.LevelDebug,
			build:      func(l *slog.Logger) *slog.Logger { return l.WithGroup("g") },
			wantMsgs:   []string{"warn"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			var buf bytes.Buffer
			inner := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: tt.innerLevel})
			logger := tt.build(slog.New(&levelHandler{Handler: inner, level: tt.level}))

			// act
			logger.Debug("debug")
			logger.Info("info")
			logger.Warn("warn")

			// assert
			var msgs []string
			for _, line := range decodeLines(t, &buf) {
				msgs = append(msgs, line["msg"].(string))
			}
			assert.Equal(t, tt.wantMsgs, msgs)
		})
	}
}

func TestLevelHandler_KeepsAttrsAndGroups(t *testing.T) {
	// arrange
	var buf bytes.Buffer
	inner := slog.NewJSONHandler(&buf, nil)
	logger := slog.New(&levelHandler{Handler: inner, level: slog.LevelInfo}).
		With("a", 1).WithGroup("g")

	// act
	logger.Info("m", "b", 2)

	// assert
	lines := decodeLines(t, &buf)
	require.Len(t, lines, 1)
	assert.Equal(t, float64(1), lines[0]["a"])
	assert.Equal(t, map[string]any{"b": float64(2)}, lines[0]["g"])
}

func TestContextWithAttrs(t *testing.T) {
	// arrange
	base := context.Background()

	// act
	same := ContextWithAttrs(base)
	first := ContextWithAttrs(base, slog.String("a", "1"))
	second := ContextWithAttrs(first, slog.String("b", "2"))
	sibling := ContextWithAttrs(first, slog.String("c", "3"))

	// assert
	assert.Equal(t, base, same, "no attrs returns ctx unchanged")
	assert.Empty(t, attrsFromContext(base))
	assert.Equal(t, []slog.Attr{slog.String("a", "1")}, attrsFromContext(first))
	assert.Equal(t, []slog.Attr{slog.String("a", "1"), slog.String("b", "2")}, attrsFromContext(second))
	assert.Equal(t, []slog.Attr{slog.String("a", "1"), slog.String("c", "3")}, attrsFromContext(sibling))
}

func TestContextHandler_Handle(t *testing.T) {
	tests := []struct {
		name  string
		ctx   func() context.Context
		build func(l *slog.Logger) *slog.Logger
		want  map[string]any
	}{
		{
			name:  "without attrs adds nothing",
			ctx:   context.Background,
			build: func(l *slog.Logger) *slog.Logger { return l },
			want:  map[string]any{"level": "INFO", "msg": "m", "c": float64(3)},
		},
		{
			name: "adds attrs",
			ctx: func() context.Context {
				return ContextWithAttrs(context.Background(), slog.String("k", "v"), slog.Int("n", 1))
			},
			build: func(l *slog.Logger) *slog.Logger { return l.With("a", 1) },
			want: map[string]any{
				"level": "INFO", "msg": "m", "a": float64(1), "c": float64(3),
				"k": "v", "n": float64(1),
			},
		},
		{
			name: "attrs are not grouped",
			ctx: func() context.Context {
				return ContextWithAttrs(context.Background(), slog.String("k", "v"))
			},
			build: func(l *slog.Logger) *slog.Logger {
				return l.With("a", 1).WithGroup("g").With("b", 2).WithGroup("h")
			},
			want: map[string]any{
				"level": "INFO", "msg": "m", "a": float64(1), "k": "v",
				"g": map[string]any{"b": float64(2), "h": map[string]any{"c": float64(3)}},
			},
		},
		{
			name: "group attrs stay grouped",
			ctx: func() context.Context {
				return ContextWithAttrs(context.Background(), slog.Group("req", slog.String("id", "42")))
			},
			build: func(l *slog.Logger) *slog.Logger { return l.WithGroup("g") },
			want: map[string]any{
				"level": "INFO", "msg": "m",
				"req": map[string]any{"id": "42"},
				"g":   map[string]any{"c": float64(3)},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			var buf bytes.Buffer
			logger := tt.build(slog.New(newContextHandler(slog.NewJSONHandler(&buf, nil))))

			// act
			logger.InfoContext(tt.ctx(), "m", "c", 3)

			// assert
			lines := decodeLines(t, &buf)
			require.Len(t, lines, 1)
			assert.Equal(t, tt.want, lines[0])
		})
	}
}

func TestContextHandler_WithAttrsAndGroupEmptyReturnSameHandler(t *testing.T) {
	// arrange
	h := newContextHandler(slog.NewJSONHandler(&bytes.Buffer{}, nil))

	// act / assert
	assert.Same(t, h, h.WithAttrs(nil))
	assert.Same(t, h, h.WithGroup(""))
}

func TestContextHandler_Enabled(t *testing.T) {
	// arrange
	h := newContextHandler(slog.NewJSONHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: slog.LevelWarn}))

	// act / assert
	assert.False(t, h.Enabled(context.Background(), slog.LevelInfo))
	assert.True(t, h.Enabled(context.Background(), slog.LevelWarn))
	assert.False(t, h.WithGroup("g").Enabled(context.Background(), slog.LevelInfo))
}

func TestContextHandler_ReturnsBaseHandlerError(t *testing.T) {
	// arrange
	wantErr := errors.New("handle failed")
	base := &errHandler{Handler: slog.NewJSONHandler(&bytes.Buffer{}, nil), err: wantErr}
	h := newContextHandler(base).WithGroup("g")
	ctx := ContextWithAttrs(context.Background(), slog.String("k", "v"))

	// act
	err := h.Handle(ctx, slog.Record{})

	// assert
	assert.ErrorIs(t, err, wantErr)
}

// Stacked as in NewLoggerHandler, both handlers keep their attributes at the
// top level, and handlers derived from the same parent do not share groups.
func TestContextHandler_StackedOnTraceHandler(t *testing.T) {
	// arrange
	var buf bytes.Buffer
	parent := slog.New(newContextHandler(newTraceHandler(slog.NewJSONHandler(&buf, nil)))).
		With("a", 1).WithGroup("g")
	ctx := ContextWithAttrs(spanContext(t), slog.String("k", "v"))

	// act
	parent.WithGroup("x").InfoContext(ctx, "m", "c", 1)
	parent.WithGroup("y").InfoContext(ctx, "m", "c", 2)

	// assert
	lines := decodeLines(t, &buf)
	require.Len(t, lines, 2)
	for i, group := range []string{"x", "y"} {
		assert.Equal(t, map[string]any{
			"level": "INFO", "msg": "m", "a": float64(1), "k": "v",
			"trace_id": testTraceID, "span_id": testSpanID,
			"g": map[string]any{group: map[string]any{"c": float64(i + 1)}},
		}, lines[i])
	}
}
