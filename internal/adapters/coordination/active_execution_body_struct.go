package coordination

type activeExecutionBody struct {
	Kind           string `json:"kind"`
	JobID          string `json:"jobId"`
	AttemptID      string `json:"attemptId"`
	LeaseExpiresAt string `json:"leaseExpiresAt"`
}
