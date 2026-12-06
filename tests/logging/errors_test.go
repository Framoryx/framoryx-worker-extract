package logging_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
	"github.com/go-logr/logr"
)

func (e opaqueError) Error() string {
	return fmt.Sprintf("código interno %d", e.code)
}

type nilReceiverError int

func (e nilReceiverError) Error() string {
	return fmt.Sprintf("código %d", int(e))
}

func TestErrorAttributesAreNormalizedToException(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil)
	cause := errors.New("arquivo indisponível")
	wrapped := fmt.Errorf("processar vídeo: %w", cause)
	logger.Warn("Aviso com erro", "error", wrapped)
	logger.Error("Falha com exceção", "exception", cause)
	logger.Error("Falha com helper", logging.Error(opaqueError{code: 7}))
	entries := decodeLines(t, &output)
	levels := []string{"WARN", "ERROR", "ERROR"}
	kinds := []string{"*fmt.wrapError", "*errors.errorString", "logging_test.opaqueError"}
	messages := []string{"processar vídeo: arquivo indisponível", "arquivo indisponível", "código interno 7"}
	if len(entries) != len(levels) {
		t.Fatalf("esperadas %d linhas, obtidas %d", len(levels), len(entries))
	}
	for index, entry := range entries {
		if entry["level"] != levels[index] || entry["exception.type"] != kinds[index] || entry["exception.message"] != messages[index] {
			t.Errorf("registro %d com exceção incorreta: %v", index, entry)
		}
		assertAbsent(t, entry, "error", "exception", "stack_trace")
	}
	assertUniqueTopLevelKeys(t, &output)
}

func TestErrorNormalizationKeepsOneExceptionPerLevel(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil)
	first := errors.New("primeira falha")
	second := errors.New("segunda falha")
	logger.With(logging.Error(first)).Error("Duas falhas", slog.Any("exception", second))
	logger.Error("Grupo com erro", slog.Group("details", "error", second, "attempt", 2))
	logger.WithGroup("job").Error("Erro em grupo", "error", first)
	entries := decodeLines(t, &output)
	if entries[0]["exception.message"] != "primeira falha" || entries[0]["exception"] != "segunda falha" {
		t.Fatalf("exceção duplicada ou perdida: %v", entries[0])
	}
	details := entries[1]["details"].(map[string]any)
	if details["exception.message"] != "segunda falha" || details["exception.type"] != "*errors.errorString" || entries[1]["exception.type"] != nil {
		t.Fatalf("erro em grupo não normalizado no próprio nível: %v", entries[1])
	}
	assertNumber(t, details, "attempt", "2")
	job := entries[2]["job"].(map[string]any)
	if job["exception.message"] != "primeira falha" || entries[2]["exception.message"] != nil {
		t.Fatalf("erro em grupo de logger não normalizado: %v", entries[2])
	}
	assertUniqueTopLevelKeys(t, &output)
}

func TestErrorKeysWithoutErrorValuesKeepScalarTypes(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil)
	var missing *nilReceiverError
	logger.Info("Sem erro", logging.Error(nil), "error", 3, "exception", "texto")
	logger.Error("Erro com ponteiro nulo", "error", error(missing))
	entries := decodeLines(t, &output)
	assertNumber(t, entries[0], "error", "3")
	if entries[0]["exception"] != "texto" {
		t.Fatalf("valor escalar alterado: %v", entries[0])
	}
	assertAbsent(t, entries[0], "exception.type", "exception.message", "")
	if entries[1]["exception.type"] != "*logging_test.nilReceiverError" || entries[1]["exception.message"] != "<nil>" {
		t.Fatalf("erro com ponteiro nulo não serializado: %v", entries[1])
	}
}

type panicError int

func (e panicError) Error() string {
	panic("detalhe interno que não deve sair no log")
}

func TestErrorDescriptionPanicDoesNotBreakLogging(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil)
	logger.Error("Falha controlada", logging.Error(panicError(1)))
	entry := decodeSingle(t, &output)
	if entry["exception.message"] != "Não foi possível obter a descrição do erro." || entry["exception.type"] != "logging_test.panicError" {
		t.Fatalf("falha na descrição do erro não foi contida: %v", entry)
	}
}

func TestSDKDiagnosticBridgeUsesCanonicalSchemaAndExceptionFields(t *testing.T) {
	var output bytes.Buffer
	logger := logging.NewJSON(&output, "worker", nil)
	diagnostic := logr.FromSlogHandler(logger.Handler())
	diagnostic.Error(errors.New("falha do exportador"), "Falha de diagnóstico", "component", "telemetry")
	entry := decodeSingle(t, &output)
	if entry["service.name"] != "worker" || entry["level"] != "ERROR" || entry["event"] != logging.DefaultEvent || entry["exception.message"] != "falha do exportador" {
		t.Fatalf("bridge do SDK fora do schema: %v", entry)
	}
	assertAbsent(t, entry, "err", "error", "exception", "service", "msg", "time")
	assertUniqueTopLevelKeys(t, &output)
}
