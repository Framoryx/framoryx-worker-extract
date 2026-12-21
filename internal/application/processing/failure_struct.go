package processing

import "time"

// Failure identifies a technical attempt outcome and its durable recording time.
type Failure struct {
	JobID      string
	AttemptID  string
	Code       string
	Message    string
	RecordedAt time.Time
}
