package logging

import (
	"log/slog"
	"time"
)

// SchemaVersion identifies the version of the shared log schema.
const SchemaVersion = 1

// DefaultEvent names records that do not provide an event.
const DefaultEvent = "application.log"

// OutcomeSuccess reports an event that finished successfully.
const OutcomeSuccess = "success"

// OutcomeFailure reports an event that finished with a failure.
const OutcomeFailure = "failure"

const (
	timestampKey        = "@timestamp"
	levelKey            = "level"
	messageKey          = "message"
	serviceNameKey      = "service.name"
	schemaVersionKey    = "schema.version"
	eventKey            = "event"
	outcomeKey          = "event.outcome"
	durationKey         = "duration_ms"
	traceIDKey          = "traceId"
	spanIDKey           = "spanId"
	correlationIDKey    = "correlationId"
	requestIDKey        = "requestId"
	journalIDKey        = "journalId"
	sessionIDKey        = "sessionId"
	exceptionTypeKey    = "exception.type"
	exceptionMessageKey = "exception.message"
	stackTraceKey       = "stack_trace"
	legacyServiceKey    = "service"
	errorKey            = "error"
	exceptionKey        = "exception"
	timestampLayout     = time.RFC3339Nano
)

// Event returns the attribute that names the logged event.
func Event(name string) slog.Attr {
	return slog.String(eventKey, name)
}

// Outcome returns the attribute that reports the event outcome.
func Outcome(outcome string) slog.Attr {
	return slog.String(outcomeKey, outcome)
}

// Duration returns the elapsed time in whole milliseconds.
func Duration(elapsed time.Duration) slog.Attr {
	return slog.Int64(durationKey, elapsed.Milliseconds())
}

// Error returns an attribute normalized to exception fields, or an empty attribute when err is nil.
func Error(err error) slog.Attr {
	if err == nil {
		return slog.Attr{}
	}
	return slog.Any(errorKey, err)
}
