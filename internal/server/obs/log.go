// Package obs is what an operator sees of the server: log lines, trace ids, metrics and health.
package obs

import (
	"context"
	"io"
	"log/slog"
	"slices"

	"go.opentelemetry.io/otel/trace"
)

// allowed are the only fields that reach the log. Anything else is replaced, so that a new log call cannot leak an
// address, a token or the content of a building by accident.
var allowed = []string{
	slog.TimeKey, slog.LevelKey, slog.MessageKey, "trace_id", "route", "method", "status", "duration_ms", "actor_kind",
	"account_id", "building_id", "code", "error", "listen", "ops_listen", "version", "count", "kind", "domain", "attempt",
	"input_hash", "network", "migration", "result", "stack",
}

type traceKey struct{}

// WithTrace puts the trace id of an earlier request into the context, for work that is done because of it.
func WithTrace(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, traceKey{}, id)
}

// Trace returns the trace id of the context: that of its span, or the one of WithTrace, or "".
func Trace(ctx context.Context) string {
	if span := trace.SpanContextFromContext(ctx); span.HasTraceID() {
		return span.TraceID().String()
	}
	id, _ := ctx.Value(traceKey{}).(string)
	return id
}

type handler struct{ slog.Handler }

func (h handler) Handle(ctx context.Context, record slog.Record) error {
	if id := Trace(ctx); id != "" {
		record.AddAttrs(slog.String("trace_id", id))
	}
	return h.Handler.Handle(ctx, record)
}

func (h handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return handler{h.Handler.WithAttrs(attrs)}
}
func (h handler) WithGroup(name string) slog.Handler { return handler{h.Handler.WithGroup(name)} }

// NewLogger writes one JSON object per line.
func NewLogger(w io.Writer) *slog.Logger {
	return slog.New(handler{slog.NewJSONHandler(w, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if !slices.Contains(allowed, a.Key) {
				return slog.String(a.Key, "[not logged]")
			}
			return a
		},
	})})
}
