package processing_test

import (
	"context"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
	"sync"
	"time"
)

type scenario struct {
	mu                                 sync.Mutex
	reservation                        processing.Reservation
	reserveErr                         error
	completeFn                         func(context.Context, domain.ExtractionResult) error
	lookupFn                           func(context.Context) (processing.Outcome, error)
	renewFn                            func(context.Context) (time.Time, error)
	processFn                          func(context.Context) error
	failFn                             func(context.Context, processing.Failure) (processing.Failure, error)
	requests                           []application.ExecutionRequest
	results                            []domain.ExtractionResult
	reports                            []processing.Failure
	opens, processes, stores, renewals int
	closeErr                           error
}
