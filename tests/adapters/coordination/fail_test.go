package coordination_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
)

const recordedFailureJSON = `{"jobId":" job-42 ","attemptId":"attempt-3",` +
	`"failure":{"code":"processing_failed","message":"Processamento encerrado com código 1"},` +
	`"recordedAt":"2026-11-28T12:00:45.25Z"}`

func failureReport() coordination.FailureReport {
	return coordination.FailureReport{JobID: jobID, AttemptID: attemptID, Code: "processing_failed", Message: "Processamento encerrado com código 1"}
}

func TestFailReturnsRecordedFailure(t *testing.T) {
	stub, client := stubClient(t, jsonReply(recordedFailureJSON))

	recorded, err := client.Fail(context.Background(), failureReport())

	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 28, 12, 0, 45, 250_000_000, time.UTC)
	if recorded.Report != failureReport() || !recorded.RecordedAt.Equal(want) {
		t.Errorf("falha registrada inesperada: %+v", recorded)
	}
	request := stub.single(t)
	wantBody := `{"jobId":" job-42 ","attemptId":"attempt-3","failure":{"code":"processing_failed","message":"Processamento encerrado com código 1"}}`
	if request.Path != "/internal/v1/extraction-coordination/fail" || string(request.Body) != wantBody {
		t.Errorf("requisição inesperada: %s %s", request.Path, request.Body)
	}
}

func TestFailRejectsInvalidResponses(t *testing.T) {
	cases := []responseCase{
		{name: "mensagem divergente", body: replace(t, recordedFailureJSON, `código 1`, `código 2`)},
		{name: "código divergente", body: replace(t, recordedFailureJSON, `"code":"processing_failed"`, `"code":"upload_failed"`)},
		{name: "tentativa divergente", body: replace(t, recordedFailureJSON, `"attemptId":"attempt-3"`, `"attemptId":"attempt-4"`)},
		{name: "falha ausente", body: `{"jobId":" job-42 ","attemptId":"attempt-3","recordedAt":"2026-11-28T12:00:45Z"}`},
		{name: "instante ausente", body: replace(t, recordedFailureJSON, `,"recordedAt":"2026-11-28T12:00:45.25Z"`, "")},
		{name: "campo extra na falha", body: replace(t, recordedFailureJSON, `"code":"processing_failed",`, `"code":"processing_failed","retryable":true,`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := stubClient(t, jsonReply(tc.body))

			recorded, err := client.Fail(context.Background(), failureReport())

			assertInvalidResponse(t, err)
			if recorded != (coordination.RecordedFailure{}) {
				t.Errorf("falha devolvida com resposta inválida: %+v", recorded)
			}
		})
	}
}

func TestFailConflict(t *testing.T) {
	_, client := stubClient(t, problemReply(http.StatusConflict, "failure_conflict"))

	_, err := client.Fail(context.Background(), failureReport())

	callErr := assertCallError(t, err, http.StatusConflict, false)
	if callErr.Code != coordination.CodeFailureConflict {
		t.Errorf("código inesperado: %q", callErr.Code)
	}
}
