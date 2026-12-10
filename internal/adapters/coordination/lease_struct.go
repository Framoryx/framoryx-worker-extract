package coordination

import "time"

// Lease reports the service-assigned expiration of a current attempt.
type Lease struct {
	JobID     string
	AttemptID string
	ExpiresAt time.Time
}
