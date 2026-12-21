package rabbitmq

import "log/slog"

// Consumer processes one delivery at a time with manual settlement.
type Consumer struct {
	config  Config
	handler Handler
	logger  *slog.Logger
}
