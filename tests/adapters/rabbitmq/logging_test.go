package rabbitmq_test

import (
	"context"
	"log/slog"
	"strings"
)

func (h *settlementHandler) Enabled(context.Context, slog.Level) bool { return true }

type loggingKey uint8

func (h *settlementHandler) Handle(ctx context.Context, record slog.Record) error {
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "event" {
			if strings.HasPrefix(attr.Value.String(), "worker.delivery.") && h.contexts != nil {
				h.contexts <- ctx
			}
			select {
			case h.events <- attr.Value.String():
			default:
			}
		}
		return true
	})
	return nil
}
func (h *settlementHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *settlementHandler) WithGroup(string) slog.Handler      { return h }
