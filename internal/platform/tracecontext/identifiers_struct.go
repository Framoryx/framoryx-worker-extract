package tracecontext

// Identifiers holds the local request ID and the journey identifiers received from a trusted source.
type Identifiers struct {
	CorrelationID string
	RequestID     string
	JournalID     string
	SessionID     string
}
