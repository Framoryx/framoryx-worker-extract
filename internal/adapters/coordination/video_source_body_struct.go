package coordination

type videoSourceBody struct {
	VideoID string               `json:"videoId"`
	Object  *objectReferenceBody `json:"object"`
}
