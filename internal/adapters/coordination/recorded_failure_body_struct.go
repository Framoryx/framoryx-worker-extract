package coordination

type recordedFailureBody struct {
	JobID      string             `json:"jobId"`
	AttemptID  string             `json:"attemptId"`
	Failure    *failureReportBody `json:"failure"`
	RecordedAt string             `json:"recordedAt"`
}
