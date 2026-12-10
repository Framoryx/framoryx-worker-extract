package coordination

type extractionOptionsBody struct {
	Mode            string             `json:"mode"`
	Segments        []videoSegmentBody `json:"segments"`
	FrameIntervalNs *int64             `json:"frameIntervalNs"`
	ImageFormat     string             `json:"imageFormat"`
}
