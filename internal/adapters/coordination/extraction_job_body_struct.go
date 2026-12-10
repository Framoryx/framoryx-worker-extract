package coordination

type extractionJobBody struct {
	JobID     string                 `json:"jobId"`
	AttemptID string                 `json:"attemptId"`
	Source    *videoSourceBody       `json:"source"`
	Options   *extractionOptionsBody `json:"options"`
}
