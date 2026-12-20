package coordination

type lookupResponseBody struct {
	Kind           string                `json:"kind"`
	JobID          *string               `json:"jobId"`
	AttemptID      *string               `json:"attemptId"`
	LeaseExpiresAt *string               `json:"leaseExpiresAt"`
	Result         *extractionResultBody `json:"result"`
	CompletedAt    *string               `json:"completedAt"`
	Failure        *failureReportBody    `json:"failure"`
	RecordedAt     *string               `json:"recordedAt"`
}
