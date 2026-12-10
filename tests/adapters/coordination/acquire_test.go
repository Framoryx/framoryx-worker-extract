package coordination_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
)

func acquisitionRequest() application.ExecutionRequest {
	return application.ExecutionRequest{JobID: jobID, AcquisitionKey: acquisitionKey}
}

func TestAcquireReturnsActiveAssignment(t *testing.T) {
	stub := newStubServer(t, replying(jsonReply(activeAcquisitionJSON)))
	client := newClient(t, stub.server.URL+"/media/")

	assignment, err := client.Acquire(context.Background(), acquisitionRequest())

	if err != nil {
		t.Fatal(err)
	}
	if assignment.Completed != nil || assignment.Job == nil {
		t.Fatalf("atribuição ativa inesperada: %+v", assignment)
	}
	if !reflect.DeepEqual(*assignment.Job, expectedJob()) {
		t.Errorf("job divergente:\nobtido   %+v\nesperado %+v", *assignment.Job, expectedJob())
	}
	if assignment.Destination != expectedDestination() {
		t.Errorf("destino divergente: %+v", assignment.Destination)
	}
	request := stub.single(t)
	if request.Method != http.MethodPost || request.Path != "/media/internal/v1/extraction-coordination/acquire" {
		t.Errorf("rota inesperada: %s %s", request.Method, request.Path)
	}
	if request.Header.Get("Content-Type") != "application/json" || !strings.Contains(request.Header.Get("Accept"), "application/problem+json") {
		t.Errorf("cabeçalhos de conteúdo inesperados: %v", request.Header)
	}
	if want := `{"jobId":" job-42 ","acquisitionKey":" acq-1 "}`; string(request.Body) != want {
		t.Errorf("corpo enviado: %s, esperado %s", request.Body, want)
	}
}

func TestAcquireReturnsCompletedResult(t *testing.T) {
	_, client := stubClient(t, jsonReply(completedJSON))

	assignment, err := client.Acquire(context.Background(), acquisitionRequest())

	if err != nil {
		t.Fatal(err)
	}
	if assignment.Job != nil || assignment.Completed == nil || *assignment.Completed != sampleResult() {
		t.Fatalf("resultado concluído divergente: %+v", assignment)
	}
}

func TestAcquireRejectsInvalidSuccessResponses(t *testing.T) {
	active := activeAcquisitionJSON
	completed := completedJSON
	lease := `"leaseExpiresAt":"2026-11-28T12:01:00.123456789-03:00"`
	destination := `"destination":{"bucket":"resultados","key":"jobs/job-42/attempt-3/frames.zip"}`
	segments := `"segments":[{"startNs":0,"endNs":9007199254740993},{"startNs":9007199254740993,"endNs":9223372036854775807}],`
	cases := []responseCase{
		{name: "UTF-8 inválido", body: replace(t, active, "videos/video-7/original.mp4", "video-"+string([]byte{0xff})+".mp4")},
		{name: "surrogate alto isolado", body: replace(t, active, "videos/video-7/original.mp4", `video-\ud800.mp4`)},
		{name: "surrogate baixo isolado", body: replace(t, active, "videos/video-7/original.mp4", `video-\udfff.mp4`)},
		{name: "par de surrogates inválido", body: replace(t, active, "videos/video-7/original.mp4", `video-\ud800\u0041.mp4`)},
		{name: "campo desconhecido", body: replace(t, active, `"kind":"active",`, `"kind":"active","extra":1,`)},
		{name: "campo desconhecido aninhado", body: replace(t, active, `"imageFormat":"png"`, `"imageFormat":"png","quality":90`)},
		{name: "JSON adicional", body: active + `{}`},
		{name: "JSON truncado", body: active[:len(active)-12]},
		{name: "corpo vazio", body: ""},
		{name: "null", body: "null"},
		{name: "array", body: "[]"},
		{name: "tipo desconhecido", body: replace(t, active, `"kind":"active"`, `"kind":"pending"`)},
		{name: "tipo ausente", body: replace(t, active, `"kind":"active",`, ``)},
		{name: "lease ausente", body: replace(t, active, ","+lease, "")},
		{name: "lease malformado", body: replace(t, active, lease, `"leaseExpiresAt":"28/11/2026 12:01"`)},
		{name: "lease zero", body: replace(t, active, lease, `"leaseExpiresAt":"0001-01-01T00:00:00Z"`)},
		{name: "lease sem fuso", body: replace(t, active, lease, `"leaseExpiresAt":"2026-11-28T12:01:00"`)},
		{name: "job de outra solicitação sem aparar", body: replace(t, active, `"jobId":" job-42 "`, `"jobId":"job-42"`)},
		{name: "tentativa em branco", body: replace(t, active, `"attemptId":"attempt-3"`, `"attemptId":"   "`)},
		{name: "origem igual ao destino com outra versão", body: replace(t, active, destination, `"destination":{"bucket":"originais","key":"videos/video-7/original.mp4","versionId":"outra"}`)},
		{name: "destino ausente", body: replace(t, active, ","+destination, "")},
		{name: "destino sem chave", body: replace(t, active, destination, `"destination":{"bucket":"resultados"}`)},
		{name: "active com conclusão", body: replace(t, active, `"kind":"active",`, `"kind":"active","completedAt":"2026-11-28T12:00:30Z",`)},
		{name: "modo desconhecido", body: replace(t, active, `"mode":"sampling"`, `"mode":"keyframes"`)},
		{name: "formato desconhecido", body: replace(t, active, `"imageFormat":"png"`, `"imageFormat":"gif"`)},
		{name: "intervalo ausente", body: replace(t, active, `,"frameIntervalNs":9007199254740993`, "")},
		{name: "início ausente", body: replace(t, active, `{"startNs":0,"endNs":9007199254740993}`, `{"endNs":9007199254740993}`)},
		{name: "trecho nulo", body: replace(t, active, `{"startNs":0,"endNs":9007199254740993}`, `null`)},
		{name: "trechos ausentes", body: replace(t, active, segments, "")},
		{name: "trechos vazios", body: replace(t, active, segments, `"segments":[],`)},
		{name: "sobreposição de 1ns acima de 2^53", body: replace(t, active, `{"startNs":9007199254740993,`, `{"startNs":9007199254740992,`)},
		{name: "número fracionário", body: replace(t, active, `"frameIntervalNs":9007199254740993`, `"frameIntervalNs":1.5`)},
		{name: "notação exponencial", body: replace(t, active, `"frameIntervalNs":9007199254740993`, `"frameIntervalNs":1e9`)},
		{name: "número como string", body: replace(t, active, `"frameIntervalNs":9007199254740993`, `"frameIntervalNs":"1000"`)},
		{name: "acima de int64", body: replace(t, active, `"endNs":9223372036854775807`, `"endNs":9223372036854775808`)},
		{name: "início negativo", body: replace(t, active, `{"startNs":0,`, `{"startNs":-1,`)},
		{name: "job nulo", body: `{"kind":"active","job":null,` + destination + `,` + lease + `}`},
		{name: "content type texto", contentType: "text/plain", body: active},
		{name: "content type de problema", contentType: "application/problem+json", body: active},
		{name: "completed com lease", body: replace(t, completed, `"kind":"completed",`, `"kind":"completed",`+lease+`,`)},
		{name: "completed sem instante", body: replace(t, completed, `,"completedAt":"2026-11-28T12:00:30Z"`, "")},
		{name: "completed sem resultado", body: `{"kind":"completed","completedAt":"2026-11-28T12:00:30Z"}`},
		{name: "resultado de outro job", body: replace(t, completed, `"jobId":" job-42 "`, `"jobId":"job-43"`)},
		{name: "frames zero", body: replace(t, completed, `"frameCount":9223372036854775807`, `"frameCount":0`)},
		{name: "tamanho negativo", body: replace(t, completed, `"archiveSizeBytes":9007199254740993`, `"archiveSizeBytes":-1`)},
		{name: "duração ausente", body: replace(t, completed, `,"processingDurationNs":0`, "")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			contentType := tc.contentType
			if contentType == "" {
				contentType = "application/json"
			}
			_, client := stubClient(t, stubReply{status: http.StatusOK, contentType: contentType, body: tc.body})

			assignment, err := client.Acquire(context.Background(), acquisitionRequest())

			assertInvalidResponse(t, err)
			if assignment.Job != nil || assignment.Completed != nil {
				t.Errorf("atribuição devolvida com resposta inválida: %+v", assignment)
			}
			if errors.Is(err, application.ErrAttemptObsolete) || errors.Is(err, application.ErrAttemptUnavailable) {
				t.Errorf("resposta inválida mapeada para rejeição de tentativa: %v", err)
			}
		})
	}
}

func TestAcquirePreservesValidUnicodeAndLiteralEscapes(t *testing.T) {
	values := map[string]string{
		`caf\u00e9/\ud83d\ude00.mp4`: "café/😀.mp4",
		`literal-\\ud800.mp4`:        `literal-\ud800.mp4`,
		"caractere-�.mp4":            "caractere-�.mp4",
	}
	for encoded, expected := range values {
		t.Run(encoded, func(t *testing.T) {
			body := replace(t, activeAcquisitionJSON, "videos/video-7/original.mp4", encoded)
			_, client := stubClient(t, jsonReply(body))
			assigned, err := client.Acquire(context.Background(), acquisitionRequest())
			if err != nil {
				t.Fatal(err)
			}
			if assigned.Job.Source.Object.Key != expected {
				t.Errorf("referência alterada: %q", assigned.Job.Source.Object.Key)
			}
		})
	}
}
