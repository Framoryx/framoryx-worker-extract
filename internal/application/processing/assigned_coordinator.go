package processing

import (
	"context"

	"github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

// Acquire returns only the previously authorized assignment.
func (c *assignedCoordinator) Acquire(ctx context.Context, request extraction.ExecutionRequest) (extraction.Assignment, error) {
	if err := ctx.Err(); err != nil {
		return extraction.Assignment{}, err
	}
	if request != c.request {
		return extraction.Assignment{}, ErrInvalidReservation
	}
	return c.assignment, nil
}

// Complete delegates confirmation without acquiring another attempt.
func (c *assignedCoordinator) Complete(ctx context.Context, result domain.ExtractionResult) error {
	return c.delegate.Complete(ctx, result)
}
