package coordination_test

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

const (
	jobID          = " job-42 "
	attemptID      = "attempt-3"
	acquisitionKey = " acq-1 "
	fakeBaseURL    = "https://coordination.invalid"
	remoteDetail   = "Detalhe remoto confidencial attempt_obsolete"
	beyondFloat    = 9007199254740993
)

const activeAcquisitionJSON = `{"kind":"active","job":{"jobId":" job-42 ","attemptId":"attempt-3",` +
	`"source":{"videoId":"video-7","object":{"bucket":"originais","key":"videos/video-7/original.mp4","versionId":"v1"}},` +
	`"options":{"mode":"sampling","segments":[{"startNs":0,"endNs":9007199254740993},` +
	`{"startNs":9007199254740993,"endNs":9223372036854775807}],"frameIntervalNs":9007199254740993,"imageFormat":"png"}},` +
	`"destination":{"bucket":"resultados","key":"jobs/job-42/attempt-3/frames.zip"},` +
	`"leaseExpiresAt":"2026-11-28T12:01:00.123456789-03:00"}`

const resultJSON = `{"jobId":" job-42 ","videoId":"video-7","attemptId":"attempt-3",` +
	`"archive":{"bucket":"resultados","key":"jobs/job-42/attempt-3/frames.zip","versionId":"zip-v1"},` +
	`"frameCount":9223372036854775807,"archiveSizeBytes":9007199254740993,"processingDurationNs":0}`

const completedJSON = `{"kind":"completed","result":` + resultJSON + `,"completedAt":"2026-11-28T12:00:30Z"}`

const renewJSON = `{"kind":"active","jobId":" job-42 ","attemptId":"attempt-3","leaseExpiresAt":"2026-11-28T12:05:00.000000001Z"}`

func sampleResult() domain.ExtractionResult {
	return domain.ExtractionResult{
		JobID:              jobID,
		VideoID:            "video-7",
		AttemptID:          attemptID,
		Archive:            domain.ObjectReference{Bucket: "resultados", Key: "jobs/job-42/attempt-3/frames.zip", VersionID: "zip-v1"},
		FrameCount:         math.MaxInt64,
		ArchiveSizeBytes:   beyondFloat,
		ProcessingDuration: 0,
	}
}

func expectedJob() domain.ExtractionJob {
	return domain.ExtractionJob{
		ID:        jobID,
		AttemptID: attemptID,
		Source: domain.VideoSource{
			VideoID: "video-7",
			Object:  domain.ObjectReference{Bucket: "originais", Key: "videos/video-7/original.mp4", VersionID: "v1"},
		},
		Options: domain.ExtractionOptions{
			Mode: domain.ExtractionModeSampling,
			Segments: []domain.VideoSegment{
				{Start: 0, End: beyondFloat},
				{Start: beyondFloat, End: math.MaxInt64},
			},
			FrameInterval: beyondFloat,
			ImageFormat:   domain.ImageFormatPNG,
		},
	}
}

func expectedDestination() domain.ObjectReference {
	return domain.ObjectReference{Bucket: "resultados", Key: "jobs/job-42/attempt-3/frames.zip"}
}

func problemJSON(status int, code, detail string) string {
	return fmt.Sprintf(`{"type":"about:blank","title":"Falha","status":%d,"detail":%q,"code":%q}`, status, detail, code)
}

func jsonReply(body string) stubReply {
	return stubReply{status: http.StatusOK, contentType: "application/json", body: body}
}

func problemReply(status int, code string) stubReply {
	return stubReply{status: status, contentType: "application/problem+json", body: problemJSON(status, code, remoteDetail)}
}

func replace(t *testing.T, source, old, replacement string) string {
	t.Helper()
	if !strings.Contains(source, old) {
		t.Fatalf("trecho %q ausente do fixture", old)
	}
	return strings.Replace(source, old, replacement, 1)
}

func newStubServer(t *testing.T, respond http.HandlerFunc) *stubServer {
	t.Helper()
	stub := &stubServer{}
	stub.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("corpo da requisição ilegível: %v", err)
		}
		stub.mu.Lock()
		stub.requests = append(stub.requests, capturedRequest{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body})
		stub.mu.Unlock()
		respond(w, r)
	}))
	t.Cleanup(stub.server.Close)
	return stub
}

func replying(reply stubReply) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if reply.contentType != "" {
			w.Header().Set("Content-Type", reply.contentType)
		}
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	}
}

func (s *stubServer) captured() []capturedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

func (s *stubServer) single(t *testing.T) capturedRequest {
	t.Helper()
	requests := s.captured()
	if len(requests) != 1 {
		t.Fatalf("esperada uma requisição, recebidas %d", len(requests))
	}
	return requests[0]
}

func newClient(t *testing.T, baseURL string) *coordination.Client {
	t.Helper()
	return newClientWith(t, coordination.Config{BaseURL: baseURL})
}

func newClientWith(t *testing.T, config coordination.Config) *coordination.Client {
	t.Helper()
	if config.HTTPClient == nil {
		config.HTTPClient = &http.Client{}
	}
	if config.RequestTimeout == 0 {
		config.RequestTimeout = 5 * time.Second
	}
	if config.MaxResponseBytes == 0 {
		config.MaxResponseBytes = 1 << 16
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.DiscardHandler)
	}
	client, err := coordination.New(config)
	if err != nil {
		t.Fatalf("configuração de teste rejeitada: %v", err)
	}
	return client
}

func stubClient(t *testing.T, reply stubReply) (*stubServer, *coordination.Client) {
	t.Helper()
	stub := newStubServer(t, replying(reply))
	return stub, newClient(t, stub.server.URL)
}

func assertCallError(t *testing.T, err error, status int, uncertain bool) *coordination.Error {
	t.Helper()
	var callErr *coordination.Error
	if !errors.As(err, &callErr) {
		t.Fatalf("erro tipado ausente: %v", err)
	}
	if callErr.StatusCode != status {
		t.Errorf("status: obtido %d, esperado %d", callErr.StatusCode, status)
	}
	if errors.Is(err, coordination.ErrOutcomeUncertain) != uncertain {
		t.Errorf("incerteza: esperado %v em %v", uncertain, err)
	}
	if errors.Is(err, coordination.ErrRejected) == uncertain && status >= 400 && status < 500 {
		t.Errorf("rejeição incoerente com incerteza: %v", err)
	}
	if strings.Contains(err.Error(), "confidencial") {
		t.Errorf("erro expõe detail remoto: %v", err)
	}
	return callErr
}

func assertInvalidResponse(t *testing.T, err error) {
	t.Helper()
	assertCallError(t, err, http.StatusOK, true)
	if !errors.Is(err, coordination.ErrInvalidResponse) {
		t.Errorf("esperada resposta inválida: %v", err)
	}
	if errors.Is(err, coordination.ErrRejected) {
		t.Errorf("resposta 200 inválida classificada como rejeição: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

// RoundTrip invokes the configured test transport.
func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func newTrackingBody(data string, failure error) *trackingBody {
	return &trackingBody{data: strings.NewReader(data), failure: failure}
}

// Read returns the fixture data and an optional terminal failure.
func (b *trackingBody) Read(p []byte) (int, error) {
	n, err := b.data.Read(p)
	if errors.Is(err, io.EOF) && b.failure != nil {
		return n, b.failure
	}
	return n, err
}

// Close records that the response body was released.
func (b *trackingBody) Close() error {
	b.closed.Store(true)
	return nil
}

func fakeResponse(request *http.Request, status int, contentType string, body io.ReadCloser) *http.Response {
	header := http.Header{}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return &http.Response{StatusCode: status, Header: header, Body: body, ContentLength: -1, Request: request}
}

func fakeClient(t *testing.T, transport roundTripFunc, config coordination.Config) *coordination.Client {
	t.Helper()
	config.BaseURL = fakeBaseURL
	config.HTTPClient = &http.Client{Transport: transport}
	return newClientWith(t, config)
}
