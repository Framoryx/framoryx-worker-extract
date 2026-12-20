package localextraction

import (
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

type request struct {
	source    domain.ObjectReference
	archive   domain.ObjectReference
	options   domain.ExtractionOptions
	processor ffmpeg.Config
	timeout   time.Duration
}
