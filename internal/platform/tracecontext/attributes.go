package tracecontext

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
)

// Attributes returns the operation identifiers available for spans and structured logs.
func Attributes(ctx context.Context) []attribute.KeyValue {
	ids := FromContext(ctx)
	if ids == (Identifiers{}) {
		return nil
	}
	present := make([]attribute.KeyValue, 0, 4)
	for _, field := range [...]attribute.KeyValue{
		attribute.String("requestId", ids.RequestID),
		attribute.String("correlationId", ids.CorrelationID),
		attribute.String("journalId", ids.JournalID),
		attribute.String("sessionId", ids.SessionID),
	} {
		if field.Value.AsString() != "" {
			present = append(present, field)
		}
	}
	return present
}
