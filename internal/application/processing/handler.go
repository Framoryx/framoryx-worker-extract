package processing

import (
	"context"
	"errors"
	"strings"

	"github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
)

// New requires explicit budgets and all processing dependencies.
func New(config Config, coordinator Coordinator, sources extraction.SourceStorage, processor extraction.ArchiveProcessor, archives extraction.ArchiveStorage) (*Handler, error) {
	if coordinator == nil || sources == nil || processor == nil || archives == nil ||
		config.ProcessingTimeout <= 0 || config.RenewInterval <= 0 || config.LeaseSafetyMargin <= 0 ||
		config.ReconciliationTimeout <= 0 || config.RetryInterval <= 0 {
		return nil, ErrInvalidConfig
	}
	return &Handler{config: config, coordinator: coordinator, sources: sources, processor: processor, archives: archives}, nil
}

// Handle supervises one acquisition without repeating processing or archive writes.
func (h *Handler) Handle(ctx context.Context, request extraction.ExecutionRequest) (Outcome, error) {
	if ctx == nil || strings.TrimSpace(request.JobID) == "" || strings.TrimSpace(request.AcquisitionKey) == "" {
		return Outcome{}, extraction.ErrInvalidRequest
	}
	if err := ctx.Err(); err != nil {
		return Outcome{}, err
	}
	reservation, err := h.coordinator.Reserve(ctx, request)
	if err != nil {
		return Outcome{}, err
	}
	terminal, err := validateReservation(reservation, request.JobID, h.config.LeaseSafetyMargin)
	if err != nil || terminal.Accepted {
		return terminal, err
	}
	return h.execute(ctx, request, reservation)
}

func (h *Handler) execute(ctx context.Context, request extraction.ExecutionRequest, reservation Reservation) (Outcome, error) {
	workCtx, cancel := context.WithTimeout(ctx, h.config.ProcessingTimeout)
	defer cancel()
	guard := h.supervise(ctx, cancel, reservation)
	defer guard.close()
	coordinator := &assignedCoordinator{assignment: reservation.Assignment, request: request, delegate: h.coordinator}
	executor, err := extraction.NewExecutor(coordinator, h.sources, h.processor, h.archives)
	if err != nil {
		return Outcome{}, err
	}
	result, executionErr := executor.Execute(workCtx, request)
	if ctx.Err() != nil {
		return Outcome{}, ctx.Err()
	}
	if result.Confirmed {
		return Outcome{Accepted: true, Produced: true, Result: result.Result}, executionErr
	}
	if result.Result != nil {
		return h.reconcileCompletion(ctx, *result.Result)
	}
	if guard.lost.Load() {
		outcome, err := h.lookup(ctx, request.JobID)
		return outcome, errors.Join(ErrLeaseLost, executionErr, err)
	}
	job := reservation.Assignment.Job
	report := Failure{JobID: job.ID, AttemptID: job.AttemptID, Code: "execution_failed", Message: "Falha ao executar a extração."}
	outcome, err := h.reconcileFailure(ctx, report)
	return outcome, errors.Join(executionErr, err)
}
