package logging_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestSchemaFieldsTypesAndOneObjectPerLine(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "framoryx-worker-extract", nil)
	before := time.Now().Add(-time.Second)
	logger.Info("Primeiro registro", "frames", 5, "ratio", 0.5, "enabled", true, "name", "linha\nquebrada", "size", int64(2048))
	logger.Warn("Segundo registro", logging.Event("worker.custom"))
	logger.Error("Terceiro registro")
	entries := decodeLines(t, &output)
	if len(entries) != 3 || bytes.Count(output.Bytes(), []byte("\n")) != 3 {
		t.Fatalf("esperado um objeto JSON por linha: %q", output.String())
	}
	first := entries[0]
	stamp, ok := first["@timestamp"].(string)
	if !ok || !strings.HasSuffix(stamp, "Z") {
		t.Fatalf("@timestamp ausente ou fora de UTC: %v", first)
	}
	parsed, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil || parsed.Before(before) || parsed.After(time.Now().Add(time.Second)) {
		t.Fatalf("@timestamp inválido %q: %v", stamp, err)
	}
	if first["level"] != "INFO" || first["message"] != "Primeiro registro" || first["service.name"] != "framoryx-worker-extract" || first["event"] != logging.DefaultEvent {
		t.Fatalf("campos canônicos incorretos: %v", first)
	}
	assertNumber(t, first, "schema.version", "1")
	assertNumber(t, first, "frames", "5")
	assertNumber(t, first, "ratio", "0.5")
	assertNumber(t, first, "size", "2048")
	if first["enabled"] != true || first["name"] != "linha\nquebrada" {
		t.Fatalf("tipos escalares não preservados: %v", first)
	}
	assertAbsent(t, first, "time", "msg", "service", "traceId", "spanId", "correlationId", "requestId", "journalId", "sessionId", "exception.type", "exception.message", "stack_trace")
	if entries[1]["level"] != "WARN" || entries[1]["event"] != "worker.custom" || entries[2]["level"] != "ERROR" || entries[2]["message"] != "Terceiro registro" {
		t.Fatalf("nível ou evento não vieram do registro: %v", entries[1:])
	}
	assertUniqueTopLevelKeys(t, &output)
}

func TestLevelsComeFromRecordAndRespectConfiguredLevel(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", &slog.HandlerOptions{Level: slog.LevelDebug})
	logger.Debug("Depuração")
	logger.Log(context.Background(), slog.LevelInfo+2, "Nível customizado")
	entries := decodeLines(t, &output)
	if len(entries) != 2 || entries[0]["level"] != "DEBUG" || entries[1]["level"] != "INFO+2" {
		t.Fatalf("níveis incorretos: %v", entries)
	}
	output.Reset()
	filtered := logging.NewJSON(&output, "worker", &slog.HandlerOptions{Level: slog.LevelWarn})
	filtered.Info("Não deve aparecer")
	if output.Len() != 0 {
		t.Fatalf("nível configurado ignorado: %s", output.String())
	}
}

func TestEventComesFromLoggerWithFallback(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil)
	lifecycle := logger.With(logging.Event("worker.lifecycle"))
	lifecycle.Info("Evento herdado")
	lifecycle.Info("Evento do registro", logging.Event("worker.override"))
	logger.Info("Evento inválido", "event", 42)
	logger.Info("Grupo reservado", slog.Group("event", "name", "falso"))
	logger.WithGroup("details").Info("Evento aninhado", "event", "interno")
	entries := decodeLines(t, &output)
	want := []string{"worker.lifecycle", "worker.override", logging.DefaultEvent, logging.DefaultEvent, logging.DefaultEvent}
	for index, entry := range entries {
		if entry["event"] != want[index] {
			t.Errorf("registro %d: evento %v, esperado %s", index, entry["event"], want[index])
		}
	}
	details, ok := entries[4]["details"].(map[string]any)
	if !ok || details["event"] != "interno" {
		t.Fatalf("campo legítimo de grupo descartado: %v", entries[4])
	}
	assertUniqueTopLevelKeys(t, &output)
}

func TestAutomaticFieldsFollowActiveSpanAndProtectReservedKeys(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil)
	provider := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.NeverSample()))
	defer provider.Shutdown(context.Background())
	ctx, root := provider.Tracer("test").Start(tracecontext.NewAttempt(context.Background()), "root")
	defer root.End()
	ctx, child := provider.Tracer("test").Start(ctx, "child")
	defer child.End()
	logger.With("traceId", "falso", "operation", "extraction").WithGroup("details").With("requestId", "falso", "attempt", 1).InfoContext(ctx, "Extração iniciada", "spanId", "falso", "frames", 5, "message", "interna")
	entry := decodeSingle(t, &output)
	ids := tracecontext.FromContext(ctx)
	if entry["traceId"] != child.SpanContext().TraceID().String() || entry["spanId"] != child.SpanContext().SpanID().String() || entry["correlationId"] != ids.CorrelationID || entry["requestId"] != ids.RequestID || entry["service.name"] != "worker" {
		t.Fatalf("identificadores incorretos: %v", entry)
	}
	if trace.SpanContextFromContext(ctx).IsSampled() {
		t.Fatal("teste deveria usar trace não amostrado")
	}
	details := entry["details"].(map[string]any)
	if details["spanId"] != nil || details["requestId"] != nil || details["message"] != "interna" || entry["operation"] != "extraction" || entry["message"] != "Extração iniciada" {
		t.Fatalf("atributos comuns incorretos: %v", entry)
	}
	assertNumber(t, details, "frames", "5")
	assertNumber(t, details, "attempt", "1")
	assertAbsent(t, entry, "journalId", "sessionId")
}

func TestStartupAndGroups(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", &slog.HandlerOptions{Level: slog.LevelInfo})
	logger.Debug("Não deve aparecer")
	logger.WithGroup("").WithGroup("traceId").With(slog.Group("requestId", "fake", 1), slog.Group("extra", "service", "interno", "valid", true)).Info("Inicialização")
	entry := decodeSingle(t, &output)
	assertAbsent(t, entry, "traceId", "spanId", "correlationId", "requestId")
	extra := entry["extra"].(map[string]any)
	if extra["valid"] != true || extra["service"] != "interno" {
		t.Fatalf("grupo legítimo alterado: %v", entry)
	}
}

func TestConcurrentContextsRemainIsolatedAfterCancellation(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil).With("component", "test")
	var workers sync.WaitGroup
	for range 20 {
		ctx, cancel := context.WithCancel(tracecontext.NewAttempt(context.Background()))
		cancel()
		workers.Go(func() {
			logger.InfoContext(ctx, "Operação cancelada", logging.Event("test.cancelled"))
		})
	}
	workers.Wait()
	entries := decodeLines(t, &output)
	if len(entries) != 20 {
		t.Fatalf("esperadas 20 linhas, obtidas %d", len(entries))
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		id := entry["requestId"].(string)
		if seen[id] || !tracecontext.ValidID(id) || entry["event"] != "test.cancelled" || entry["component"] != "test" {
			t.Fatalf("contexto compartilhado entre operações: %v", entry)
		}
		seen[id] = true
	}
	assertUniqueTopLevelKeys(t, &output)
}

func TestBlankEventUsesSharedFallback(t *testing.T) {
	var output bytes.Buffer
	logging.NewJSON(&output, "worker", nil).Info("Evento em branco", logging.Event(" \t\n"))
	if entry := decodeSingle(t, &output); entry["event"] != logging.DefaultEvent {
		t.Fatalf("evento branco foi publicado: %v", entry)
	}
}
