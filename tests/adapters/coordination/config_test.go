package coordination_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
)

func validConfig() coordination.Config {
	return coordination.Config{
		BaseURL:          "https://coordination.example",
		HTTPClient:       &http.Client{},
		RequestTimeout:   time.Second,
		MaxResponseBytes: 1024,
	}
}

func baseURL(value string) func(*coordination.Config) {
	return func(config *coordination.Config) {
		config.BaseURL = value
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	cases := []configCase{
		{name: "cliente HTTP ausente", mutate: func(config *coordination.Config) { config.HTTPClient = nil }},
		{name: "timeout zero", mutate: func(config *coordination.Config) { config.RequestTimeout = 0 }},
		{name: "timeout negativo", mutate: func(config *coordination.Config) { config.RequestTimeout = -time.Second }},
		{name: "limite zero", mutate: func(config *coordination.Config) { config.MaxResponseBytes = 0 }},
		{name: "limite negativo", mutate: func(config *coordination.Config) { config.MaxResponseBytes = -1 }},
		{name: "URL vazia", mutate: baseURL("")},
		{name: "URL relativa", mutate: baseURL("/coordination")},
		{name: "esquema não suportado", mutate: baseURL("ftp://127.0.0.1")},
		{name: "http fora de loopback", mutate: baseURL("http://coordination.example")},
		{name: "http em localhost por nome", mutate: baseURL("http://localhost:8080")},
		{name: "http em IP privado", mutate: baseURL("http://10.0.0.1:8080")},
		{name: "userinfo", mutate: baseURL("https://usuario-sensivel@coordination.example")},
		{name: "query", mutate: baseURL("https://coordination.example/?parametro=sensivel")},
		{name: "query vazia", mutate: baseURL("https://coordination.example/?")},
		{name: "fragmento", mutate: baseURL("https://coordination.example/#sensivel")},
		{name: "segmento pai", mutate: baseURL("https://coordination.example/media/../admin")},
		{name: "segmento atual", mutate: baseURL("https://coordination.example/./media")},
		{name: "caminho codificado", mutate: baseURL("https://coordination.example/a%2Fb")},
		{name: "sem host", mutate: baseURL("https:///media")},
		{name: "porta sem host", mutate: baseURL("https://:443")},
		{name: "URL opaca", mutate: baseURL("https:coordination.example")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := validConfig()
			tc.mutate(&config)
			client, err := coordination.New(config)
			if client != nil || !errors.Is(err, coordination.ErrInvalidConfig) {
				t.Fatalf("configuração inválida aceita: %v, %v", client, err)
			}
			if strings.Contains(err.Error(), "sensivel") {
				t.Errorf("erro expõe valor da URL: %v", err)
			}
		})
	}
}

func TestNewAcceptsAllowedBaseURLs(t *testing.T) {
	for _, value := range []string{
		"https://coordination.example",
		"https://coordination.example:8443/media/",
		"http://127.0.0.1:8080",
		"http://127.0.0.2",
		"http://[::1]:8080",
	} {
		t.Run(value, func(t *testing.T) {
			config := validConfig()
			config.BaseURL = value
			if _, err := coordination.New(config); err != nil {
				t.Fatalf("URL permitida rejeitada: %v", err)
			}
		})
	}
}

func TestClientImplementsCoordinatorPort(t *testing.T) {
	var _ application.Coordinator = newClientWith(t, validConfig())
}

func TestNewPreservesProvidedClientAndDoesNotFollowRedirects(t *testing.T) {
	var calls atomic.Int64
	var providedRedirectCalls atomic.Int64
	provided := &http.Client{
		Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			calls.Add(1)
			response := fakeResponse(request, http.StatusTemporaryRedirect, "", newTrackingBody("", nil))
			response.Header.Set("Location", fakeBaseURL+"/elsewhere")
			return response, nil
		}),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			providedRedirectCalls.Add(1)
			return nil
		},
	}
	originalTransport := provided.Transport
	config := validConfig()
	config.BaseURL = fakeBaseURL
	config.HTTPClient = provided
	client := newClientWith(t, config)

	_, err := client.Renew(context.Background(), coordination.AttemptIdentity{JobID: jobID, AttemptID: attemptID})

	assertCallError(t, err, http.StatusTemporaryRedirect, true)
	if calls.Load() != 1 {
		t.Errorf("redirect seguido ou repetido: %d chamadas", calls.Load())
	}
	if providedRedirectCalls.Load() != 0 {
		t.Error("política de redirect do cliente fornecido foi usada")
	}
	if provided.CheckRedirect == nil || provided.Transport == nil {
		t.Fatal("cliente fornecido foi alterado")
	}
	if err := provided.CheckRedirect(nil, nil); err != nil || providedRedirectCalls.Load() != 1 {
		t.Error("política original do cliente fornecido foi substituída")
	}
	if _, ok := provided.Transport.(roundTripFunc); !ok || originalTransport == nil {
		t.Error("transporte do cliente fornecido foi substituído")
	}
}

func TestRedirectDoesNotReachTargetNorForwardCredentials(t *testing.T) {
	target := newStubServer(t, replying(jsonReply(renewJSON)))
	origin := newStubServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.server.URL+r.URL.Path, http.StatusTemporaryRedirect)
	})
	authenticated := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		request = request.Clone(request.Context())
		request.Header.Set("Authorization", "Bearer test-only")
		return http.DefaultTransport.RoundTrip(request)
	})}
	client := newClientWith(t, coordination.Config{BaseURL: origin.server.URL, HTTPClient: authenticated})

	_, err := client.Renew(context.Background(), coordination.AttemptIdentity{JobID: jobID, AttemptID: attemptID})

	assertCallError(t, err, http.StatusTemporaryRedirect, true)
	if got := origin.single(t).Header.Get("Authorization"); got != "Bearer test-only" {
		t.Errorf("transporte autenticado fornecido não foi usado: %q", got)
	}
	if requests := target.captured(); len(requests) != 0 {
		t.Fatalf("redirect alcançou outro destino %d vezes", len(requests))
	}
}
