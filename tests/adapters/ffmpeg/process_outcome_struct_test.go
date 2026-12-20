package ffmpeg_test

import application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"

type processOutcome struct {
	archive application.ProcessedArchive
	err     error
}
