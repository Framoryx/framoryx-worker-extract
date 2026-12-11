package dispatch_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/dispatch"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/trace"
)

func delivery(body string) dispatch.Delivery {
	return dispatch.Delivery{
		MessageID: "despacho-123", Type: "framoryx.extraction.requested.v1",
		ContentType: "application/json", ContentEncoding: "UTF-8", DeliveryMode: 2, Body: []byte(body),
	}
}

func TestDecodePublisherNotice(t *testing.T) {
	for _, version := range []string{"1", "1.0", "10e-1", "0.010E+2"} {
		t.Run(version, func(t *testing.T) {
			message := delivery(`{"schemaVersion":` + version + `,"jobId":" vídeo \ud83c\udfac "}`)
			message.MessageID = strings.Repeat("ç", 127) + " "
			want := dispatch.Notice{MessageID: message.MessageID, JobID: " vídeo 🎬 "}
			for range 2 {
				if got, err := dispatch.Decode(message); err != nil || got != want {
					t.Fatalf("despacho = %#v, erro = %v", got, err)
				}
			}
		})
	}
}

func TestRejectMalformedBody(t *testing.T) {
	for name, body := range map[string]string{
		"vazio": "", "ausente": `{}`, "lista": `[]`, "tipo real": `{"schemaVersion":"1","jobId":"a"}`,
		"zero": `{"schemaVersion":0,"jobId":"a"}`, "versão futura": `{"schemaVersion":2,"jobId":"a"}`,
		"sem arredondamento": `{"schemaVersion":1.00000000000000000001,"jobId":"a"}`,
		"expoente extremo":   `{"schemaVersion":1e99999999999999999999,"jobId":"a"}`,
		"job ausente":        `{"schemaVersion":1}`, "job nulo": `{"schemaVersion":1,"jobId":null}`,
		"job sobreposto":  `{"schemaVersion":1,"jobId":"primeiro","jobId":"segundo"}`,
		"versão dupla":    `{"schemaVersion":1,"schemaVersion":1,"jobId":"a"}`,
		"campo adicional": `{"schemaVersion":1,"jobId":"a","attemptId":"b"}`, "case": `{"schemaVersion":1,"JobID":"a"}`,
		"truncado": `{"schemaVersion":1,"jobId":`, "sem fim": `{"schemaVersion":1,"jobId":"a"`,
		"fora do objeto": `{"schemaVersion":1,"jobId":"a"} true`, "após vírgula": `{"jobId":"a",}`,
		"vazio Kotlin": `{"schemaVersion":1,"jobId":"\u001c\u00a0\u3000"}`,
		"surrogate":    `{"schemaVersion":1,"jobId":"\ud800"}`, "bytes inválidos": string([]byte{0xff}),
	} {
		t.Run(name, func(t *testing.T) { expectInvalid(t, delivery(body)) })
	}
}

func TestRejectInvalidProperties(t *testing.T) {
	for name, change := range map[string]func(*dispatch.Delivery){
		"identidade ausente": func(d *dispatch.Delivery) { d.MessageID = "" },
		"identidade branca":  func(d *dispatch.Delivery) { d.MessageID = "\u001d" },
		"identidade UTF-8":   func(d *dispatch.Delivery) { d.MessageID = string([]byte{0xff}) },
		"identidade extensa": func(d *dispatch.Delivery) { d.MessageID = strings.Repeat("ç", 128) },
		"tipo":               func(d *dispatch.Delivery) { d.Type = "outro" },
		"MIME":               func(d *dispatch.Delivery) { d.ContentType = "text/plain" },
		"codificação":        func(d *dispatch.Delivery) { d.ContentEncoding = "UTF-16" },
		"transitória":        func(d *dispatch.Delivery) { d.DeliveryMode = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			message := delivery(`{"schemaVersion":1,"jobId":"job-123"}`)
			change(&message)
			expectInvalid(t, message)
		})
	}
}

func expectInvalid(t *testing.T, message dispatch.Delivery) {
	t.Helper()
	notice, err := dispatch.Decode(message)
	if !errors.Is(err, dispatch.ErrInvalidDelivery) || notice != (dispatch.Notice{}) {
		t.Fatalf("esperava rejeição integral, obtive %#v, %v", notice, err)
	}
}

func TestExtractContextFromPublisher(t *testing.T) {
	headers := map[string]any{
		"traceparent": "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
		"tracestate":  "origem=midia", "x-correlation-id": "fluxo-medias", "x-journal-id": "jornal-1",
		"x-session-id": "sessao-1", "x-request-id": "externo",
	}
	ctx := dispatch.ExtractContext(context.Background(), headers, true)
	span := trace.SpanContextFromContext(ctx)
	ids := tracecontext.FromContext(ctx)
	if !span.IsRemote() || span.TraceState().String() != "origem=midia" || ids.RequestID != "" ||
		ids.CorrelationID != "fluxo-medias" || ids.JournalID != "jornal-1" || ids.SessionID != "sessao-1" {
		t.Fatalf("contexto inesperado: %v, %v", span, ids)
	}
	for _, isolated := range []context.Context{
		dispatch.ExtractContext(ctx, headers, false),
		dispatch.ExtractContext(ctx, map[string]any{"X-Correlation-Id": "acima", "x-session-id": 42}, true),
	} {
		if got := tracecontext.FromContext(isolated); got != (tracecontext.Identifiers{}) {
			t.Fatalf("contexto indevido preservado: %v", got)
		}
	}
}
