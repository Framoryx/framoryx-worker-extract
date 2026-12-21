package localextraction

type report struct {
	Bucket               string `json:"bucket"`
	Key                  string `json:"key"`
	VersionID            string `json:"versionId,omitempty"`
	FrameCount           int64  `json:"frameCount"`
	ArchiveSizeBytes     int64  `json:"archiveSizeBytes"`
	ProcessingDurationMs int64  `json:"processingDurationMs"`
}
