package processing_test

import (
	"context"
	"errors"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
	"reflect"
	"testing"
	"time"
)

func handler(t *testing.T, s *scenario) *processing.Handler {
	t.Helper()
	h, e := processing.New(config(), s, s, s, s)
	if e != nil {
		t.Fatal(e)
	}
	return h
}
func deadline(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	return ctx
}
func assertWork(t *testing.T, s *scenario, expected int) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opens != expected || s.processes != expected || s.stores != expected {
		t.Fatalf("operações abrir/processar/gravar: %d/%d/%d, esperado %d", s.opens, s.processes, s.stores, expected)
	}
}

func TestConfigRequiresExplicitPositiveBudgets(t *testing.T) {
	changes := map[string]func(*processing.Config){"processamento": func(c *processing.Config) { c.ProcessingTimeout = 0 }, "renovação": func(c *processing.Config) { c.RenewInterval = -time.Second }, "margem": func(c *processing.Config) { c.LeaseSafetyMargin = 0 }, "reconciliação": func(c *processing.Config) { c.ReconciliationTimeout = 0 }, "repetição": func(c *processing.Config) { c.RetryInterval = 0 }}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			s := fixture()
			c := config()
			change(&c)
			_, err := processing.New(c, s, s, s, s)
			if !errors.Is(err, processing.ErrInvalidConfig) {
				t.Fatalf("erro configuração: %v", err)
			}
		})
	}
	s := fixture()
	if _, err := processing.New(config(), nil, s, s, s); err == nil {
		t.Fatal("coordenador ausente aceito")
	}
	if _, err := processing.New(config(), s, nil, s, s); err == nil {
		t.Fatal("origem ausente aceita")
	}
	if _, err := processing.New(config(), s, s, nil, s); err == nil {
		t.Fatal("processador ausente aceito")
	}
	if _, err := processing.New(config(), s, s, s, nil); err == nil {
		t.Fatal("storage ausente aceito")
	}
}

func TestExecutesOnceAndPreservesAcquisitionIdentity(t *testing.T) {
	s := fixture()
	out, err := handler(t, s).Handle(deadline(t), request())
	if err != nil || !out.Accepted || out.Result == nil || *out.Result != result() {
		t.Fatalf("desfecho: %+v %v", out, err)
	}
	assertWork(t, s, 1)
	if !reflect.DeepEqual(s.requests, []application.ExecutionRequest{request()}) {
		t.Fatalf("aquisições: %+v", s.requests)
	}
	if len(s.results) != 1 {
		t.Fatalf("confirmações: %d", len(s.results))
	}
}

func TestTerminalReservationDoesNotProcess(t *testing.T) {
	for _, kind := range []string{"completed", "failed"} {
		t.Run(kind, func(t *testing.T) {
			s := fixture()
			s.reservation = processing.Reservation{}
			if kind == "completed" {
				r := result()
				s.reservation.Assignment.Completed = &r
			} else {
				f := recordedFailure()
				s.reservation.Failure = &f
			}
			out, err := handler(t, s).Handle(deadline(t), request())
			if err != nil || !out.Accepted {
				t.Fatalf("desfecho terminal: %+v %v", out, err)
			}
			assertWork(t, s, 0)
			if len(s.results)+len(s.reports) != 0 {
				t.Fatal("desfecho já persistido foi escrito novamente")
			}
		})
	}
}

func TestUncertainCompletionNeverReprocessesArchive(t *testing.T) {
	for _, mode := range []string{"repetir", "consultar"} {
		t.Run(mode, func(t *testing.T) {
			s := fixture()
			uncertain := errors.New("resposta perdida")
			calls := 0
			s.completeFn = func(context.Context, domain.ExtractionResult) error {
				calls++
				if mode == "repetir" && calls > 1 {
					return nil
				}
				return uncertain
			}
			if mode == "consultar" {
				s.lookupFn = func(context.Context) (processing.Outcome, error) {
					r := result()
					return processing.Outcome{Accepted: true, Result: &r}, nil
				}
			}
			out, err := handler(t, s).Handle(deadline(t), request())
			if err != nil || !out.Accepted {
				t.Fatalf("reconciliação: %+v %v", out, err)
			}
			assertWork(t, s, 1)
			for _, r := range s.results {
				if r != result() {
					t.Fatalf("resultado alterado: %+v", r)
				}
			}
			if len(s.reports) > 0 {
				t.Fatal("confirmação incerta virou falha de processamento")
			}
		})
	}
}

func TestUnavailableCompletionDoesNotAuthorizeAcknowledgement(t *testing.T) {
	s := fixture()
	s.completeFn = func(context.Context, domain.ExtractionResult) error { return errors.New("indisponível") }
	out, err := handler(t, s).Handle(deadline(t), request())
	if err == nil || out.Accepted {
		t.Fatalf("confirmação indisponível: %+v %v", out, err)
	}
	assertWork(t, s, 1)
	if len(s.reports) > 0 {
		t.Fatal("resultado publicado foi convertido em falha")
	}
}

func TestMalformedLookupDoesNotAuthorizeAcknowledgement(t *testing.T) {
	for _, kind := range []string{"vazio", "job diferente", "falha sem data", "contraditório"} {
		t.Run(kind, func(t *testing.T) {
			s := fixture()
			s.completeFn = func(context.Context, domain.ExtractionResult) error { return errors.New("incerto") }
			s.lookupFn = func(context.Context) (processing.Outcome, error) {
				out := processing.Outcome{Accepted: true}
				switch kind {
				case "job diferente":
					r := result()
					r.JobID = "outro"
					out.Result = &r
				case "falha sem data":
					f := recordedFailure()
					f.RecordedAt = time.Time{}
					out.Failure = &f
				case "contraditório":
					r := result()
					f := recordedFailure()
					out.Result = &r
					out.Failure = &f
				}
				return out, nil
			}
			out, _ := handler(t, s).Handle(deadline(t), request())
			if out.Accepted {
				t.Fatalf("consulta inválida autorizou ACK: %+v", out)
			}
			assertWork(t, s, 1)
		})
	}
}

func TestProcessingFailureIsRecordedWithoutLeakingCause(t *testing.T) {
	s := fixture()
	s.processFn = func(context.Context) error { return errors.New("credencial privada") }
	out, err := handler(t, s).Handle(deadline(t), request())
	if !out.Accepted || out.Failure == nil {
		t.Fatalf("falha não confirmada: %+v %v", out, err)
	}
	if len(s.reports) == 0 || s.reports[0].Code != "execution_failed" || s.reports[0].Message == "credencial privada" {
		t.Fatalf("relato: %+v", s.reports)
	}
	if s.stores != 0 || len(s.results) != 0 {
		t.Fatal("falha de processamento produziu arquivo ou conclusão")
	}
}

func TestFailureReportRetriesSameIdentity(t *testing.T) {
	s := fixture()
	s.processFn = func(context.Context) error { return errors.New("falha técnica") }
	calls := 0
	s.failFn = func(ctx context.Context, f processing.Failure) (processing.Failure, error) {
		calls++
		if calls == 1 {
			return processing.Failure{}, errors.New("resposta perdida")
		}
		f.RecordedAt = time.Now()
		return f, nil
	}
	out, _ := handler(t, s).Handle(deadline(t), request())
	if !out.Accepted || len(s.reports) < 2 {
		t.Fatalf("falha não reconciliada: %+v, relatos %d", out, len(s.reports))
	}
	for _, f := range s.reports {
		if f != s.reports[0] {
			t.Fatalf("relato alterado: %+v", s.reports)
		}
	}
	if s.processes != 1 {
		t.Fatal("processamento repetido")
	}
}

func TestInvalidReservationNeverStartsWork(t *testing.T) {
	changes := map[string]func(*scenario){"lease ausente": func(s *scenario) { s.reservation.LeaseExpiresAt = time.Time{} }, "lease expirado": func(s *scenario) { s.reservation.LeaseExpiresAt = time.Now().Add(-time.Second) }, "job diferente": func(s *scenario) { s.reservation.Assignment.Job.ID = "outro" }, "destino original": func(s *scenario) { s.reservation.Assignment.Destination = s.reservation.Assignment.Job.Source.Object }, "falha sem data": func(s *scenario) {
		f := recordedFailure()
		f.RecordedAt = time.Time{}
		s.reservation = processing.Reservation{Failure: &f}
	}}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			s := fixture()
			change(s)
			out, err := handler(t, s).Handle(deadline(t), request())
			if !errors.Is(err, processing.ErrInvalidReservation) || out.Accepted {
				t.Fatalf("reserva inválida: %+v %v", out, err)
			}
			assertWork(t, s, 0)
			if len(s.reports) > 0 {
				t.Fatal("reserva inválida produziu relato")
			}
		})
	}
}

func TestAcquisitionFailureDoesNotStartWork(t *testing.T) {
	s := fixture()
	cause := errors.New("aquisição incerta")
	s.reserveErr = cause
	out, err := handler(t, s).Handle(deadline(t), request())
	if out.Accepted || !errors.Is(err, cause) {
		t.Fatalf("aquisição incerta: %+v %v", out, err)
	}
	assertWork(t, s, 0)
}

func TestCloseFailureAfterAcceptanceDoesNotRepeatWork(t *testing.T) {
	s := fixture()
	s.closeErr = errors.New("falha ao fechar origem")
	out, _ := handler(t, s).Handle(deadline(t), request())
	if !out.Accepted {
		t.Fatalf("desfecho durável perdido: %+v", out)
	}
	assertWork(t, s, 1)
	if len(s.results) != 1 || len(s.reports) != 0 {
		t.Fatal("limpeza alterou desfecho durável")
	}
}
