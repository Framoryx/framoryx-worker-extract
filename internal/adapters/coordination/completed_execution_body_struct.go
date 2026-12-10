package coordination

type completedExecutionBody struct {
	Kind        string                `json:"kind"`
	Result      *extractionResultBody `json:"result"`
	CompletedAt string                `json:"completedAt"`
}
