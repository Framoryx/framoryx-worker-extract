package coordination

type attemptIdentityBody struct {
	JobID     string `json:"jobId"`
	AttemptID string `json:"attemptId"`
}
