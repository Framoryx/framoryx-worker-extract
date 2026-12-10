package coordination

type extractionResultBody struct {
	JobID                string               `json:"jobId"`
	VideoID              string               `json:"videoId"`
	AttemptID            string               `json:"attemptId"`
	Archive              *objectReferenceBody `json:"archive"`
	FrameCount           *int64               `json:"frameCount"`
	ArchiveSizeBytes     *int64               `json:"archiveSizeBytes"`
	ProcessingDurationNs *int64               `json:"processingDurationNs"`
}
