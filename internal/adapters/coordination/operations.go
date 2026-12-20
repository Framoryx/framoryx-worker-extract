package coordination

import (
	"context"

	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

// Acquire reserves or recognizes an attempt; an accepted result is returned in Assignment.Completed.
// The validated lease expiration is not part of Assignment and is discarded.
func (c *Client) Acquire(ctx context.Context, request application.ExecutionRequest) (application.Assignment, error) {
	reservation, err := c.reserve(ctx, request)
	if err != nil {
		return application.Assignment{}, err
	}
	if reservation.Failure != nil {
		return application.Assignment{}, application.ErrAttemptUnavailable
	}
	return reservation.Assignment, nil
}

func (c *Client) reserve(ctx context.Context, request application.ExecutionRequest) (processing.Reservation, error) {
	if err := requireIdentifiers(request.JobID, request.AcquisitionKey); err != nil {
		return processing.Reservation{}, err
	}
	payload := acquisitionRequestBody{JobID: request.JobID, AcquisitionKey: request.AcquisitionKey}
	var response acquisitionResponseBody
	var reservation processing.Reservation
	err := c.execute(ctx, operationAcquire, payload, &response, func() (err error) {
		reservation, err = response.reservation(request.JobID)
		return err
	})
	if err != nil {
		return processing.Reservation{}, err
	}
	return reservation, nil
}

// Complete returns nil only after the service confirms exactly the submitted result.
func (c *Client) Complete(ctx context.Context, result domain.ExtractionResult) error {
	if err := validateResult(result); err != nil {
		return err
	}
	var response completedExecutionBody
	return c.execute(ctx, operationComplete, newExtractionResultBody(result), &response, func() error {
		_, err := response.completion(result)
		return err
	})
}

// Lookup reads the current execution state without side effects; it never authorizes processing.
func (c *Client) Lookup(ctx context.Context, jobID string) (ExecutionSnapshot, error) {
	if err := requireIdentifiers(jobID); err != nil {
		return ExecutionSnapshot{}, err
	}
	var response lookupResponseBody
	var snapshot ExecutionSnapshot
	err := c.execute(ctx, operationLookup, lookupRequestBody{JobID: jobID}, &response, func() (err error) {
		snapshot, err = response.snapshot(jobID)
		return err
	})
	if err != nil {
		return ExecutionSnapshot{}, err
	}
	return snapshot, nil
}

// Renew extends the current attempt's lease; an error never proves that an extension did or did not happen.
func (c *Client) Renew(ctx context.Context, attempt AttemptIdentity) (Lease, error) {
	if err := requireIdentifiers(attempt.JobID, attempt.AttemptID); err != nil {
		return Lease{}, err
	}
	payload := attemptIdentityBody{JobID: attempt.JobID, AttemptID: attempt.AttemptID}
	var response activeExecutionBody
	var lease Lease
	err := c.execute(ctx, operationRenew, payload, &response, func() (err error) {
		lease, err = response.lease(attempt)
		return err
	})
	if err != nil {
		return Lease{}, err
	}
	return lease, nil
}

// Fail records a technical failure and returns only after the service echoes exactly the same report.
func (c *Client) Fail(ctx context.Context, report FailureReport) (RecordedFailure, error) {
	if err := validateFailure(report); err != nil {
		return RecordedFailure{}, err
	}
	payload := failureRequestBody{
		JobID:     report.JobID,
		AttemptID: report.AttemptID,
		Failure:   failureReportBody{Code: report.Code, Message: report.Message},
	}
	var response recordedFailureBody
	var recorded RecordedFailure
	err := c.execute(ctx, operationFail, payload, &response, func() (err error) {
		recorded, err = response.recorded(report)
		return err
	})
	if err != nil {
		return RecordedFailure{}, err
	}
	return recorded, nil
}
