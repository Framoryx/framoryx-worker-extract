package coordination

import (
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

// Completion holds a durably accepted result and the service acceptance instant.
type Completion struct {
	Result      domain.ExtractionResult
	CompletedAt time.Time
}
