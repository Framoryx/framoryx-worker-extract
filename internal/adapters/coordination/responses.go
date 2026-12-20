package coordination

import (
	"strings"

	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func (b acquisitionResponseBody) assignment(jobID string) (application.Assignment, error) {
	if b.JobID != nil || b.AttemptID != nil || b.Failure != nil || b.RecordedAt != nil {
		return application.Assignment{}, errUnexpectedField
	}
	switch ExecutionKind(b.Kind) {
	case ExecutionActive:
		return b.activeAssignment(jobID)
	case ExecutionCompleted:
		return b.completedAssignment(jobID)
	default:
		return application.Assignment{}, errUnexpectedKind
	}
}

func (b acquisitionResponseBody) activeAssignment(jobID string) (application.Assignment, error) {
	if b.Result != nil || b.CompletedAt != nil {
		return application.Assignment{}, errUnexpectedField
	}
	if b.LeaseExpiresAt == nil {
		return application.Assignment{}, errMissingField
	}
	job, err := b.Job.job()
	if err != nil {
		return application.Assignment{}, err
	}
	if job.ID != jobID {
		return application.Assignment{}, errIdentityMismatch
	}
	destination, err := b.Destination.reference()
	if err != nil {
		return application.Assignment{}, err
	}
	if destination.Bucket == job.Source.Object.Bucket && destination.Key == job.Source.Object.Key {
		return application.Assignment{}, errSameLocation
	}
	if _, err := parseTimestamp(*b.LeaseExpiresAt); err != nil {
		return application.Assignment{}, err
	}
	return application.Assignment{Job: &job, Destination: destination}, nil
}

func (b acquisitionResponseBody) completedAssignment(jobID string) (application.Assignment, error) {
	if b.Job != nil || b.Destination != nil || b.LeaseExpiresAt != nil {
		return application.Assignment{}, errUnexpectedField
	}
	if b.CompletedAt == nil {
		return application.Assignment{}, errMissingField
	}
	completion, err := acceptedCompletion(b.Result, *b.CompletedAt, jobID)
	if err != nil {
		return application.Assignment{}, err
	}
	return application.Assignment{Completed: &completion.Result}, nil
}

func (b lookupResponseBody) snapshot(jobID string) (ExecutionSnapshot, error) {
	if ExecutionKind(b.Kind) == ExecutionFailed {
		return b.failedSnapshot(jobID)
	}
	if b.Failure != nil || b.RecordedAt != nil {
		return ExecutionSnapshot{}, errUnexpectedField
	}
	switch ExecutionKind(b.Kind) {
	case ExecutionUnassigned:
		if b.AttemptID != nil || b.LeaseExpiresAt != nil || b.Result != nil || b.CompletedAt != nil {
			return ExecutionSnapshot{}, errUnexpectedField
		}
		if err := matchJob(b.JobID, jobID); err != nil {
			return ExecutionSnapshot{}, err
		}
		return ExecutionSnapshot{Kind: ExecutionUnassigned, JobID: jobID}, nil
	case ExecutionActive:
		return b.activeSnapshot(jobID)
	case ExecutionCompleted:
		return b.completedSnapshot(jobID)
	default:
		return ExecutionSnapshot{}, errUnexpectedKind
	}
}

func (b lookupResponseBody) activeSnapshot(jobID string) (ExecutionSnapshot, error) {
	if b.Result != nil || b.CompletedAt != nil {
		return ExecutionSnapshot{}, errUnexpectedField
	}
	if err := matchJob(b.JobID, jobID); err != nil {
		return ExecutionSnapshot{}, err
	}
	if b.AttemptID == nil || b.LeaseExpiresAt == nil {
		return ExecutionSnapshot{}, errMissingField
	}
	if strings.TrimSpace(*b.AttemptID) == "" {
		return ExecutionSnapshot{}, domain.ErrInvalidID
	}
	leaseExpiresAt, err := parseTimestamp(*b.LeaseExpiresAt)
	if err != nil {
		return ExecutionSnapshot{}, err
	}
	return ExecutionSnapshot{Kind: ExecutionActive, JobID: jobID, AttemptID: *b.AttemptID, LeaseExpiresAt: leaseExpiresAt}, nil
}

func (b lookupResponseBody) completedSnapshot(jobID string) (ExecutionSnapshot, error) {
	if b.JobID != nil || b.AttemptID != nil || b.LeaseExpiresAt != nil {
		return ExecutionSnapshot{}, errUnexpectedField
	}
	if b.CompletedAt == nil {
		return ExecutionSnapshot{}, errMissingField
	}
	completion, err := acceptedCompletion(b.Result, *b.CompletedAt, jobID)
	if err != nil {
		return ExecutionSnapshot{}, err
	}
	return ExecutionSnapshot{Kind: ExecutionCompleted, JobID: jobID, Completion: &completion}, nil
}

func (b activeExecutionBody) lease(attempt AttemptIdentity) (Lease, error) {
	if ExecutionKind(b.Kind) != ExecutionActive {
		return Lease{}, errUnexpectedKind
	}
	if b.JobID != attempt.JobID || b.AttemptID != attempt.AttemptID {
		return Lease{}, errIdentityMismatch
	}
	expiresAt, err := parseTimestamp(b.LeaseExpiresAt)
	if err != nil {
		return Lease{}, err
	}
	return Lease{JobID: attempt.JobID, AttemptID: attempt.AttemptID, ExpiresAt: expiresAt}, nil
}

func (b completedExecutionBody) completion(submitted domain.ExtractionResult) (Completion, error) {
	if ExecutionKind(b.Kind) != ExecutionCompleted {
		return Completion{}, errUnexpectedKind
	}
	completion, err := acceptedCompletion(b.Result, b.CompletedAt, submitted.JobID)
	if err != nil {
		return Completion{}, err
	}
	if completion.Result != submitted {
		return Completion{}, errResultMismatch
	}
	return completion, nil
}

func (b recordedFailureBody) recorded(report FailureReport) (RecordedFailure, error) {
	if b.Failure == nil {
		return RecordedFailure{}, errMissingField
	}
	if b.JobID != report.JobID || b.AttemptID != report.AttemptID {
		return RecordedFailure{}, errIdentityMismatch
	}
	if b.Failure.Code != report.Code || b.Failure.Message != report.Message {
		return RecordedFailure{}, errFailureMismatch
	}
	recordedAt, err := parseTimestamp(b.RecordedAt)
	if err != nil {
		return RecordedFailure{}, err
	}
	return RecordedFailure{Report: report, RecordedAt: recordedAt}, nil
}

func acceptedCompletion(body *extractionResultBody, completedAt, jobID string) (Completion, error) {
	result, err := body.result()
	if err != nil {
		return Completion{}, err
	}
	if result.JobID != jobID {
		return Completion{}, errIdentityMismatch
	}
	instant, err := parseTimestamp(completedAt)
	if err != nil {
		return Completion{}, err
	}
	return Completion{Result: result, CompletedAt: instant}, nil
}

func matchJob(received *string, expected string) error {
	if received == nil {
		return errMissingField
	}
	if *received != expected {
		return errIdentityMismatch
	}
	return nil
}
