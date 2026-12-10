package coordination_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
)

func TestCompleteSendsExactResultAndAcceptsMatchingConfirmation(t *testing.T) {
	stub, client := stubClient(t, jsonReply(completedJSON))

	if err := client.Complete(context.Background(), sampleResult()); err != nil {
		t.Fatal(err)
	}
	request := stub.single(t)
	if request.Path != "/internal/v1/extraction-coordination/complete" {
		t.Errorf("rota inesperada: %s", request.Path)
	}
	if string(request.Body) != resultJSON {
		t.Errorf("corpo enviado:\n%s\nesperado:\n%s", request.Body, resultJSON)
	}
}

func TestCompleteTreatsAbsentAndEmptyVersionAsEqual(t *testing.T) {
	withoutVersion := sampleResult()
	withoutVersion.Archive.VersionID = ""
	absentJSON := replace(t, resultJSON, `,"versionId":"zip-v1"`, "")
	emptyJSON := replace(t, resultJSON, `"versionId":"zip-v1"`, `"versionId":""`)
	for name, result := range map[string]string{"ausente": absentJSON, "vazia": emptyJSON} {
		t.Run(name, func(t *testing.T) {
			stub, client := stubClient(t, jsonReply(`{"kind":"completed","result":`+result+`,"completedAt":"2026-11-28T12:00:30Z"}`))

			if err := client.Complete(context.Background(), withoutVersion); err != nil {
				t.Fatal(err)
			}
			if body := string(stub.single(t).Body); body != absentJSON {
				t.Errorf("versão vazia deveria ser omitida: %s", body)
			}
		})
	}
}

func TestCompleteRejectsConfirmationOfAnotherResult(t *testing.T) {
	completed := completedJSON
	cases := []responseCase{
		{name: "frames divergentes", body: replace(t, completed, `"frameCount":9223372036854775807`, `"frameCount":9223372036854775806`)},
		{name: "tamanho divergente em 1 byte acima de 2^53", body: replace(t, completed, `"archiveSizeBytes":9007199254740993`, `"archiveSizeBytes":9007199254740992`)},
		{name: "duração divergente", body: replace(t, completed, `"processingDurationNs":0`, `"processingDurationNs":1`)},
		{name: "versão divergente", body: replace(t, completed, `"versionId":"zip-v1"`, `"versionId":"zip-v2"`)},
		{name: "versão ausente na confirmação", body: replace(t, completed, `,"versionId":"zip-v1"`, "")},
		{name: "chave divergente", body: replace(t, completed, `"key":"jobs/job-42/attempt-3/frames.zip"`, `"key":"jobs/job-42/attempt-4/frames.zip"`)},
		{name: "tentativa divergente", body: replace(t, completed, `"attemptId":"attempt-3"`, `"attemptId":"attempt-4"`)},
		{name: "vídeo divergente", body: replace(t, completed, `"videoId":"video-7"`, `"videoId":"video-8"`)},
		{name: "job divergente", body: replace(t, completed, `"jobId":" job-42 "`, `"jobId":"job-42"`)},
		{name: "tipo active", body: replace(t, completed, `"kind":"completed"`, `"kind":"active"`)},
		{name: "instante inválido", body: replace(t, completed, `"completedAt":"2026-11-28T12:00:30Z"`, `"completedAt":"ontem"`)},
		{name: "campo extra", body: replace(t, completed, `"kind":"completed",`, `"kind":"completed","leaseExpiresAt":"2026-11-28T12:00:30Z",`)},
		{name: "resultado ausente", body: `{"kind":"completed","completedAt":"2026-11-28T12:00:30Z"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, client := stubClient(t, jsonReply(tc.body))

			err := client.Complete(context.Background(), sampleResult())

			assertInvalidResponse(t, err)
		})
	}
}

func TestCompleteMapsConflicts(t *testing.T) {
	t.Run("tentativa obsoleta", func(t *testing.T) {
		_, client := stubClient(t, problemReply(http.StatusConflict, "attempt_obsolete"))
		err := client.Complete(context.Background(), sampleResult())
		assertCallError(t, err, http.StatusConflict, false)
		if !errors.Is(err, application.ErrAttemptObsolete) {
			t.Errorf("obsolescência não reconhecida: %v", err)
		}
	})
	t.Run("resultado conflitante", func(t *testing.T) {
		_, client := stubClient(t, problemReply(http.StatusConflict, "result_conflict"))
		err := client.Complete(context.Background(), sampleResult())
		callErr := assertCallError(t, err, http.StatusConflict, false)
		if callErr.Code != coordination.CodeResultConflict || errors.Is(err, application.ErrAttemptObsolete) {
			t.Errorf("conflito de resultado mapeado incorretamente: %v", err)
		}
	})
}
