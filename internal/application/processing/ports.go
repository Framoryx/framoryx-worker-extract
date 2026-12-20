package processing

import (
	"context"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

// Coordinator supervises authorization and recognizes durable outcomes.
type Coordinator interface {
	Reserve(context.Context, extraction.ExecutionRequest) (Reservation, error)
	Renew(context.Context, string, string) (time.Time, error)
	Complete(context.Context, domain.ExtractionResult) error
	Fail(context.Context, Failure) (Failure, error)
	Lookup(context.Context, string) (Outcome, error)
}
