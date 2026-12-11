package instrumentation

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// topLevel is the part shared by handlers that add attributes from the
// context to every record. It keeps those attributes at the top level, even
// when the logger has groups: attributes added to a record land in the
// innermost open group, so once a group is open, they are added to root
// instead and the groups are replayed on top.
type topLevel struct {
	// handler is the fully derived handler, with all attributes and groups
	// applied.
	handler slog.Handler
	// root is the handler before the first group was opened. Attributes added
	// to it are top-level.
	root slog.Handler
	// ops are the [slog.Handler.WithGroup] and [slog.Handler.WithAttrs] calls
	// made since the first group was opened. They are replayed on root after
	// adding the attributes from the context.
	ops []func(slog.Handler) slog.Handler
}

// newTopLevel returns a [topLevel] that writes records to h.
func newTopLevel(h slog.Handler) topLevel {
	return topLevel{handler: h, root: h}
}

// handle writes r with attrs added at the top level.
func (t topLevel) handle(ctx context.Context, r slog.Record, attrs []slog.Attr) error {
	if len(attrs) == 0 {
		return t.handler.Handle(ctx, r)
	}
	if len(t.ops) == 0 {
		// No group is open, so record attributes are top-level already.
		r.AddAttrs(attrs...)
		return t.handler.Handle(ctx, r)
	}

	h := t.root.WithAttrs(attrs)
	for _, op := range t.ops {
		h = op(h)
	}
	return h.Handle(ctx, r)
}

// withAttrs returns t with attrs applied. attrs must not be empty.
func (t topLevel) withAttrs(attrs []slog.Attr) topLevel {
	if len(t.ops) == 0 {
		return newTopLevel(t.handler.WithAttrs(attrs))
	}
	return t.with(t.handler.WithAttrs(attrs), func(h slog.Handler) slog.Handler {
		return h.WithAttrs(attrs)
	})
}

// withGroup returns t with the group name opened. name must not be empty.
func (t topLevel) withGroup(name string) topLevel {
	return t.with(t.handler.WithGroup(name), func(h slog.Handler) slog.Handler {
		return h.WithGroup(name)
	})
}

// with returns a [topLevel] deriving from t, with h as the derived handler and
// op recorded for replay. It copies ops, so handlers derived from the same
// parent do not share them.
func (t topLevel) with(h slog.Handler, op func(slog.Handler) slog.Handler) topLevel {
	ops := make([]func(slog.Handler) slog.Handler, len(t.ops), len(t.ops)+1)
	copy(ops, t.ops)
	return topLevel{handler: h, root: t.root, ops: append(ops, op)}
}

var _ slog.Handler = &traceHandler{}

// traceHandler is a [slog.Handler] that adds the trace_id and span_id of the
// span in the context (see [trace.SpanContextFromContext]) to every record.
// The ids are always top-level attributes, even inside groups.
type traceHandler struct {
	topLevel
}

// newTraceHandler returns a [traceHandler] that writes records to h.
func newTraceHandler(h slog.Handler) *traceHandler {
	return &traceHandler{topLevel: newTopLevel(h)}
}

// Enabled implements [slog.Handler].
func (t *traceHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	return t.handler.Enabled(ctx, lvl)
}

// Handle implements [slog.Handler].
func (t *traceHandler) Handle(ctx context.Context, r slog.Record) error {
	return t.handle(ctx, r, traceAttrs(ctx))
}

// WithAttrs implements [slog.Handler].
func (t *traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return t
	}
	return &traceHandler{topLevel: t.withAttrs(attrs)}
}

// WithGroup implements [slog.Handler].
func (t *traceHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return t
	}
	return &traceHandler{topLevel: t.withGroup(name)}
}

// traceAttrs returns trace_id and span_id of the span in ctx, or nil if ctx
// has no valid span.
func traceAttrs(ctx context.Context) []slog.Attr {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return nil
	}
	return []slog.Attr{
		slog.String("trace_id", sc.TraceID().String()),
		slog.String("span_id", sc.SpanID().String()),
	}
}

// ctxAttrsKey is the context key of the attributes from [ContextWithAttrs].
type ctxAttrsKey struct{}

// ContextWithAttrs returns a copy of ctx that carries attrs in addition to
// any attributes ctx already carries. The handlers from [NewLoggerHandler]
// and [New] add them to every record logged with the returned context, as
// top-level attributes even inside groups.
//
// Use it to attach what is known about a unit of work to all of its logs,
// such as the RPC method of a call or the topic of a consumed message, without
// passing a logger around:
//
//	ctx = instrumentation.ContextWithAttrs(ctx, slog.String("messaging.system", "kafka"))
//	slog.InfoContext(ctx, "message processed") // carries messaging.system
func ContextWithAttrs(ctx context.Context, attrs ...slog.Attr) context.Context {
	if len(attrs) == 0 {
		return ctx
	}
	prev := attrsFromContext(ctx)
	all := make([]slog.Attr, 0, len(prev)+len(attrs))
	all = append(all, prev...)
	all = append(all, attrs...)
	return context.WithValue(ctx, ctxAttrsKey{}, all)
}

// attrsFromContext returns the attributes added to ctx with
// [ContextWithAttrs]. The caller must not modify them.
func attrsFromContext(ctx context.Context) []slog.Attr {
	attrs, _ := ctx.Value(ctxAttrsKey{}).([]slog.Attr)
	return attrs
}

var _ slog.Handler = &contextHandler{}

// contextHandler is a [slog.Handler] that adds the attributes from
// [ContextWithAttrs] to every record. The attributes are always top-level,
// even inside groups. It knows nothing about where they come from.
type contextHandler struct {
	topLevel
}

// newContextHandler returns a [contextHandler] that writes records to h.
func newContextHandler(h slog.Handler) *contextHandler {
	return &contextHandler{topLevel: newTopLevel(h)}
}

// Enabled implements [slog.Handler].
func (c *contextHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	return c.handler.Enabled(ctx, lvl)
}

// Handle implements [slog.Handler].
func (c *contextHandler) Handle(ctx context.Context, r slog.Record) error {
	return c.handle(ctx, r, attrsFromContext(ctx))
}

// WithAttrs implements [slog.Handler].
func (c *contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return c
	}
	return &contextHandler{topLevel: c.withAttrs(attrs)}
}

// WithGroup implements [slog.Handler].
func (c *contextHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return c
	}
	return &contextHandler{topLevel: c.withGroup(name)}
}

var _ slog.Handler = &levelHandler{}

// levelHandler is a [slog.Handler] that drops records below level before they
// reach the wrapped handler. Use it for handlers that have no level option of
// their own, such as the one from
// [go.opentelemetry.io/contrib/bridges/otelslog.NewHandler].
type levelHandler struct {
	// Handler receives the records at or above level.
	slog.Handler
	// level is the minimum level of records passed to Handler.
	level slog.Leveler
}

// Enabled implements [slog.Handler].
func (l *levelHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	return lvl >= l.level.Level() && l.Handler.Enabled(ctx, lvl)
}

// WithAttrs implements [slog.Handler].
func (l *levelHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &levelHandler{Handler: l.Handler.WithAttrs(attrs), level: l.level}
}

// WithGroup implements [slog.Handler].
func (l *levelHandler) WithGroup(name string) slog.Handler {
	return &levelHandler{Handler: l.Handler.WithGroup(name), level: l.level}
}
