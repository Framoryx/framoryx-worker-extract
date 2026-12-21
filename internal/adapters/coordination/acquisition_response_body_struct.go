package coordination

type acquisitionResponseBody struct {
	Kind           string                `json:"kind"`
	Job            *extractionJobBody    `json:"job"`
	Destination    *objectReferenceBody  `json:"destination"`
	LeaseExpiresAt *string               `json:"leaseExpiresAt"`
	Result         *extractionResultBody `json:"result"`
	CompletedAt    *string               `json:"completedAt"`
	JobID          *string               `json:"jobId"`
	AttemptID      *string               `json:"attemptId"`
	Failure        *failureReportBody    `json:"failure"`
	RecordedAt     *string               `json:"recordedAt"`
}
