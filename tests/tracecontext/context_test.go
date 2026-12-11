package tracecontext_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

func TestAttemptsAndPropagation(t *testing.T) {
	ctx := tracecontext.NewAttempt(context.Background())
	first := tracecontext.FromContext(ctx)
	if !tracecontext.ValidID(first.CorrelationID) || !tracecontext.ValidID(first.RequestID) || first.CorrelationID == first.RequestID {
		t.Fatalf("identificadores inválidos: %+v", first)
	}
	carrier := propagation.MapCarrier{}
	tracecontext.InjectMessage(ctx, carrier)
	carrier["x-request-id"] = first.RequestID
	secondCtx := tracecontext.NewAttempt(tracecontext.ExtractMessage(ctx, carrier, true))
	second := tracecontext.FromContext(secondCtx)
	if first.CorrelationID != second.CorrelationID || first.RequestID == second.RequestID {
		t.Fatalf("tentativas sem isolamento: %+v %+v", first, second)
	}
	if tracecontext.FromContext(ctx) != first {
		t.Fatal("contexto pai foi modificado")
	}
	untrusted := tracecontext.FromContext(tracecontext.NewAttempt(tracecontext.ExtractMessage(ctx, carrier, false)))
	if untrusted.CorrelationID == first.CorrelationID {
		t.Fatal("origem não confiável preservada")
	}
	tracecontext.InjectMessage(ctx, nil)
	if tracecontext.FromContext(tracecontext.ExtractMessage(ctx, nil, true)).CorrelationID != "" {
		t.Fatal("contexto anterior vazou sem mensagem")
	}
}

func TestInvalidAndDuplicateIdentifiers(t *testing.T) {
	for _, id := range []string{"", "inválido", strings.Repeat("a", 100), "dc9d13c3-81d0-4e24-8d80-339a995a1fa7\r\n", "DC9D13C3-81D0-4E24-8D80-339A995A1FA7", "00000000-0000-0000-0000-000000000000", "dc9d13c3-81d0-1e24-8d80-339a995a1fa7"} {
		if tracecontext.ValidID(id) {
			t.Fatalf("ID inválido aceito: %q", id)
		}
	}
	header := http.Header{}
	header.Add(tracecontext.CorrelationHeader, "dc9d13c3-81d0-4e24-8d80-339a995a1fa7")
	header.Add(tracecontext.CorrelationHeader, "dc9d13c3-81d0-4e24-8d80-339a995a1fa7")
	ctx := tracecontext.ExtractMessage(context.Background(), propagation.HeaderCarrier(header), true)
	if tracecontext.FromContext(ctx).CorrelationID != "" {
		t.Fatal("IDs duplicados aceitos")
	}
	for _, carrier := range []propagation.MapCarrier{{tracecontext.CorrelationHeader: "quebra\nlinha"}, {"traceparent": "inválido"}} {
		ctx := tracecontext.NewAttempt(tracecontext.ExtractMessage(context.Background(), carrier, true))
		if !tracecontext.ValidID(tracecontext.FromContext(ctx).CorrelationID) || trace.SpanContextFromContext(ctx).IsValid() {
			t.Fatal("contexto inválido não tratado")
		}
	}
}

func TestTrustedMessagePreservesOpaqueJourneyIdentifiers(t *testing.T) {
	incoming := propagation.MapCarrier{
		"x-correlation-id": "  fluxo-á/42  ",
		"x-journal-id":     "Diário+1",
		"x-session-id":     "sessão:🚲",
		"x-request-id":     "id-recebido",
		"baggage":          "unrelated=metadata",
	}
	ctx := tracecontext.NewAttempt(tracecontext.ExtractMessage(context.Background(), incoming, true))
	ids := tracecontext.FromContext(ctx)
	if ids.CorrelationID != incoming["x-correlation-id"] || ids.JournalID != incoming["x-journal-id"] ||
		ids.SessionID != incoming["x-session-id"] || !tracecontext.ValidID(ids.RequestID) {
		t.Fatalf("contexto da jornada divergente: %+v", ids)
	}
	outgoing := propagation.MapCarrier{}
	tracecontext.InjectMessage(ctx, outgoing)
	if len(outgoing) != 3 || outgoing["x-correlation-id"] != ids.CorrelationID ||
		outgoing["x-journal-id"] != ids.JournalID || outgoing["x-session-id"] != ids.SessionID {
		t.Fatalf("headers de saída inesperados: %v", outgoing)
	}
	for _, trusted := range []bool{false, true} {
		next := tracecontext.NewAttempt(tracecontext.ExtractMessage(ctx, nil, trusted))
		absent := tracecontext.FromContext(next)
		if !tracecontext.ValidID(absent.CorrelationID) || ids.RequestID == absent.RequestID ||
			absent.JournalID != "" || absent.SessionID != "" {
			t.Fatal("contexto da operação anterior vazou")
		}
	}
	untrusted := tracecontext.FromContext(tracecontext.ExtractMessage(ctx, incoming, false))
	if untrusted != (tracecontext.Identifiers{}) {
		t.Fatalf("origem não confiável preservou o contexto customizado: %+v", untrusted)
	}
}

func TestMalformedOptionalIdentifiersDoNotDiscardValidSiblings(t *testing.T) {
	for _, invalid := range []string{"", "\u00a0\u202f", "identificador\x00", "\u0085texto", string([]byte{0xff})} {
		carrier := propagation.MapCarrier{"x-correlation-id": invalid, "x-journal-id": "válido", "x-session-id": invalid}
		ctx := tracecontext.NewAttempt(tracecontext.ExtractMessage(context.Background(), carrier, true))
		ids := tracecontext.FromContext(ctx)
		if !tracecontext.ValidID(ids.CorrelationID) || ids.JournalID != "válido" || ids.SessionID != "" {
			t.Errorf("tratamento incorreto de valor inválido %q", invalid)
		}
		outgoing := propagation.MapCarrier{}
		tracecontext.InjectMessage(ctx, outgoing)
		if _, found := outgoing["x-session-id"]; found {
			t.Fatal("sessionId inválido foi propagado")
		}
	}
}

func TestRepeatedHeadersAndParentTraceAreIgnoredIndependently(t *testing.T) {
	header := http.Header{}
	for range 2 {
		header.Add("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
		header.Add("x-journal-id", "duplicado")
	}
	header.Set("x-session-id", "sessão")
	ctx := tracecontext.ExtractMessage(context.Background(), propagation.HeaderCarrier(header), true)
	ids := tracecontext.FromContext(ctx)
	if trace.SpanContextFromContext(ctx).IsValid() || ids.JournalID != "" || ids.SessionID != "sessão" {
		t.Fatal("contexto ambíguo aceito ou valor válido descartado")
	}
}
