package coordination

import "github.com/Framoryx/framoryx-worker-extract/internal/application/processing"

func (b acquisitionResponseBody) reservation(jobID string) (processing.Reservation, error) {
	if ExecutionKind(b.Kind) == ExecutionFailed {
		if b.Job != nil || b.Destination != nil || b.LeaseExpiresAt != nil || b.Result != nil || b.CompletedAt != nil {
			return processing.Reservation{}, errUnexpectedField
		}
		failure, err := terminalFailure(b.JobID, b.AttemptID, b.Failure, b.RecordedAt, jobID)
		if err != nil {
			return processing.Reservation{}, err
		}
		value := processingFailure(failure)
		return processing.Reservation{Failure: &value}, nil
	}
	assignment, err := b.assignment(jobID)
	if err != nil {
		return processing.Reservation{}, err
	}
	reservation := processing.Reservation{Assignment: assignment}
	if b.LeaseExpiresAt != nil {
		reservation.LeaseExpiresAt, err = parseTimestamp(*b.LeaseExpiresAt)
	}
	return reservation, err
}

func (b lookupResponseBody) failedSnapshot(jobID string) (ExecutionSnapshot, error) {
	if b.LeaseExpiresAt != nil || b.Result != nil || b.CompletedAt != nil {
		return ExecutionSnapshot{}, errUnexpectedField
	}
	failure, err := terminalFailure(b.JobID, b.AttemptID, b.Failure, b.RecordedAt, jobID)
	if err != nil {
		return ExecutionSnapshot{}, err
	}
	return ExecutionSnapshot{Kind: ExecutionFailed, JobID: jobID, AttemptID: failure.Report.AttemptID, Failure: &failure}, nil
}

func terminalFailure(jobID, attemptID *string, body *failureReportBody, recordedAt *string, expectedJob string) (RecordedFailure, error) {
	if jobID == nil || attemptID == nil || body == nil || recordedAt == nil {
		return RecordedFailure{}, errMissingField
	}
	if *jobID != expectedJob {
		return RecordedFailure{}, errIdentityMismatch
	}
	report := FailureReport{JobID: *jobID, AttemptID: *attemptID, Code: body.Code, Message: body.Message}
	if err := validateFailure(report); err != nil {
		return RecordedFailure{}, err
	}
	instant, err := parseTimestamp(*recordedAt)
	if err != nil {
		return RecordedFailure{}, err
	}
	return RecordedFailure{Report: report, RecordedAt: instant}, nil
}
