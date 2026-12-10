package coordination

// AttemptIdentity identifies an attempt assigned by the coordination service.
type AttemptIdentity struct {
	JobID     string
	AttemptID string
}
