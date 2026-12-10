package coordination

import (
	"context"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/attribute"
)

func requestAttributes(payload any) []attribute.KeyValue {
	var jobID, attemptID string
	switch request := payload.(type) {
	case acquisitionRequestBody:
		jobID = request.JobID
	case lookupRequestBody:
		jobID = request.JobID
	case attemptIdentityBody:
		jobID, attemptID = request.JobID, request.AttemptID
	case extractionResultBody:
		jobID, attemptID = request.JobID, request.AttemptID
	case failureRequestBody:
		jobID, attemptID = request.JobID, request.AttemptID
	}
	fields := []attribute.KeyValue{attribute.String("jobId", jobID)}
	if attemptID != "" {
		fields = append(fields, attribute.String("attemptId", attemptID))
	}
	return fields
}

func contextAttributes(ctx context.Context) []attribute.KeyValue {
	ids := tracecontext.FromContext(ctx)
	var fields []attribute.KeyValue
	if tracecontext.ValidID(ids.RequestID) {
		fields = append(fields, attribute.String("requestId", ids.RequestID))
	}
	if tracecontext.ValidID(ids.CorrelationID) {
		fields = append(fields, attribute.String("correlationId", ids.CorrelationID))
	}
	return fields
}

func responseAttributes(identity []attribute.KeyValue, response any) []attribute.KeyValue {
	if len(identity) > 1 {
		return identity
	}
	var attemptID string
	switch body := response.(type) {
	case *acquisitionResponseBody:
		if body.Job != nil {
			attemptID = body.Job.AttemptID
		} else if body.Result != nil {
			attemptID = body.Result.AttemptID
		}
	case *lookupResponseBody:
		if body.AttemptID != nil {
			attemptID = *body.AttemptID
		} else if body.Result != nil {
			attemptID = body.Result.AttemptID
		}
	}
	if attemptID != "" {
		identity = append(identity, attribute.String("attemptId", attemptID))
	}
	return identity
}
