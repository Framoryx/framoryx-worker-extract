package processing

import domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"

// Outcome distinguishes a durably accepted outcome from work awaiting redelivery.
type Outcome struct {
	Accepted bool
	Produced bool
	Result   *domain.ExtractionResult
	Failure  *Failure
}
