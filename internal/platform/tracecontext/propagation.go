package tracecontext

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// CorrelationHeader carries the identifier of the logical journey.
const CorrelationHeader = "x-correlation-id"

// JournalHeader carries the identifier of the originating journal.
const JournalHeader = "x-journal-id"

// SessionHeader carries the identifier of the originating session.
const SessionHeader = "x-session-id"

// ExtractMessage replaces the previous trace and reads custom identifiers only from trusted metadata.
func ExtractMessage(ctx context.Context, carrier propagation.TextMapCarrier, trusted bool) context.Context {
	ctx = trace.ContextWithSpanContext(ctx, trace.SpanContext{})
	var ids Identifiers
	if carrier != nil {
		if multi, ok := carrier.(propagation.ValuesGetter); !ok || len(multi.Values("traceparent")) <= 1 {
			ctx = (propagation.TraceContext{}).Extract(ctx, carrier)
		}
		if trusted {
			ids = Identifiers{
				CorrelationID: headerID(carrier, CorrelationHeader),
				JournalID:     headerID(carrier, JournalHeader),
				SessionID:     headerID(carrier, SessionHeader),
			}
		}
	}
	return context.WithValue(ctx, identifiersKey, ids)
}

func headerID(carrier propagation.TextMapCarrier, name string) string {
	if multi, ok := carrier.(propagation.ValuesGetter); ok && len(multi.Values(name)) != 1 {
		return ""
	}
	value := carrier.Get(name)
	if !utf8.ValidString(value) || strings.TrimSpace(value) == "" || strings.ContainsFunc(value, unicode.IsControl) {
		return ""
	}
	return value
}

// InjectMessage writes W3C trace context and available journey identifiers to a fresh carrier.
func InjectMessage(ctx context.Context, carrier propagation.TextMapCarrier) {
	if carrier == nil {
		return
	}
	(propagation.TraceContext{}).Inject(ctx, carrier)
	ids := FromContext(ctx)
	if ids.CorrelationID != "" {
		carrier.Set(CorrelationHeader, ids.CorrelationID)
	}
	if ids.JournalID != "" {
		carrier.Set(JournalHeader, ids.JournalID)
	}
	if ids.SessionID != "" {
		carrier.Set(SessionHeader, ids.SessionID)
	}
}
