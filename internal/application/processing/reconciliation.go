package processing

import (
	"context"
	"errors"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func (h *Handler) reconcileCompletion(ctx context.Context, result domain.ExtractionResult) (Outcome, error) {
	outcome, err := h.reconcile(ctx, result.JobID, func(ctx context.Context) (Outcome, error) {
		if err := h.coordinator.Complete(ctx, result); err != nil {
			return Outcome{}, err
		}
		return Outcome{Accepted: true, Result: &result}, nil
	})
	outcome.Produced = outcome.Result != nil && *outcome.Result == result
	return outcome, err
}

func (h *Handler) reconcileFailure(ctx context.Context, report Failure) (Outcome, error) {
	return h.reconcile(ctx, report.JobID, func(ctx context.Context) (Outcome, error) {
		recorded, err := h.coordinator.Fail(ctx, report)
		if err != nil {
			return Outcome{}, err
		}
		if recorded.JobID != report.JobID || recorded.AttemptID != report.AttemptID || recorded.Code != report.Code || recorded.Message != report.Message {
			return Outcome{}, ErrInvalidReservation
		}
		return Outcome{Accepted: true, Failure: &recorded}, nil
	})
}

func (h *Handler) reconcile(ctx context.Context, jobID string, submit func(context.Context) (Outcome, error)) (Outcome, error) {
	ctx, cancel := context.WithTimeout(ctx, h.config.ReconciliationTimeout)
	defer cancel()
	var last error
	for ctx.Err() == nil {
		outcome, err := submit(ctx)
		if err == nil {
			return validateOutcome(outcome, jobID)
		}
		last = err
		outcome, err = h.coordinator.Lookup(ctx, jobID)
		if err == nil {
			validated, validationErr := validateOutcome(outcome, jobID)
			if validationErr != nil || validated.Accepted {
				return validated, validationErr
			}
		}
		if !pause(ctx, h.config.RetryInterval) {
			break
		}
	}
	return Outcome{}, errors.Join(last, ctx.Err())
}

func (h *Handler) lookup(ctx context.Context, jobID string) (Outcome, error) {
	ctx, cancel := context.WithTimeout(ctx, h.config.ReconciliationTimeout)
	defer cancel()
	outcome, err := h.coordinator.Lookup(ctx, jobID)
	if err != nil {
		return Outcome{}, err
	}
	return validateOutcome(outcome, jobID)
}
