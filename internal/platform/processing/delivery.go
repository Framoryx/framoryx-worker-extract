package processing

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/dispatch"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/rabbitmq"
	"github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/telemetry"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// NewDeliveryHandler centralizes message tracing and durable settlement decisions.
func NewDeliveryHandler(processor Processor, tel *telemetry.Telemetry) (rabbitmq.Handler, error) {
	if processor == nil || tel == nil {
		return nil, ErrInvalidConfig
	}
	return func(ctx context.Context, delivery dispatch.Delivery, headers map[string]any) (context.Context, rabbitmq.Disposition, error) {
		ctx = dispatch.ExtractContext(ctx, headers, true)
		notice, err := dispatch.Decode(delivery)
		if err != nil {
			ctx = tracecontext.NewAttempt(ctx)
			slog.WarnContext(ctx, "Entrega inválida será preservada em quarentena", logging.Event("worker.delivery.invalid"), logging.Outcome(logging.OutcomeFailure))
			return ctx, rabbitmq.Quarantine, nil
		}
		ctx, finish := tel.BeginExtraction(ctx)
		span := trace.SpanFromContext(ctx)
		span.SetAttributes(attribute.String("messaging.system", "rabbitmq"), attribute.String("messaging.message.id", notice.MessageID), attribute.String("job.id", notice.JobID))
		outcome, err := processor.Handle(ctx, extraction.ExecutionRequest{JobID: notice.JobID, AcquisitionKey: uuid.NewString()})
		measurement := telemetry.ExtractionResult{Err: err}
		if outcome.Result != nil {
			if outcome.Produced {
				measurement.FrameCount = outcome.Result.FrameCount
				measurement.ArchiveSizeBytes = outcome.Result.ArchiveSizeBytes
			}
			span.SetAttributes(attribute.String("attempt.id", outcome.Result.AttemptID))
		}
		if outcome.Failure != nil {
			measurement.Err = errors.New("execução encerrada com falha durável")
			kind := "reported"
			if outcome.Failure.Code == "attempts_exhausted" || outcome.Failure.Code == "execution_failed" {
				kind = outcome.Failure.Code
			}
			span.SetAttributes(attribute.String("attempt.id", outcome.Failure.AttemptID), attribute.String("execution.failure.kind", kind))
		}
		finish(measurement)
		if ctx.Err() != nil {
			return ctx, rabbitmq.Retry, ctx.Err()
		}
		if outcome.Accepted {
			return ctx, rabbitmq.Accepted, nil
		}
		return ctx, rabbitmq.Retry, err
	}, nil
}
