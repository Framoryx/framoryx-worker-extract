package logging_test

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
)

var forgedCanonicalArgs = []any{
	"@timestamp", "1999-01-01T00:00:00Z",
	"level", "DEBUG",
	"message", "forjada",
	"service.name", "outro",
	"schema.version", 99,
	"traceId", "falso",
	"spanId", "falso",
	"correlationId", "falso",
	"requestId", "falso",
	"journalId", "falso",
	"sessionId", "falso",
	"exception.type", "falso",
	"exception.message", "falso",
	"stack_trace", "falso",
	"time", "falso",
	"msg", "falso",
	"service", "falso",
}

func assertCanonicalPreserved(t *testing.T, entry map[string]any, ids tracecontext.Identifiers) {
	t.Helper()
	if entry["level"] != "INFO" || entry["message"] != "Mensagem real" || entry["service.name"] != "worker" || entry["event"] != logging.DefaultEvent {
		t.Fatalf("campos canônicos substituídos: %v", entry)
	}
	if stamp, _ := entry["@timestamp"].(string); strings.HasPrefix(stamp, "1999") || !strings.HasSuffix(stamp, "Z") {
		t.Fatalf("@timestamp substituído: %v", entry)
	}
	assertNumber(t, entry, "schema.version", "1")
	if entry["correlationId"] != ids.CorrelationID || entry["requestId"] != ids.RequestID {
		t.Fatalf("identificadores substituídos: %v", entry)
	}
	assertAbsent(t, entry, "traceId", "spanId", "journalId", "sessionId", "exception.type", "exception.message", "stack_trace", "time", "msg", "service")
}

func TestAttributesGroupsAndLogValuersCannotForgeCanonicalFields(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil)
	ctx := tracecontext.NewAttempt(context.Background())
	inlineValuer := forgedValuer(func() slog.Value {
		return slog.GroupValue(slog.String("traceId", "falso"), slog.String("message", "forjada"), slog.String("kept", "sim"))
	})
	scalarValuer := forgedValuer(func() slog.Value {
		return slog.StringValue("falso")
	})
	args := append(slices.Clone(forgedCanonicalArgs),
		slog.Group("", forgedCanonicalArgs...),
		slog.Any("", inlineValuer),
		slog.Any("requestId", scalarValuer),
		slog.Group("traceId", "value", "falso"),
		slog.Group("level", "value", "falso"),
	)
	logger.With(forgedCanonicalArgs...).With(slog.Group("", forgedCanonicalArgs...)).InfoContext(ctx, "Mensagem real", args...)
	entry := decodeSingle(t, &output)
	assertCanonicalPreserved(t, entry, tracecontext.FromContext(ctx))
	if entry["kept"] != "sim" {
		t.Fatalf("atributo legítimo de LogValuer descartado: %v", entry)
	}
	assertUniqueTopLevelKeys(t, &output)
}

func TestReservedGroupNamesAreIgnoredWithoutFlatteningLegitimateGroups(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil)
	ctx := tracecontext.NewAttempt(context.Background())
	logger.WithGroup("service.name").WithGroup("level").WithGroup("message").InfoContext(ctx, "Mensagem real", "valid", true)
	logger.WithGroup("details").InfoContext(ctx, "Mensagem real", "message", "interna", "level", 3, "time", "agora")
	entries := decodeLines(t, &output)
	if len(entries) != 2 {
		t.Fatalf("esperadas duas linhas: %s", output.String())
	}
	assertCanonicalPreserved(t, entries[0], tracecontext.FromContext(ctx))
	if entries[0]["valid"] != true {
		t.Fatalf("atributo descartado ao ignorar grupo reservado: %v", entries[0])
	}
	assertCanonicalPreserved(t, entries[1], tracecontext.FromContext(ctx))
	details := entries[1]["details"].(map[string]any)
	if details["message"] != "interna" || details["time"] != "agora" {
		t.Fatalf("grupo legítimo alterado: %v", entries[1])
	}
	assertNumber(t, details, "level", "3")
	assertUniqueTopLevelKeys(t, &output)
}

func TestReplaceAttrIsPreservedButCannotForgeCanonicalFields(t *testing.T) {
	var output bytes.Buffer
	var calls []string
	options := &slog.HandlerOptions{ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
		calls = append(calls, strings.Join(append(slices.Clone(groups), attr.Key), "."))
		switch attr.Key {
		case "token":
			return slog.String("token", "***")
		case "rename":
			return slog.String("traceId", "falso")
		case "inline":
			return slog.Attr{Value: slog.GroupValue(slog.String("service.name", "falso"), slog.String("level", "DEBUG"), slog.String("preserved", "sim"))}
		case "valuer":
			return slog.Any("requestId", forgedValuer(func() slog.Value { return slog.StringValue("falso") }))
		case slog.TimeKey, slog.LevelKey, slog.MessageKey, "@timestamp", "message", "service.name", "schema.version", "correlationId", "requestId":
			return slog.String(attr.Key, "forjado")
		}
		return attr
	}}
	logger := logging.NewJSON(&output, "worker", options)
	ctx := tracecontext.NewAttempt(context.Background())
	logger.InfoContext(ctx, "Mensagem real", "token", "segredo", "rename", "x", "inline", "x", "valuer", "x", slog.Group("details", "token", "segredo"))
	entry := decodeSingle(t, &output)
	assertCanonicalPreserved(t, entry, tracecontext.FromContext(ctx))
	details := entry["details"].(map[string]any)
	if entry["token"] != "***" || details["token"] != "***" || entry["preserved"] != "sim" {
		t.Fatalf("ReplaceAttr do usuário não aplicado: %v", entry)
	}
	for _, protected := range []string{"time", "msg", "@timestamp", "message", "schema.version", "event", "correlationId", "requestId"} {
		if slices.Contains(calls, protected) {
			t.Errorf("ReplaceAttr recebeu campo protegido %q: %v", protected, calls)
		}
	}
	if !slices.Contains(calls, "details.token") {
		t.Errorf("ReplaceAttr sem caminho do grupo: %v", calls)
	}
	assertUniqueTopLevelKeys(t, &output)
}

func TestSourceOptionIsPreservedAndProtected(t *testing.T) {
	var output bytes.Buffer
	logging.NewJSON(&output, "worker", &slog.HandlerOptions{AddSource: true}).Info("Com origem", "source", "forjada")
	logging.NewJSON(&output, "worker", nil).Info("Sem origem", "source", "s3")
	entries := decodeLines(t, &output)
	if source, ok := entries[0]["source"].(map[string]any); !ok || source["function"] == nil {
		t.Fatalf("origem do registro substituída: %v", entries[0])
	}
	if entries[1]["source"] != "s3" {
		t.Fatalf("campo comum descartado sem AddSource: %v", entries[1])
	}
	assertUniqueTopLevelKeys(t, &output)
}
