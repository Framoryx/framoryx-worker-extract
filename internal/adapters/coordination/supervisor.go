package coordination

import (
	"context"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

var _ processing.Coordinator = (*Supervisor)(nil)

// NewSupervisor requires an initialized coordination client.
func NewSupervisor(client *Client) (*Supervisor, error) {
	if client == nil {
		return nil, ErrInvalidConfig
	}
	return &Supervisor{client: client}, nil
}

// Reserve preserves the lease and recognizes recorded failures.
func (s *Supervisor) Reserve(ctx context.Context, request extraction.ExecutionRequest) (processing.Reservation, error) {
	return s.client.reserve(ctx, request)
}

// Renew returns the service-assigned expiration for the same attempt.
func (s *Supervisor) Renew(ctx context.Context, jobID, attemptID string) (time.Time, error) {
	lease, err := s.client.Renew(ctx, AttemptIdentity{JobID: jobID, AttemptID: attemptID})
	return lease.ExpiresAt, err
}

// Complete confirms exactly the submitted result.
func (s *Supervisor) Complete(ctx context.Context, result domain.ExtractionResult) error {
	return s.client.Complete(ctx, result)
}

// Fail confirms exactly the submitted technical failure.
func (s *Supervisor) Fail(ctx context.Context, failure processing.Failure) (processing.Failure, error) {
	recorded, err := s.client.Fail(ctx, FailureReport{JobID: failure.JobID, AttemptID: failure.AttemptID, Code: failure.Code, Message: failure.Message})
	if err != nil {
		return processing.Failure{}, err
	}
	return processingFailure(recorded), nil
}

// Lookup recognizes terminal evidence without authorizing processing.
func (s *Supervisor) Lookup(ctx context.Context, jobID string) (processing.Outcome, error) {
	state, err := s.client.Lookup(ctx, jobID)
	if err != nil {
		return processing.Outcome{}, err
	}
	if state.Completion != nil {
		return processing.Outcome{Accepted: true, Result: &state.Completion.Result}, nil
	}
	if state.Failure != nil {
		failure := processingFailure(*state.Failure)
		return processing.Outcome{Accepted: true, Failure: &failure}, nil
	}
	return processing.Outcome{}, nil
}

func processingFailure(recorded RecordedFailure) processing.Failure {
	report := recorded.Report
	return processing.Failure{JobID: report.JobID, AttemptID: report.AttemptID, Code: report.Code, Message: report.Message, RecordedAt: recorded.RecordedAt}
}
