package rabbitmq_test

import (
	"context"
	"log/slog"
)

type settlementHandler struct {
	events   chan string
	contexts chan context.Context
}

var _ slog.Handler = (*settlementHandler)(nil)
