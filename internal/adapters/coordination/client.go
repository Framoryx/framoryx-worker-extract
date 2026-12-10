package coordination

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

const routePrefix = "/internal/v1/extraction-coordination/"

const (
	operationAcquire  = "acquire"
	operationLookup   = "lookup"
	operationRenew    = "renew"
	operationComplete = "complete"
	operationFail     = "fail"
)

var _ application.Coordinator = (*Client)(nil)

// New validates config and returns a client that never follows redirects nor retries calls.
// The provided http.Client is copied and left unchanged.
func New(config Config) (*Client, error) {
	if config.HTTPClient == nil {
		return nil, fmt.Errorf("%w: cliente HTTP ausente", ErrInvalidConfig)
	}
	if config.RequestTimeout <= 0 {
		return nil, fmt.Errorf("%w: timeout da requisição deve ser positivo", ErrInvalidConfig)
	}
	if config.MaxResponseBytes <= 0 {
		return nil, fmt.Errorf("%w: limite de resposta deve ser positivo", ErrInvalidConfig)
	}
	base, err := parseBaseURL(config.BaseURL)
	if err != nil {
		return nil, err
	}
	client := &Client{
		httpClient:       withoutRedirects(config.HTTPClient),
		endpoints:        endpointsFor(base),
		timeout:          config.RequestTimeout,
		maxResponseBytes: config.MaxResponseBytes,
		logger:           config.Logger,
		tracer:           config.Tracer,
	}
	if client.tracer == nil {
		client.tracer = tracenoop.NewTracerProvider().Tracer("")
	}
	if err := client.registerMetrics(config.Meter); err != nil {
		return nil, err
	}
	return client, nil
}

func withoutRedirects(provided *http.Client) *http.Client {
	isolated := *provided
	isolated.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &isolated
}

func parseBaseURL(raw string) (*url.URL, error) {
	if strings.ContainsAny(raw, "?#") {
		return nil, fmt.Errorf("%w: URL base não pode conter query ou fragmento", ErrInvalidConfig)
	}
	base, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: URL base malformada", ErrInvalidConfig)
	}
	if base.User != nil {
		return nil, fmt.Errorf("%w: URL base não pode conter credenciais", ErrInvalidConfig)
	}
	if base.Opaque != "" || base.Hostname() == "" || base.RawPath != "" || hasDotSegment(base.Path) {
		return nil, fmt.Errorf("%w: URL base deve ser absoluta e sem segmentos ambíguos", ErrInvalidConfig)
	}
	if !allowedScheme(base) {
		return nil, fmt.Errorf("%w: URL base exige https, ou http somente em endereço IP de loopback", ErrInvalidConfig)
	}
	base.Path = strings.TrimSuffix(base.Path, "/")
	return base, nil
}

func allowedScheme(base *url.URL) bool {
	switch base.Scheme {
	case "https":
		return true
	case "http":
		address, err := netip.ParseAddr(base.Hostname())
		return err == nil && address.IsLoopback()
	default:
		return false
	}
}

func hasDotSegment(path string) bool {
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

func endpointsFor(base *url.URL) map[string]string {
	operations := []string{operationAcquire, operationLookup, operationRenew, operationComplete, operationFail}
	endpoints := make(map[string]string, len(operations))
	for _, operation := range operations {
		endpoint := *base
		endpoint.Path = base.Path + routePrefix + operation
		endpoints[operation] = endpoint.String()
	}
	return endpoints
}
