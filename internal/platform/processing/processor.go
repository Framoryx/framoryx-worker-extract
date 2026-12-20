package processing

import (
	"context"

	"github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	managed "github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
)

// Processor handles one acquisition and returns only durable settlement evidence.
type Processor interface {
	Handle(context.Context, extraction.ExecutionRequest) (managed.Outcome, error)
}
