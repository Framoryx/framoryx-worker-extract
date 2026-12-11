package dispatch

// Notice identifies a dispatch and the job to look up.
type Notice struct {
	MessageID string
	JobID     string
}
