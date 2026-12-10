package coordination_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
)

func currentAttempt() coordination.AttemptIdentity {
	return coordination.AttemptIdentity{JobID: jobID, AttemptID: attemptID}
}

func TestRenewReturnsServiceLease(t *testing.T) {
	stub, client := stubClient(t, jsonReply(renewJSON))

	lease, err := client.Renew(context.Background(), currentAttempt())

	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 28, 12, 5, 0, 1, time.UTC)
	if lease.JobID != jobID || lease.AttemptID != attemptID || !lease.ExpiresAt.Equal(want) {
		t.Errorf("lease inesperado: %+v", lease)
	}
	request := stub.single(t)
	if request.Path != "/internal/v1/extraction-coordination/renew" || string(request.Body) != `{"jobId":" job-42 ","attemptId":"attempt-3"}` {
		t.Errorf("requisição inesperada: %s %s", request.Path, request.Body)
	}
}

func TestRenewRejectsInvalidResponses(t *testing.T) {
	cases := []responseCase{
		{name: "outra tentativa", body: replace(t, renewJSON, `"attemptId":"attempt-3"`, `"attemptId":"attempt-4"`)},
		{name: "outro job", body: replace(t, renewJSON, `"jobId":" job-42 "`, `"jobId":"job-42"`)},
		{name: "tipo concluído", body: replace(t, renewJSON, `"kind":"active"`, `"kind":"completed"`)},
		{name: "lease ausente", body: `{"kind":"active","jobId":" job-42 ","attemptId":"attempt-3"}`},
		{name: "lease com data impossível", body: replace(t, renewJSON, `2026-11-28T12:05`, `2026-02-30T12:05`)},
		{name: "campo extra", body: replace(t, renewJSON, `"kind":"active",`, `"kind":"active","durationNs":1,`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := stubClient(t, jsonReply(tc.body))

			lease, err := client.Renew(context.Background(), currentAttempt())

			assertInvalidResponse(t, err)
			if lease != (coordination.Lease{}) {
				t.Errorf("lease devolvido com resposta inválida: %+v", lease)
			}
		})
	}
}

func TestRenewObsoleteAttempt(t *testing.T) {
	_, client := stubClient(t, problemReply(http.StatusConflict, "attempt_obsolete"))

	_, err := client.Renew(context.Background(), currentAttempt())

	assertCallError(t, err, http.StatusConflict, false)
	if !errors.Is(err, application.ErrAttemptObsolete) {
		t.Errorf("obsolescência não reconhecida: %v", err)
	}
}
