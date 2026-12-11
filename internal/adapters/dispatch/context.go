package dispatch

import (
	"context"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/propagation"
)

// ExtractContext reads canonical AMQP tracing headers for a delivery.
func ExtractContext(ctx context.Context, headers map[string]any, trusted bool) context.Context {
	carrier := propagation.MapCarrier{}
	for _, name := range []string{"traceparent", "tracestate", tracecontext.CorrelationHeader, tracecontext.JournalHeader, tracecontext.SessionHeader} {
		if value, ok := headers[name].(string); ok {
			carrier[name] = value
		}
	}
	return tracecontext.ExtractMessage(ctx, carrier, trusted)
}
