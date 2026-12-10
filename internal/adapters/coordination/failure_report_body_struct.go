package coordination

type failureReportBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
