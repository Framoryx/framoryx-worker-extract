package coordination

import "time"

// RecordedFailure is a failure confirmed by the service with its recording instant.
type RecordedFailure struct {
	Report     FailureReport
	RecordedAt time.Time
}
