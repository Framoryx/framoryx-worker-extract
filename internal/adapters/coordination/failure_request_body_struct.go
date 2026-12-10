package coordination

type failureRequestBody struct {
	JobID     string            `json:"jobId"`
	AttemptID string            `json:"attemptId"`
	Failure   failureReportBody `json:"failure"`
}
