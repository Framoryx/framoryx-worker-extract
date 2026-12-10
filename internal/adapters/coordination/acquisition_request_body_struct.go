package coordination

type acquisitionRequestBody struct {
	JobID          string `json:"jobId"`
	AcquisitionKey string `json:"acquisitionKey"`
}
