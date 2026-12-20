package rabbitmq

import (
	"context"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/dispatch"
)

// Disposition selects how a delivery is settled.
type Disposition uint8

// Accepted acknowledges a durably recorded outcome.
const Accepted Disposition = 1

// Retry leaves the delivery unacknowledged and ends the session after a delay.
const Retry Disposition = 2

// Quarantine parks the delivery durably before acknowledging its original.
const Quarantine Disposition = 3

// Handler honors cancellation and returns its logging context with a durable disposition.
type Handler func(context.Context, dispatch.Delivery, map[string]any) (context.Context, Disposition, error)
