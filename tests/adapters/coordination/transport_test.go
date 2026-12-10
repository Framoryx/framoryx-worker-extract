package coordination_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

type contextKey string

func blockingServer(t *testing.T) (*stubServer, chan bool) {
	t.Helper()
	started := make(chan bool, 1)
	release := make(chan bool)
	stub := newStubServer(t, func(_ http.ResponseWriter, r *http.Request) {
		started <- true
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	t.Cleanup(func() { close(release) })
	return stub, started
}

func TestCancellationIsPropagatedAndUncertain(t *testing.T) {
	stub, started := blockingServer(t)
	client := newClient(t, stub.server.URL)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()

	err := client.Complete(ctx, sampleResult())

	assertCallError(t, err, 0, true)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancelamento não preservado: %v", err)
	}
}

func TestRequestTimeoutIsApplied(t *testing.T) {
	stub, _ := blockingServer(t)
	client := newClientWith(t, coordination.Config{BaseURL: stub.server.URL, RequestTimeout: 50 * time.Millisecond})

	_, err := client.Renew(context.Background(), currentAttempt())

	assertCallError(t, err, 0, true)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout não preservado: %v", err)
	}
	if len(stub.captured()) != 1 {
		t.Errorf("chamada repetida após timeout: %d", len(stub.captured()))
	}
}

func TestContextDeadlineAndValuesReachTransport(t *testing.T) {
	key := contextKey("chave")
	callerDeadline := time.Now().Add(time.Second)
	var observedDeadline time.Time
	var observedValue any
	client := fakeClient(t, func(request *http.Request) (*http.Response, error) {
		observedDeadline, _ = request.Context().Deadline()
		observedValue = request.Context().Value(key)
		return fakeResponse(request, http.StatusOK, "application/json", newTrackingBody(renewJSON, nil)), nil
	}, coordination.Config{RequestTimeout: time.Hour})
	ctx, cancel := context.WithDeadline(context.WithValue(context.Background(), key, "valor"), callerDeadline)
	defer cancel()

	if _, err := client.Renew(ctx, currentAttempt()); err != nil {
		t.Fatal(err)
	}
	if !observedDeadline.Equal(callerDeadline) {
		t.Errorf("prazo do chamador não preservado: %v, esperado %v", observedDeadline, callerDeadline)
	}
	if observedValue != "valor" {
		t.Errorf("valor do contexto não propagado: %v", observedValue)
	}
}

func TestRequestTimeoutAppliesWithoutCallerDeadline(t *testing.T) {
	var hasDeadline bool
	client := fakeClient(t, func(request *http.Request) (*http.Response, error) {
		_, hasDeadline = request.Context().Deadline()
		return fakeResponse(request, http.StatusOK, "application/json", newTrackingBody(renewJSON, nil)), nil
	}, coordination.Config{})

	if _, err := client.Renew(context.Background(), currentAttempt()); err != nil {
		t.Fatal(err)
	}
	if !hasDeadline {
		t.Error("timeout configurado não aplicado ao contexto da requisição")
	}
}

func TestTransportFailureIsUncertainAndNotRetried(t *testing.T) {
	var calls atomic.Int64
	refused := errors.New("conexão recusada")
	client := fakeClient(t, func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, refused
	}, coordination.Config{})

	err := client.Complete(context.Background(), sampleResult())

	assertCallError(t, err, 0, true)
	if !errors.Is(err, refused) || errors.Is(err, coordination.ErrRejected) || errors.Is(err, application.ErrAttemptObsolete) {
		t.Errorf("falha de transporte classificada incorretamente: %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("chamada repetida automaticamente: %d", calls.Load())
	}
}

func TestServerErrorIsNotRetried(t *testing.T) {
	stub, client := stubClient(t, problemReply(http.StatusServiceUnavailable, "coordination_unavailable"))

	err := client.Complete(context.Background(), sampleResult())

	assertCallError(t, err, http.StatusServiceUnavailable, true)
	if len(stub.captured()) != 1 {
		t.Errorf("chamada repetida automaticamente: %d", len(stub.captured()))
	}
}

func TestResponseBodyIsAlwaysClosed(t *testing.T) {
	cases := []responseCase{
		{name: "sucesso", contentType: "application/json", body: renewJSON},
		{name: "resposta inválida", contentType: "application/json", body: renewJSON + "{}"},
		{name: "conflito", contentType: "application/problem+json", body: problemJSON(http.StatusConflict, "attempt_obsolete", "d")},
		{name: "indisponível", contentType: "application/problem+json", body: problemJSON(http.StatusServiceUnavailable, "coordination_unavailable", "d")},
		{name: "acima do limite", contentType: "application/json", body: renewJSON + "                                                                "},
	}
	statuses := map[string]int{"conflito": http.StatusConflict, "indisponível": http.StatusServiceUnavailable}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := newTrackingBody(tc.body, nil)
			status := http.StatusOK
			if value, ok := statuses[tc.name]; ok {
				status = value
			}
			client := fakeClient(t, func(request *http.Request) (*http.Response, error) {
				return fakeResponse(request, status, tc.contentType, body), nil
			}, coordination.Config{MaxResponseBytes: int64(len(renewJSON) + 8)})

			_, _ = client.Renew(context.Background(), currentAttempt())

			if !body.closed.Load() {
				t.Error("corpo da resposta não foi fechado")
			}
		})
	}
}

func TestTruncatedResponseIsUncertain(t *testing.T) {
	body := newTrackingBody(renewJSON[:20], io.ErrUnexpectedEOF)
	client := fakeClient(t, func(request *http.Request) (*http.Response, error) {
		return fakeResponse(request, http.StatusOK, "application/json", body), nil
	}, coordination.Config{})

	_, err := client.Renew(context.Background(), currentAttempt())

	assertCallError(t, err, 0, true)
	if !errors.Is(err, io.ErrUnexpectedEOF) || !body.closed.Load() {
		t.Errorf("truncamento não preservado ou corpo aberto: %v", err)
	}
}

func TestResponseSizeLimitIsExact(t *testing.T) {
	limit := int64(len(renewJSON))
	t.Run("no limite", func(t *testing.T) {
		stub := newStubServer(t, replying(jsonReply(renewJSON)))
		client := newClientWith(t, coordination.Config{BaseURL: stub.server.URL, MaxResponseBytes: limit})
		if _, err := client.Renew(context.Background(), currentAttempt()); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("um byte acima sem Content-Length", func(t *testing.T) {
		client := fakeClient(t, func(request *http.Request) (*http.Response, error) {
			return fakeResponse(request, http.StatusOK, "application/json", newTrackingBody(renewJSON+" ", nil)), nil
		}, coordination.Config{MaxResponseBytes: limit})
		_, err := client.Renew(context.Background(), currentAttempt())
		assertInvalidResponse(t, err)
		if !errors.Is(err, coordination.ErrResponseTooLarge) {
			t.Errorf("limite não reconhecido: %v", err)
		}
	})
	t.Run("Content-Length acima sem ler o corpo", func(t *testing.T) {
		unreadable := newTrackingBody("", errors.New("corpo não deveria ser lido"))
		client := fakeClient(t, func(request *http.Request) (*http.Response, error) {
			response := fakeResponse(request, http.StatusOK, "application/json", unreadable)
			response.ContentLength = limit + 1
			response.Header.Set("Content-Length", strconv.FormatInt(limit+1, 10))
			return response, nil
		}, coordination.Config{MaxResponseBytes: limit})
		_, err := client.Renew(context.Background(), currentAttempt())
		if !errors.Is(err, coordination.ErrResponseTooLarge) || !unreadable.closed.Load() {
			t.Errorf("Content-Length acima do limite não tratado: %v", err)
		}
	})
	t.Run("problema acima do limite perde o código", func(t *testing.T) {
		client := fakeClient(t, func(request *http.Request) (*http.Response, error) {
			body := newTrackingBody(problemJSON(http.StatusConflict, "attempt_obsolete", "detalhe longo demais"), nil)
			return fakeResponse(request, http.StatusConflict, "application/problem+json", body), nil
		}, coordination.Config{MaxResponseBytes: 16})
		_, err := client.Renew(context.Background(), currentAttempt())
		callErr := assertCallError(t, err, http.StatusConflict, false)
		if callErr.Code != "" || errors.Is(err, application.ErrAttemptObsolete) {
			t.Errorf("código lido de problema truncado: %v", err)
		}
	})
}

func TestNilContextIsRejectedWithoutCall(t *testing.T) {
	stub, client := stubClient(t, jsonReply(renewJSON))
	var missing context.Context

	_, err := client.Renew(missing, currentAttempt())

	if !errors.Is(err, coordination.ErrInvalidInput) || len(stub.captured()) != 0 {
		t.Fatalf("contexto ausente aceito: %v", err)
	}
}

func TestInvalidInputDoesNotCallService(t *testing.T) {
	invalidResult := sampleResult()
	invalidResult.FrameCount = 0
	invalidUTF8 := sampleResult()
	invalidUTF8.Archive.Key = "chave-\xff"
	cases := []invalidInputCase{
		{name: "aquisição com job em branco", call: func(ctx context.Context, c *coordination.Client) error {
			_, err := c.Acquire(ctx, application.ExecutionRequest{JobID: " \t", AcquisitionKey: acquisitionKey})
			return err
		}},
		{name: "aquisição sem chave", call: func(ctx context.Context, c *coordination.Client) error {
			_, err := c.Acquire(ctx, application.ExecutionRequest{JobID: jobID})
			return err
		}},
		{name: "aquisição com UTF-8 inválido", call: func(ctx context.Context, c *coordination.Client) error {
			_, err := c.Acquire(ctx, application.ExecutionRequest{JobID: "job-\xff", AcquisitionKey: acquisitionKey})
			return err
		}},
		{name: "conclusão com resultado inválido", call: func(ctx context.Context, c *coordination.Client) error {
			return c.Complete(ctx, invalidResult)
		}},
		{name: "conclusão com UTF-8 inválido", call: func(ctx context.Context, c *coordination.Client) error {
			return c.Complete(ctx, invalidUTF8)
		}},
		{name: "consulta sem job", call: func(ctx context.Context, c *coordination.Client) error {
			_, err := c.Lookup(ctx, "")
			return err
		}},
		{name: "renovação sem tentativa", call: func(ctx context.Context, c *coordination.Client) error {
			_, err := c.Renew(ctx, coordination.AttemptIdentity{JobID: jobID, AttemptID: "  "})
			return err
		}},
		{name: "falha sem código", call: func(ctx context.Context, c *coordination.Client) error {
			report := failureReport()
			report.Code = " "
			_, err := c.Fail(ctx, report)
			return err
		}},
		{name: "falha sem mensagem", call: func(ctx context.Context, c *coordination.Client) error {
			report := failureReport()
			report.Message = ""
			_, err := c.Fail(ctx, report)
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub, client := stubClient(t, jsonReply("{}"))

			err := tc.call(context.Background(), client)

			if !errors.Is(err, coordination.ErrInvalidInput) {
				t.Errorf("entrada inválida não rejeitada localmente: %v", err)
			}
			if len(stub.captured()) != 0 {
				t.Errorf("serviço chamado com entrada inválida")
			}
		})
	}
	t.Run("identificadores preservam erro do domínio", func(t *testing.T) {
		_, client := stubClient(t, jsonReply("{}"))
		_, err := client.Lookup(context.Background(), " ")
		if !errors.Is(err, domain.ErrInvalidID) {
			t.Errorf("erro de domínio ausente: %v", err)
		}
	})
}
