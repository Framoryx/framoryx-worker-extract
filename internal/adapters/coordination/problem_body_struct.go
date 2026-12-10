package coordination

type problemBody struct {
	Type     *string     `json:"type"`
	Title    *string     `json:"title"`
	Status   *int        `json:"status"`
	Detail   *string     `json:"detail"`
	Code     ProblemCode `json:"code"`
	Instance string      `json:"instance"`
}
