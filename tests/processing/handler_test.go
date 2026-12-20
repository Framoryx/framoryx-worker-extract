package processing_test

import (
	"bytes"
	"context"
	"errors"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/dispatch"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/rabbitmq"
	"github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	managed "github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	platform "github.com/Framoryx/framoryx-worker-extract/internal/platform/processing"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/telemetry"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"log/slog"
	"testing"
	"time"
)

// Handle captures the acquisition request and local request context.
func (p *processor) Handle(ctx context.Context, r extraction.ExecutionRequest) (managed.Outcome, error) {
	p.requests = append(p.requests, r)
	p.ids = append(p.ids, tracecontext.FromContext(ctx))
	return p.outcome, p.err
}
func notice() dispatch.Delivery {
	return dispatch.Delivery{MessageID: "message-1", Type: "framoryx.extraction.requested.v1", ContentType: "application/json", ContentEncoding: "UTF-8", DeliveryMode: 2, Body: []byte(`{"schemaVersion":1,"jobId":"job-1"}`)}
}
func observedTelemetry(t *testing.T) (*telemetry.Telemetry, *tracetest.InMemoryExporter) {
	t.Helper()
	e := tracetest.NewInMemoryExporter()
	tel, err := telemetry.NewWithProviders(sdkmetric.NewMeterProvider(), sdktrace.NewTracerProvider(sdktrace.WithSyncer(e), sdktrace.WithSampler(sdktrace.AlwaysSample())))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tel.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return tel, e
}

func TestDeliveryPreservesJourneyAndRenewsAcquisitionIdentity(t *testing.T) {
	tel, exporter := observedTelemetry(t)
	p := &processor{outcome: managed.Outcome{Accepted: true}}
	h, err := platform.NewDeliveryHandler(p, tel)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(logging.NewJSON(&logs, telemetry.ServiceName, nil))
	t.Cleanup(func() { slog.SetDefault(previous) })
	headers := map[string]any{"x-correlation-id": "journey-42", "x-journal-id": "journal-42", "x-session-id": "session-42", "x-request-id": "remote-request", "traceparent": "00-11111111111111111111111111111111-2222222222222222-01"}
	for i := 0; i < 2; i++ {
		ctx, disposition, err := h(context.Background(), notice(), headers)
		if err != nil || disposition != rabbitmq.Accepted {
			t.Fatalf("desfecho entrega: %v %v", disposition, err)
		}
		if tracecontext.FromContext(ctx) != p.ids[i] {
			t.Fatal("IDs mudaram entre processamento e settlement")
		}
	}
	if len(p.requests) != 2 || p.requests[0].JobID != "job-1" || p.requests[0].AcquisitionKey == p.requests[1].AcquisitionKey || p.requests[0].AcquisitionKey == notice().MessageID {
		t.Fatalf("identidade da aquisição: %+v", p.requests)
	}
	for _, ids := range p.ids {
		if ids.CorrelationID != "journey-42" || ids.JournalID != "journal-42" || ids.SessionID != "session-42" || !tracecontext.ValidID(ids.RequestID) || ids.RequestID == "remote-request" {
			t.Fatalf("IDs: %+v", ids)
		}
	}
	if p.ids[0].RequestID == p.ids[1].RequestID {
		t.Fatal("requestId foi reutilizado")
	}
	spans := exporter.GetSpans()
	if len(spans) != 2 {
		t.Fatalf("spans: %d", len(spans))
	}
	for _, span := range spans {
		attrs := map[string]string{}
		for _, a := range span.Attributes {
			attrs[string(a.Key)] = a.Value.AsString()
		}
		for _, value := range []string{"journey-42", "journal-42", "session-42", "job-1", "message-1"} {
			found := false
			for _, a := range attrs {
				if a == value {
					found = true
				}
			}
			if !found {
				t.Fatalf("atributo %q ausente: %v", value, attrs)
			}
		}
		if span.SpanContext.TraceID() != trace.TraceID([16]byte{0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11}) {
			t.Fatal("trace remoto não preservado")
		}
	}
	for _, id := range p.ids {
		if !bytes.Contains(logs.Bytes(), []byte(id.RequestID)) {
			t.Fatal("requestId ausente nos logs")
		}
	}
}

func TestDeliveryDispositionFollowsDurableAcceptance(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		t.Run(map[bool]string{false: "sem aceite", true: "aceito"}[accepted], func(t *testing.T) {
			tel, _ := observedTelemetry(t)
			p := &processor{outcome: managed.Outcome{Accepted: accepted}, err: errors.New("falha")}
			h, _ := platform.NewDeliveryHandler(p, tel)
			_, d, e := h(context.Background(), notice(), nil)
			if accepted {
				if d != rabbitmq.Accepted || e != nil {
					t.Fatalf("aceite durável: %v %v", d, e)
				}
			} else if d != rabbitmq.Retry || e == nil {
				t.Fatalf("sem desfecho: %v %v", d, e)
			}
		})
	}
}
func TestInvalidDeliveryIsQuarantinedWithoutProcessing(t *testing.T) {
	tel, _ := observedTelemetry(t)
	p := &processor{}
	h, _ := platform.NewDeliveryHandler(p, tel)
	d := notice()
	d.Body = []byte(`{"schemaVersion":2,"jobId":"job-1"}`)
	_, disposition, err := h(context.Background(), d, nil)
	if err != nil || disposition != rabbitmq.Quarantine || len(p.requests) != 0 {
		t.Fatalf("contrato inválido: %v %v chamadas%d", disposition, err, len(p.requests))
	}
}
func TestCanceledDeliveryIsNeverAcknowledged(t *testing.T) {
	tel, _ := observedTelemetry(t)
	p := &processor{outcome: managed.Outcome{Accepted: true}}
	h, _ := platform.NewDeliveryHandler(p, tel)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, d, err := h(ctx, notice(), nil)
	if d != rabbitmq.Retry || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelamento: %v %v", d, err)
	}
}
func TestRecordedFailureAcknowledgesWithFailedSpan(t *testing.T) {
	tel, e := observedTelemetry(t)
	p := &processor{outcome: managed.Outcome{Accepted: true, Failure: &managed.Failure{JobID: "job-1", AttemptID: "attempt-1", Code: "attempts_exhausted", Message: "Limite atingido.", RecordedAt: time.Now()}}}
	h, _ := platform.NewDeliveryHandler(p, tel)
	_, d, err := h(context.Background(), notice(), nil)
	if err != nil || d != rabbitmq.Accepted {
		t.Fatalf("falha durável: %v %v", d, err)
	}
	spans := e.GetSpans()
	if len(spans) != 1 || spans[0].Status.Code != codes.Error {
		t.Fatalf("falha não observada no span: %+v", spans)
	}
}
func TestDeliveryHandlerRequiresDependencies(t *testing.T) {
	tel, _ := observedTelemetry(t)
	if _, err := platform.NewDeliveryHandler(nil, tel); !errors.Is(err, platform.ErrInvalidConfig) {
		t.Fatal("processador ausente aceito")
	}
	if _, err := platform.NewDeliveryHandler(&processor{}, nil); !errors.Is(err, platform.ErrInvalidConfig) {
		t.Fatal("telemetria ausente aceita")
	}
}
