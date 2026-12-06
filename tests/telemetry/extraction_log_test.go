package telemetry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"sync"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/telemetry"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/trace"
)

func captureDefaultLogs(t *testing.T, options *slog.HandlerOptions) *bytes.Buffer {
	t.Helper()
	previous := slog.Default()
	previousWriter := log.Writer()
	previousFlags := log.Flags()
	var output bytes.Buffer
	slog.SetDefault(logging.NewJSON(&output, telemetry.ServiceName, options))
	t.Cleanup(func() {
		slog.SetDefault(previous)
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
	})
	return &output
}

func decodeLogs(t *testing.T, output *bytes.Buffer) []map[string]any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	decoder.UseNumber()
	var entries []map[string]any
	for decoder.More() {
		var entry map[string]any
		if err := decoder.Decode(&entry); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry)
	}
	return entries
}

func durationIsWholeMilliseconds(entry map[string]any) bool {
	number, ok := entry["duration_ms"].(json.Number)
	if !ok {
		return false
	}
	value, err := number.Int64()
	return err == nil && value >= 0
}

func TestExtractionLogsSuccessLifecycle(t *testing.T) {
	output := captureDefaultLogs(t, &slog.HandlerOptions{Level: slog.LevelDebug})
	tel, _, _ := testTelemetry(t)
	parentCtx, parent := tel.Tracer().Start(context.Background(), "parent")
	defer parent.End()
	ctx, finish := tel.BeginExtraction(parentCtx)
	finish(telemetry.ExtractionResult{FrameCount: 12, ArchiveSizeBytes: 2048})
	finish(telemetry.ExtractionResult{Err: errors.New("finalização repetida")})
	entries := decodeLogs(t, output)
	if len(entries) != 2 {
		t.Fatalf("esperados início e um término: %s", output.String())
	}
	started, succeeded := entries[0], entries[1]
	span := trace.SpanContextFromContext(ctx)
	ids := tracecontext.FromContext(ctx)
	for _, entry := range entries {
		if entry["traceId"] != span.TraceID().String() || entry["spanId"] != span.SpanID().String() || entry["requestId"] != ids.RequestID || entry["correlationId"] != ids.CorrelationID || entry["service.name"] != telemetry.ServiceName {
			t.Fatalf("log sem contexto da extração: %v", entry)
		}
	}
	if started["level"] != "DEBUG" || started["event"] != "extraction.started" || started["event.outcome"] != nil {
		t.Fatalf("início inválido: %v", started)
	}
	if succeeded["level"] != "INFO" || succeeded["event"] != "extraction.succeeded" || succeeded["event.outcome"] != logging.OutcomeSuccess || !durationIsWholeMilliseconds(succeeded) {
		t.Fatalf("término de sucesso inválido: %v", succeeded)
	}
	if succeeded["frame_count"] != json.Number("12") || succeeded["archive_size_bytes"] != json.Number("2048") || succeeded["exception.type"] != nil {
		t.Fatalf("resultado de sucesso inválido: %v", succeeded)
	}
}

func TestExtractionLogsSingleFailureUnderConcurrentFinish(t *testing.T) {
	output := captureDefaultLogs(t, &slog.HandlerOptions{Level: slog.LevelDebug})
	tel, reader, _ := testTelemetry(t)
	ctx, cancel := context.WithCancel(context.Background())
	extractionCtx, finish := tel.BeginExtraction(ctx)
	cancel()
	var workers sync.WaitGroup
	for range 20 {
		workers.Go(func() {
			finish(telemetry.ExtractionResult{FrameCount: 10, ArchiveSizeBytes: 1024, Err: errors.New("falha no processamento")})
		})
	}
	workers.Wait()
	entries := decodeLogs(t, output)
	var terminals []map[string]any
	for _, entry := range entries {
		if entry["event"] == "extraction.succeeded" || entry["event"] == "extraction.failed" {
			terminals = append(terminals, entry)
		}
	}
	if len(entries) != 2 || len(terminals) != 1 {
		t.Fatalf("esperado exatamente um término: %s", output.String())
	}
	failed := terminals[0]
	if failed["level"] != "ERROR" || failed["event"] != "extraction.failed" || failed["event.outcome"] != logging.OutcomeFailure || !durationIsWholeMilliseconds(failed) {
		t.Fatalf("término de falha inválido: %v", failed)
	}
	if failed["exception.type"] != "*errors.errorString" || failed["exception.message"] != "falha no processamento" {
		t.Fatalf("erro real não serializado: %v", failed)
	}
	for _, key := range []string{"frame_count", "archive_size_bytes", "error"} {
		if _, ok := failed[key]; ok {
			t.Errorf("falha reportou %q como resultado: %v", key, failed)
		}
	}
	if failed["requestId"] != tracecontext.FromContext(extractionCtx).RequestID {
		t.Fatalf("falha sem tentativa da extração: %v", failed)
	}
	assertSum(t, collectMetrics(t, reader), "extraction.jobs", 1)
}

func TestExtractionStartIsHiddenAtInfoLevel(t *testing.T) {
	output := captureDefaultLogs(t, nil)
	tel, _, _ := testTelemetry(t)
	_, finish := tel.BeginExtraction(context.Background())
	finish(telemetry.ExtractionResult{})
	entries := decodeLogs(t, output)
	if len(entries) != 1 || entries[0]["event"] != "extraction.succeeded" {
		t.Fatalf("nível padrão deveria registrar somente o término: %s", output.String())
	}
	for _, key := range []string{"frame_count", "archive_size_bytes"} {
		if _, ok := entries[0][key]; ok {
			t.Errorf("valor não positivo registrado em %q: %v", key, entries[0])
		}
	}
}
