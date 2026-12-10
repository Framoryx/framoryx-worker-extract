package coordination

type videoSegmentBody struct {
	StartNs *int64 `json:"startNs"`
	EndNs   *int64 `json:"endNs"`
}
