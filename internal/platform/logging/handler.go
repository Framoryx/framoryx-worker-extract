package logging

import (
	"context"
	"io"
	"log/slog"
	"slices"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/trace"
)

// NewJSON returns a logger that writes one JSON object per line using the shared Framoryx log schema.
func NewJSON(writer io.Writer, service string, options *slog.HandlerOptions) *slog.Logger {
	var configured slog.HandlerOptions
	if options != nil {
		configured = *options
	}
	next := slog.NewJSONHandler(writer, &slog.HandlerOptions{
		AddSource:   configured.AddSource,
		Level:       configured.Level,
		ReplaceAttr: renameBuiltinAttr,
	})
	return slog.New(&Handler{
		next:      next,
		service:   service,
		replace:   configured.ReplaceAttr,
		addSource: configured.AddSource,
	})
}

// Enabled reports whether the configured level accepts records at level.
func (h *Handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

// Handle writes record with canonical fields taken from the record, the configured service and ctx.
func (h *Handler) Handle(ctx context.Context, record slog.Record) error {
	levels := h.collectLevels(record)
	top := levels[0]
	next := h.next.WithAttrs(append(h.canonicalAttrs(ctx, top), top.attrs...))
	for _, level := range levels[1 : lastPopulated(levels)+1] {
		next = next.WithGroup(level.group).WithAttrs(level.attrs)
	}
	return next.Handle(ctx, slog.NewRecord(record.Time, record.Level, record.Message, record.PC))
}

// WithAttrs returns a handler that adds attrs to every record, subject to the reserved field rules.
func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	clone := *h
	clone.steps = append(slices.Clone(h.steps), handlerStep{attrs: slices.Clone(attrs)})
	return &clone
}

// WithGroup returns a handler that nests later attributes under name, unless name is reserved at that level.
func (h *Handler) WithGroup(name string) slog.Handler {
	top := !slices.ContainsFunc(h.steps, isGroupStep)
	if name == "" || h.reserved(&attrLevel{top: top}, name) {
		return h
	}
	clone := *h
	clone.steps = append(slices.Clone(h.steps), handlerStep{group: name})
	return &clone
}

func (h *Handler) collectLevels(record slog.Record) []*attrLevel {
	current := &attrLevel{top: true}
	levels := []*attrLevel{current}
	for _, step := range h.steps {
		if isGroupStep(step) {
			current = &attrLevel{group: step.group, groups: append(slices.Clone(current.groups), step.group)}
			levels = append(levels, current)
			continue
		}
		current.attrs = append(current.attrs, h.sanitize(current, step.attrs)...)
	}
	recordAttrs := make([]slog.Attr, 0, record.NumAttrs())
	record.Attrs(func(attr slog.Attr) bool {
		recordAttrs = append(recordAttrs, attr)
		return true
	})
	current.attrs = append(current.attrs, h.sanitize(current, recordAttrs)...)
	return levels
}

func (h *Handler) canonicalAttrs(ctx context.Context, top *attrLevel) []slog.Attr {
	event := top.event
	if event == "" {
		event = DefaultEvent
	}
	fields := []slog.Attr{
		slog.String(serviceNameKey, h.service),
		slog.Int(schemaVersionKey, SchemaVersion),
		slog.String(eventKey, event),
	}
	if span := trace.SpanContextFromContext(ctx); span.IsValid() {
		fields = append(fields, slog.String(traceIDKey, span.TraceID().String()), slog.String(spanIDKey, span.SpanID().String()))
	}
	ids := tracecontext.FromContext(ctx)
	if ids.CorrelationID != "" {
		fields = append(fields, slog.String(correlationIDKey, ids.CorrelationID))
	}
	if ids.RequestID != "" {
		fields = append(fields, slog.String(requestIDKey, ids.RequestID))
	}
	return fields
}

func renameBuiltinAttr(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) > 0 {
		return attr
	}
	switch attr.Key {
	case slog.TimeKey:
		if attr.Value.Kind() == slog.KindTime {
			return slog.String(timestampKey, attr.Value.Time().UTC().Format(timestampLayout))
		}
	case slog.LevelKey:
		if level, ok := attr.Value.Any().(slog.Level); ok {
			return slog.String(levelKey, level.String())
		}
	case slog.MessageKey:
		return slog.String(messageKey, attr.Value.String())
	}
	return attr
}

func lastPopulated(levels []*attrLevel) int {
	last := len(levels) - 1
	for last > 0 && len(levels[last].attrs) == 0 {
		last--
	}
	return last
}

func isGroupStep(step handlerStep) bool {
	return step.group != ""
}
