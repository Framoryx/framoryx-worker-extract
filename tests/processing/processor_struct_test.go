package processing_test

import (
	"github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	managed "github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
)

type processor struct {
	outcome  managed.Outcome
	err      error
	requests []extraction.ExecutionRequest
	ids      []tracecontext.Identifiers
}
