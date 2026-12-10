package coordination

// FailureReport describes a technical attempt failure; Message must not carry credentials or personal data.
type FailureReport struct {
	JobID     string
	AttemptID string
	Code      string
	Message   string
}
