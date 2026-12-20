package coordination

import "time"

// ExecutionSnapshot is a read-only view of a job; it never authorizes processing.
// AttemptID and LeaseExpiresAt are set only for ExecutionActive, and Completion only for ExecutionCompleted.
type ExecutionSnapshot struct {
	Kind           ExecutionKind
	JobID          string
	AttemptID      string
	LeaseExpiresAt time.Time
	Completion     *Completion
	Failure        *RecordedFailure
}
