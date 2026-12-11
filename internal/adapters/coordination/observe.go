package coordination

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/telemetry"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
)

const (
	outcomeSuccess          = "success"
	outcomeRejected         = "rejected"
	outcomeServerError      = "server_error"
	outcomeTimeout          = "timeout"
	outcomeCanceled         = "canceled"
	outcomeTransportError   = "transport_error"
	outcomeInvalidResponse  = "invalid_response"
	outcomeUnexpectedStatus = "unexpected_status"
	outcomeInvalidInput     = "invalid_input"
)

func (c *Client) registerMetrics(meter metric.Meter) error {
	if meter == nil {
		meter = metricnoop.NewMeterProvider().Meter("")
	}
	var err error
	if c.requests, err = meter.Int64Counter(telemetry.MetricPrefix+"coordination.requests",
		metric.WithUnit("{request}"),
		metric.WithDescription("Total de chamadas ao serviço de coordenação"),
	); err != nil {
		return fmt.Errorf("criar contador de chamadas à coordenação: %w", err)
	}
	if c.duration, err = meter.Float64Histogram(telemetry.MetricPrefix+"coordination.duration",
		metric.WithUnit("s"),
		metric.WithDescription("Duração das chamadas ao serviço de coordenação"),
	); err != nil {
		return fmt.Errorf("criar histograma de duração da coordenação: %w", err)
	}
	return nil
}

func (c *Client) observe(ctx context.Context, span trace.Span, operation string, reply exchange, err error, elapsed time.Duration, identity []attribute.KeyValue) {
	outcome := outcomeOf(err)
	measured := metric.WithAttributes(attribute.String("operation", operation), attribute.String("outcome", outcome))
	c.requests.Add(ctx, 1, measured)
	c.duration.Record(ctx, elapsed.Seconds(), measured)
	span.SetAttributes(attribute.String("coordination.operation", operation), attribute.String("coordination.outcome", outcome))
	attrs := []any{
		slog.String("coordination.operation", operation),
		slog.String("coordination.outcome", outcome),
		logging.Duration(elapsed),
	}
	for _, field := range identity {
		attrs = append(attrs, slog.String(string(field.Key), field.Value.AsString()))
	}
	if reply.status != 0 {
		span.SetAttributes(attribute.Int("http.response.status_code", reply.status))
		attrs = append(attrs, slog.Int("http.response.status_code", reply.status))
	}
	var callErr *Error
	if errors.As(err, &callErr) && callErr.Code != "" {
		attrs = append(attrs, slog.String("coordination.problem_code", string(callErr.Code)))
	}
	if remote := reply.header.Values(requestIDHeader); len(remote) == 1 && tracecontext.ValidID(remote[0]) {
		attrs = append(attrs, slog.String("coordination.remote_request_id", remote[0]))
	}
	c.report(ctx, span, outcome, reply.status, err, attrs)
}

func (c *Client) report(ctx context.Context, span trace.Span, outcome string, status int, err error, attrs []any) {
	logger := c.logger
	if logger == nil {
		logger = slog.Default()
	}
	switch outcome {
	case outcomeSuccess:
		logger.DebugContext(ctx, "Chamada à coordenação concluída",
			append(attrs, logging.Event("coordination.request.succeeded"), logging.Outcome(logging.OutcomeSuccess))...)
	case outcomeRejected:
		level := slog.LevelInfo
		if status != http.StatusConflict {
			level = slog.LevelWarn
			span.SetStatus(codes.Error, "chamada à coordenação rejeitada")
		}
		logger.Log(ctx, level, "Chamada à coordenação rejeitada pelo serviço",
			append(attrs, logging.Event("coordination.request.rejected"), logging.Outcome(logging.OutcomeFailure))...)
	case outcomeCanceled:
		span.SetStatus(codes.Error, "chamada à coordenação cancelada")
		logger.WarnContext(ctx, "Chamada à coordenação cancelada; resultado remoto incerto",
			append(attrs, logging.Event("coordination.request.canceled"), logging.Outcome(logging.OutcomeFailure))...)
	default:
		span.RecordError(err)
		span.SetStatus(codes.Error, "falha na chamada à coordenação")
		logger.ErrorContext(ctx, "Falha na chamada à coordenação",
			append(attrs,
				logging.Event("coordination.request.failed"),
				logging.Outcome(logging.OutcomeFailure),
				slog.Bool("coordination.uncertain", errors.Is(err, ErrOutcomeUncertain)),
				logging.Error(err),
			)...)
	}
}

func outcomeOf(err error) string {
	var callErr *Error
	switch {
	case err == nil:
		return outcomeSuccess
	case errors.Is(err, context.Canceled):
		return outcomeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return outcomeTimeout
	case !errors.As(err, &callErr):
		return outcomeInvalidInput
	case errors.Is(err, ErrInvalidResponse):
		return outcomeInvalidResponse
	case callErr.StatusCode >= http.StatusInternalServerError:
		return outcomeServerError
	case errors.Is(err, ErrRejected):
		return outcomeRejected
	case callErr.StatusCode != 0:
		return outcomeUnexpectedStatus
	default:
		return outcomeTransportError
	}
}
