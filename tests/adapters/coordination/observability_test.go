package coordination_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

const remoteRequestID = "3f2b8c1e-9d4a-4b7e-8f6a-2c1d0e9b8a7f"

func newObservedClient(t *testing.T, reply stubReply) *observedClient {
	t.Helper()
	observed := &observedClient{
		spans:   tracetest.NewSpanRecorder(),
		metrics: sdkmetric.NewManualReader(),
		logs:    &bytes.Buffer{},
	}
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(observed.spans))
	meterProvider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(observed.metrics))
	t.Cleanup(func() {
		_ = tracerProvider.Shutdown(context.Background())
		_ = meterProvider.Shutdown(context.Background())
	})
	observed.stub = newStubServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-request-id", remoteRequestID)
		replying(reply)(w, r)
	})
	observed.client = newClientWith(t, coordination.Config{
		BaseURL: observed.stub.server.URL,
		Logger:  logging.NewJSON(observed.logs, "framoryx-worker-extract", &slog.HandlerOptions{Level: slog.LevelDebug}),
		Tracer:  tracerProvider.Tracer("test"),
		Meter:   meterProvider.Meter("test"),
	})
	return observed
}

func (o *observedClient) singleLog(t *testing.T) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(o.logs.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("esperada uma linha de log, obtidas %d: %s", len(lines), o.logs.String())
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("log não é JSON: %v", err)
	}
	return entry
}

func (o *observedClient) singleSpan(t *testing.T) sdktrace.ReadOnlySpan {
	t.Helper()
	spans := o.spans.Ended()
	if len(spans) != 1 {
		t.Fatalf("esperado um span, obtidos %d", len(spans))
	}
	return spans[0]
}

func (o *observedClient) metric(t *testing.T, name string) metricdata.Metrics {
	t.Helper()
	var collected metricdata.ResourceMetrics
	if err := o.metrics.Collect(context.Background(), &collected); err != nil {
		t.Fatal(err)
	}
	for _, scope := range collected.ScopeMetrics {
		for _, candidate := range scope.Metrics {
			if candidate.Name == name {
				return candidate
			}
		}
	}
	t.Fatalf("métrica %s ausente", name)
	return metricdata.Metrics{}
}

func assertMetricAttributes(t *testing.T, attributes attribute.Set, outcome string) {
	t.Helper()
	operation, _ := attributes.Value("operation")
	got, _ := attributes.Value("outcome")
	if attributes.Len() != 2 || operation.AsString() != "acquire" || got.AsString() != outcome {
		t.Errorf("atributos de métrica inesperados: %v", attributes.ToSlice())
	}
}

func TestSuccessfulCallIsTracedMeasuredAndLoggedWithoutPayload(t *testing.T) {
	observed := newObservedClient(t, jsonReply(activeAcquisitionJSON))
	carrier := propagation.MapCarrier{
		"x-correlation-id": "fluxo/Alpha",
		"x-journal-id":     "diario:Alpha",
		"x-session-id":     "sessao+Alpha",
	}
	ctx := tracecontext.NewAttempt(tracecontext.ExtractMessage(context.Background(), carrier, true))
	ids := tracecontext.FromContext(ctx)
	request := acquisitionRequest()
	request.AcquisitionKey = "segredo-da-aquisicao"

	if _, err := observed.client.Acquire(ctx, request); err != nil {
		t.Fatal(err)
	}

	span := observed.singleSpan(t)
	if span.Name() != "coordination.acquire" || span.SpanKind() != trace.SpanKindClient || span.Status().Code == codes.Error {
		t.Errorf("span inesperado: %s %v %v", span.Name(), span.SpanKind(), span.Status())
	}
	attributes := attribute.NewSet(span.Attributes()...)
	for key, want := range map[string]string{"jobId": jobID, "attemptId": attemptID,
		"requestId": ids.RequestID, "correlationId": ids.CorrelationID, "journalId": ids.JournalID, "sessionId": ids.SessionID} {
		value, found := attributes.Value(attribute.Key(key))
		if !found || value.AsString() != want {
			t.Errorf("atributo de span %s divergente: %v", key, value)
		}
	}
	header := observed.stub.single(t).Header
	traceparent := header.Get("traceparent")
	if !strings.Contains(traceparent, span.SpanContext().TraceID().String()) || !strings.Contains(traceparent, span.SpanContext().SpanID().String()) {
		t.Errorf("traceparent não corresponde ao span do cliente: %q", traceparent)
	}
	for name, want := range carrier {
		if header.Get(name) != want {
			t.Errorf("cabeçalho %s não propagado: %q", name, header.Get(name))
		}
	}
	if header.Get("x-request-id") != "" {
		t.Errorf("requestId local enviado como cabeçalho: %q", header.Get("x-request-id"))
	}

	entry := observed.singleLog(t)
	if entry["event"] != "coordination.request.succeeded" || entry["level"] != "DEBUG" || entry["correlationId"] != ids.CorrelationID {
		t.Errorf("log de sucesso inesperado: %v", entry)
	}
	if entry["coordination.remote_request_id"] != remoteRequestID || entry["traceId"] != span.SpanContext().TraceID().String() {
		t.Errorf("rastreabilidade ausente do log: %v", entry)
	}
	if entry["jobId"] != jobID || entry["attemptId"] != attemptID || entry["requestId"] != ids.RequestID || entry["journalId"] != ids.JournalID || entry["sessionId"] != ids.SessionID {
		t.Errorf("identidade da execução ausente do log: %v", entry)
	}
	for _, secret := range []string{"segredo-da-aquisicao", "originais", "resultados"} {
		if strings.Contains(observed.logs.String(), secret) {
			t.Errorf("log contém payload %q: %s", secret, observed.logs.String())
		}
	}

	requests, ok := observed.metric(t, "framoryx.app.coordination.requests").Data.(metricdata.Sum[int64])
	if !ok || len(requests.DataPoints) != 1 || requests.DataPoints[0].Value != 1 {
		t.Fatalf("contador inesperado: %+v", requests)
	}
	assertMetricAttributes(t, requests.DataPoints[0].Attributes, "success")
	duration, ok := observed.metric(t, "framoryx.app.coordination.duration").Data.(metricdata.Histogram[float64])
	if !ok || len(duration.DataPoints) != 1 || duration.DataPoints[0].Count != 1 {
		t.Fatalf("histograma inesperado: %+v", duration)
	}
	assertMetricAttributes(t, duration.DataPoints[0].Attributes, "success")
}

func TestFailureLevelsSeparateRejectionsFromIntegrationFailures(t *testing.T) {
	cases := []observedCase{
		{name: "conflito esperado", reply: problemReply(http.StatusConflict, "attempt_obsolete"), outcome: "rejected", event: "coordination.request.rejected", level: slog.LevelInfo},
		{name: "job inexistente", reply: problemReply(http.StatusNotFound, "job_not_found"), outcome: "rejected", event: "coordination.request.rejected", level: slog.LevelWarn, spanError: true},
		{name: "serviço indisponível", reply: problemReply(http.StatusServiceUnavailable, "coordination_unavailable"), outcome: "server_error", event: "coordination.request.failed", level: slog.LevelError, spanError: true},
		{name: "resposta inválida", reply: jsonReply(activeAcquisitionJSON + "{}"), outcome: "invalid_response", event: "coordination.request.failed", level: slog.LevelError, spanError: true},
		{name: "status inesperado", reply: stubReply{status: http.StatusNoContent}, outcome: "unexpected_status", event: "coordination.request.failed", level: slog.LevelError, spanError: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observed := newObservedClient(t, tc.reply)

			_, err := observed.client.Acquire(context.Background(), acquisitionRequest())

			if err == nil {
				t.Fatal("erro esperado")
			}
			entry := observed.singleLog(t)
			if entry["event"] != tc.event || entry["level"] != tc.level.String() || entry["coordination.outcome"] != tc.outcome {
				t.Errorf("log inesperado: %v", entry)
			}
			if strings.Contains(observed.logs.String(), "confidencial") || strings.Contains(observed.logs.String(), acquisitionKey) {
				t.Errorf("log contém detail remoto ou chave de aquisição: %s", observed.logs.String())
			}
			if got := observed.singleSpan(t).Status().Code == codes.Error; got != tc.spanError {
				t.Errorf("status do span: erro=%v, esperado %v", got, tc.spanError)
			}
			requests := observed.metric(t, "framoryx.app.coordination.requests").Data.(metricdata.Sum[int64])
			assertMetricAttributes(t, requests.DataPoints[0].Attributes, tc.outcome)
		})
	}
}

func TestTransitionsIncludeExecutionIdentityInLogsAndSpans(t *testing.T) {
	calls := map[string]func(context.Context, *coordination.Client) error{
		"renew": func(ctx context.Context, client *coordination.Client) error {
			_, err := client.Renew(ctx, coordination.AttemptIdentity{JobID: jobID, AttemptID: attemptID})
			return err
		},
		"complete": func(ctx context.Context, client *coordination.Client) error {
			return client.Complete(ctx, sampleResult())
		},
		"fail": func(ctx context.Context, client *coordination.Client) error {
			_, err := client.Fail(ctx, failureReport())
			return err
		},
	}
	replies := map[string]string{"renew": renewJSON, "complete": completedJSON, "fail": recordedFailureJSON}
	for operation, call := range calls {
		t.Run(operation, func(t *testing.T) {
			observed := newObservedClient(t, jsonReply(replies[operation]))
			ctx := tracecontext.NewAttempt(context.Background())
			if err := call(ctx, observed.client); err != nil {
				t.Fatal(err)
			}
			entry := observed.singleLog(t)
			attributes := attribute.NewSet(observed.singleSpan(t).Attributes()...)
			for key, want := range map[string]string{"jobId": jobID, "attemptId": attemptID} {
				value, found := attributes.Value(attribute.Key(key))
				if entry[key] != want || !found || value.AsString() != want {
					t.Errorf("identidade %s divergente no log ou span", key)
				}
			}
		})
	}
}

func TestTransportDetailsStayOutOfLogsAndSpans(t *testing.T) {
	secret := "detalhe-confidencial-do-transporte"
	failure := errors.New(secret)
	var logs bytes.Buffer
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	client := fakeClient(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, failure
	}), coordination.Config{
		Logger: logging.NewJSON(&logs, "framoryx-worker-extract", nil),
		Tracer: provider.Tracer("test"),
	})
	err := client.Complete(context.Background(), sampleResult())
	if !errors.Is(err, failure) {
		t.Fatalf("causa original perdida: %v", err)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(logs.String(), secret) {
		t.Fatal("detalhe do transporte exposto na mensagem pública ou log")
	}
	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("esperado um span, obtidos %d", len(spans))
	}
	for _, event := range spans[0].Events() {
		for _, field := range event.Attributes {
			if strings.Contains(field.Value.Emit(), secret) {
				t.Fatal("detalhe do transporte exposto no span")
			}
		}
	}
}
