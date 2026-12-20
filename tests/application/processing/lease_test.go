package processing_test

import (
	"context"
	"errors"
	"github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
	"testing"
	"time"
)

func TestRootCancellationLeavesDeliveryUnsettled(t *testing.T) {
	s := fixture()
	started := make(chan struct{})
	s.processFn = func(ctx context.Context) error { close(started); <-ctx.Done(); return ctx.Err() }
	ctx, cancel := context.WithCancel(deadline(t))
	defer cancel()
	done := make(chan processing.Outcome, 1)
	h := handler(t, s)
	go func() { out, _ := h.Handle(ctx, request()); done <- out }()
	select {
	case <-started:
		cancel()
	case <-ctx.Done():
		t.Fatal("processador não iniciou")
	}
	select {
	case out := <-done:
		if out.Accepted {
			t.Fatal("cancelamento autorizou ACK")
		}
	case <-time.After(time.Second):
		t.Fatal("cancelamento não encerrou handler")
	}
	if len(s.reports) != 0 || s.stores != 0 {
		t.Fatal("cancelamento publicou falha ou ZIP")
	}
}

func TestRenewalFailureCancelsProcessingAndDoesNotRecordFailure(t *testing.T) {
	for _, kind := range []string{"indisponível", "prazo inválido"} {
		t.Run(kind, func(t *testing.T) {
			s := fixture()
			started := make(chan struct{})
			stopped := make(chan struct{})
			s.processFn = func(ctx context.Context) error { close(started); <-ctx.Done(); close(stopped); return ctx.Err() }
			s.renewFn = func(ctx context.Context) (time.Time, error) {
				select {
				case <-started:
				case <-ctx.Done():
					return time.Time{}, ctx.Err()
				}
				if kind == "indisponível" {
					return time.Time{}, errors.New("renovação incerta")
				}
				return time.Now().Add(-time.Second), nil
			}
			out, err := handler(t, s).Handle(deadline(t), request())
			if out.Accepted || !errors.Is(err, processing.ErrLeaseLost) {
				t.Fatalf("lease perdido: %+v %v", out, err)
			}
			select {
			case <-stopped:
			default:
				t.Fatal("handler terminou antes de encerrar processador")
			}
			if s.stores != 0 || len(s.reports) != 0 {
				t.Fatal("lease perdido autorizou efeito posterior")
			}
		})
	}
}

func TestRenewalKeepsLongProcessingAuthorized(t *testing.T) {
	s := fixture()
	renewed := make(chan struct{})
	s.renewFn = func(context.Context) (time.Time, error) {
		select {
		case <-renewed:
		default:
			close(renewed)
		}
		return time.Now().Add(5 * time.Second), nil
	}
	s.processFn = func(ctx context.Context) error {
		select {
		case <-renewed:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	out, err := handler(t, s).Handle(deadline(t), request())
	if err != nil || !out.Accepted {
		t.Fatalf("renovação válida: %+v %v", out, err)
	}
	assertWork(t, s, 1)
	s.mu.Lock()
	before := s.renewals
	s.mu.Unlock()
	time.Sleep(2 * config().RenewInterval)
	s.mu.Lock()
	after := s.renewals
	s.mu.Unlock()
	if before != after {
		t.Fatal("renovador permaneceu ativo após Handle")
	}
}
