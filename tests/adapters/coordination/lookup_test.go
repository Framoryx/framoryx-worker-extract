package coordination_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
)

func TestLookupReturnsEachState(t *testing.T) {
	t.Run("sem atribuição", func(t *testing.T) {
		stub, client := stubClient(t, jsonReply(`{"kind":"unassigned","jobId":" job-42 "}`))
		snapshot, err := client.Lookup(context.Background(), jobID)
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Kind != coordination.ExecutionUnassigned || snapshot.JobID != jobID || snapshot.AttemptID != "" || snapshot.Completion != nil {
			t.Errorf("snapshot inesperado: %+v", snapshot)
		}
		request := stub.single(t)
		if request.Path != "/internal/v1/extraction-coordination/lookup" || string(request.Body) != `{"jobId":" job-42 "}` {
			t.Errorf("requisição inesperada: %s %s", request.Path, request.Body)
		}
	})
	t.Run("ativo", func(t *testing.T) {
		_, client := stubClient(t, jsonReply(`{"kind":"active","jobId":" job-42 ","attemptId":"attempt-3","leaseExpiresAt":"2026-11-28T15:01:00.5+03:00"}`))
		snapshot, err := client.Lookup(context.Background(), jobID)
		if err != nil {
			t.Fatal(err)
		}
		want := time.Date(2026, 11, 28, 12, 1, 0, 500_000_000, time.UTC)
		if snapshot.Kind != coordination.ExecutionActive || snapshot.AttemptID != attemptID || !snapshot.LeaseExpiresAt.Equal(want) || snapshot.Completion != nil {
			t.Errorf("snapshot inesperado: %+v", snapshot)
		}
	})
	t.Run("concluído", func(t *testing.T) {
		_, client := stubClient(t, jsonReply(completedJSON))
		snapshot, err := client.Lookup(context.Background(), jobID)
		if err != nil {
			t.Fatal(err)
		}
		want := time.Date(2026, 11, 28, 12, 0, 30, 0, time.UTC)
		if snapshot.Kind != coordination.ExecutionCompleted || snapshot.Completion == nil ||
			snapshot.Completion.Result != sampleResult() || !snapshot.Completion.CompletedAt.Equal(want) {
			t.Errorf("snapshot inesperado: %+v", snapshot)
		}
	})
}

func TestLookupRejectsInvalidResponses(t *testing.T) {
	cases := []responseCase{
		{name: "sem atribuição com tentativa", body: `{"kind":"unassigned","jobId":" job-42 ","attemptId":"attempt-3"}`},
		{name: "sem atribuição de outro job", body: `{"kind":"unassigned","jobId":"job-42"}`},
		{name: "sem atribuição sem job", body: `{"kind":"unassigned"}`},
		{name: "ativo sem tentativa", body: `{"kind":"active","jobId":" job-42 ","leaseExpiresAt":"2026-11-28T12:01:00Z"}`},
		{name: "ativo com tentativa em branco", body: `{"kind":"active","jobId":" job-42 ","attemptId":" ","leaseExpiresAt":"2026-11-28T12:01:00Z"}`},
		{name: "ativo sem lease", body: `{"kind":"active","jobId":" job-42 ","attemptId":"attempt-3"}`},
		{name: "ativo com destino", body: `{"kind":"active","jobId":" job-42 ","attemptId":"attempt-3","leaseExpiresAt":"2026-11-28T12:01:00Z","destination":{"bucket":"b","key":"k"}}`},
		{name: "ativo com resultado", body: `{"kind":"active","jobId":" job-42 ","attemptId":"attempt-3","leaseExpiresAt":"2026-11-28T12:01:00Z","result":` + resultJSON + `}`},
		{name: "concluído com job no topo", body: replace(t, completedJSON, `"kind":"completed",`, `"kind":"completed","jobId":" job-42 ",`)},
		{name: "concluído de outro job", body: replace(t, completedJSON, `"jobId":" job-42 "`, `"jobId":"job-43"`)},
		{name: "tipo desconhecido", body: `{"kind":"expired","jobId":" job-42 "}`},
		{name: "tipo ausente", body: `{"jobId":" job-42 "}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := stubClient(t, jsonReply(tc.body))

			snapshot, err := client.Lookup(context.Background(), jobID)

			assertInvalidResponse(t, err)
			if snapshot != (coordination.ExecutionSnapshot{}) {
				t.Errorf("snapshot devolvido com resposta inválida: %+v", snapshot)
			}
		})
	}
}

func TestLookupNotFoundIsRejection(t *testing.T) {
	_, client := stubClient(t, problemReply(http.StatusNotFound, "job_not_found"))

	_, err := client.Lookup(context.Background(), jobID)

	callErr := assertCallError(t, err, http.StatusNotFound, false)
	if callErr.Code != coordination.CodeJobNotFound {
		t.Errorf("código inesperado: %q", callErr.Code)
	}
}
