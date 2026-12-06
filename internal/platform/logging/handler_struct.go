package logging

import "log/slog"

// Handler writes slog records using the shared Framoryx JSON log schema.
type Handler struct {
	next      slog.Handler
	service   string
	steps     []handlerStep
	replace   func([]string, slog.Attr) slog.Attr
	addSource bool
}
