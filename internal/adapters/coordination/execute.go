package coordination

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/internal/wirejson"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/tracecontext"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const (
	jsonMediaType    = "application/json"
	problemMediaType = "application/problem+json"
	requestIDHeader  = "x-request-id"
)

func (c *Client) execute(ctx context.Context, operation string, payload, response any, validate func() error) error {
	if ctx == nil {
		return fmt.Errorf("%w: contexto ausente", ErrInvalidInput)
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	identity := requestAttributes(payload)
	attributes := append(tracecontext.Attributes(ctx), identity...)
	ctx, span := c.tracer.Start(ctx, "coordination."+operation,
		trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attributes...))
	defer span.End()
	startedAt := time.Now()
	reply, err := c.exchange(ctx, operation, payload)
	if err == nil {
		err = interpret(operation, reply, response, validate)
	}
	if err == nil {
		identity = responseAttributes(identity, response)
		span.SetAttributes(identity...)
	}
	c.observe(ctx, span, operation, reply, err, time.Since(startedAt), identity)
	return err
}

func (c *Client) exchange(ctx context.Context, operation string, payload any) (exchange, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return exchange{}, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoints[operation], bytes.NewReader(encoded))
	if err != nil {
		return exchange{}, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	request.Header.Set("Content-Type", jsonMediaType)
	request.Header.Set("Accept", jsonMediaType+", "+problemMediaType)
	tracecontext.InjectMessage(ctx, propagation.HeaderCarrier(request.Header))
	response, err := c.httpClient.Do(request)
	if err != nil {
		return exchange{}, transportError(ctx, operation, err)
	}
	defer response.Body.Close()
	reply := exchange{status: response.StatusCode, header: response.Header}
	reply.body, reply.oversized, err = readLimited(response, c.maxResponseBytes)
	if err != nil {
		return reply, transportError(ctx, operation, fmt.Errorf("ler resposta: %w", err))
	}
	return reply, nil
}

func transportError(ctx context.Context, operation string, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
		err = fmt.Errorf("%w: %w", ctxErr, err)
	}
	return &Error{Operation: operation, Uncertain: true, cause: err}
}

func readLimited(response *http.Response, limit int64) ([]byte, bool, error) {
	if response.ContentLength > limit {
		return nil, true, nil
	}
	readLimit := limit
	if readLimit < math.MaxInt64 {
		readLimit++
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, readLimit))
	if err != nil {
		return nil, false, err
	}
	if int64(len(body)) > limit {
		return nil, true, nil
	}
	return body, false, nil
}

func interpret(operation string, reply exchange, response any, validate func() error) error {
	switch {
	case reply.status == http.StatusOK:
		return acceptOK(operation, reply, response, validate)
	case reply.status >= http.StatusBadRequest && reply.status < http.StatusInternalServerError:
		return &Error{Operation: operation, StatusCode: reply.status, Code: problemCode(reply)}
	case reply.status >= http.StatusInternalServerError && reply.status <= 599:
		return &Error{Operation: operation, StatusCode: reply.status, Code: problemCode(reply), Uncertain: true, cause: errServerFailure}
	default:
		return &Error{Operation: operation, StatusCode: reply.status, Uncertain: true, cause: errUnexpectedStatus}
	}
}

func acceptOK(operation string, reply exchange, response any, validate func() error) error {
	err := decodeOK(reply, response)
	if err == nil {
		err = validate()
	}
	if err != nil {
		return &Error{Operation: operation, StatusCode: reply.status, Uncertain: true, cause: fmt.Errorf("%w: %w", ErrInvalidResponse, err)}
	}
	return nil
}

func decodeOK(reply exchange, response any) error {
	if reply.oversized {
		return ErrResponseTooLarge
	}
	if !hasMediaType(reply.header, jsonMediaType) {
		return errUnexpectedMediaType
	}
	return decodeStrict(reply.body, response)
}

func problemCode(reply exchange) ProblemCode {
	if reply.oversized || !hasMediaType(reply.header, problemMediaType) {
		return ""
	}
	var problem problemBody
	if decodeStrict(reply.body, &problem) != nil || !problem.matches(reply.status) {
		return ""
	}
	return problem.Code
}

func (p problemBody) matches(status int) bool {
	return p.Type != nil && *p.Type == "about:blank" && p.Title != nil && p.Detail != nil &&
		p.Status != nil && *p.Status == status && p.Code.known()
}

func hasMediaType(header http.Header, expected string) bool {
	mediaType, _, err := mime.ParseMediaType(header.Get("Content-Type"))
	return err == nil && mediaType == expected
}

func decodeStrict(body []byte, target any) error {
	if !wirejson.ValidText(body) {
		return errMalformedJSON
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return jsonFailure(err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errTrailingData
	}
	return nil
}

func jsonFailure(err error) error {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return errTruncatedJSON
	case errors.As(err, &syntaxErr):
		return errMalformedJSON
	case errors.As(err, &typeErr):
		return fmt.Errorf("%w: campo %s", errInvalidJSONType, typeErr.Field)
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return errUnknownField
	default:
		return errMalformedJSON
	}
}
