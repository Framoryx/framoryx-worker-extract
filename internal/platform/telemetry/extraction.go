package telemetry

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// BeginExtraction starts observing one extraction attempt and returns a finish function that records it once.
func (t *Telemetry) BeginExtraction(ctx context.Context) (context.Context, func(ExtractionResult)) {
	ctx = tracecontext.NewAttempt(ctx)
	ctx, span := t.tracer.Start(ctx, "extraction.execute", trace.WithSpanKind(trace.SpanKindConsumer), trace.WithAttributes(tracecontext.Attributes(ctx)...))
	startedAt := time.Now()
	t.activeJobs.Add(ctx, 1)
	slog.DebugContext(ctx, "Extração iniciada", logging.Event("extraction.started"))
	var once sync.Once

	return ctx, func(result ExtractionResult) {
		once.Do(func() {
			elapsed := time.Since(startedAt)
			status := "success"
			if result.Err != nil {
				status = "failure"
				t.failures.Add(ctx, 1)
				span.RecordError(result.Err)
				span.SetStatus(codes.Error, "falha na extração")
			} else {
				if result.FrameCount > 0 {
					t.frames.Add(ctx, result.FrameCount)
				}
				if result.ArchiveSizeBytes > 0 {
					t.archiveSize.Record(ctx, result.ArchiveSizeBytes)
				}
			}

			attrs := metric.WithAttributes(attribute.String("status", status))
			t.jobs.Add(ctx, 1, attrs)
			t.duration.Record(ctx, elapsed.Seconds(), attrs)
			span.SetAttributes(
				attribute.String("extraction.status", status),
				attribute.Int64("extraction.frame_count", result.FrameCount),
				attribute.Int64("archive.size_bytes", result.ArchiveSizeBytes),
			)
			logExtractionOutcome(ctx, result, elapsed)
			t.activeJobs.Add(ctx, -1)
			span.End()
		})
	}
}

func logExtractionOutcome(ctx context.Context, result ExtractionResult, elapsed time.Duration) {
	if result.Err != nil {
		slog.ErrorContext(ctx, "Falha na extração",
			logging.Event("extraction.failed"),
			logging.Outcome(logging.OutcomeFailure),
			logging.Duration(elapsed),
			logging.Error(result.Err),
		)
		return
	}
	attrs := []any{
		logging.Event("extraction.succeeded"),
		logging.Outcome(logging.OutcomeSuccess),
		logging.Duration(elapsed),
	}
	if result.FrameCount > 0 {
		attrs = append(attrs, slog.Int64("frame_count", result.FrameCount))
	}
	if result.ArchiveSizeBytes > 0 {
		attrs = append(attrs, slog.Int64("archive_size_bytes", result.ArchiveSizeBytes))
	}
	slog.InfoContext(ctx, "Extração concluída", attrs...)
}
