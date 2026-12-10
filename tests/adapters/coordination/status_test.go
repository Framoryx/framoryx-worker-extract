package coordination_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
)

func TestAcquireMapsHTTPStatusAndProblemCode(t *testing.T) {
	conflict := http.StatusConflict
	cases := []statusCase{
		{name: "tentativa indisponível", reply: problemReply(conflict, "attempt_unavailable"), code: coordination.CodeAttemptUnavailable, rejected: true, unavailable: true},
		{name: "job não elegível", reply: problemReply(conflict, "job_not_eligible"), code: coordination.CodeJobNotEligible, rejected: true, unavailable: true},
		{name: "tentativa obsoleta", reply: problemReply(conflict, "attempt_obsolete"), code: coordination.CodeAttemptObsolete, rejected: true, obsolete: true},
		{name: "conflito de resultado", reply: problemReply(conflict, "result_conflict"), code: coordination.CodeResultConflict, rejected: true},
		{
			name:        "detail não decide o código",
			reply:       stubReply{status: conflict, contentType: "application/problem+json", body: problemJSON(conflict, "attempt_unavailable", "attempt_obsolete")},
			code:        coordination.CodeAttemptUnavailable,
			rejected:    true,
			unavailable: true,
		},
		{name: "status do problema divergente", reply: stubReply{status: conflict, contentType: "application/problem+json", body: problemJSON(400, "attempt_obsolete", "x")}, rejected: true},
		{name: "problema com content type JSON comum", reply: stubReply{status: conflict, contentType: "application/json", body: problemJSON(conflict, "attempt_obsolete", "x")}, rejected: true},
		{name: "problema com código desconhecido", reply: problemReply(conflict, "lease_lost"), rejected: true},
		{
			name:     "problema com campo desconhecido",
			reply:    stubReply{status: conflict, contentType: "application/problem+json", body: `{"type":"about:blank","title":"t","status":409,"detail":"d","code":"attempt_obsolete","retry":true}`},
			rejected: true,
		},
		{
			name:     "problema sem detail",
			reply:    stubReply{status: conflict, contentType: "application/problem+json", body: `{"type":"about:blank","title":"t","status":409,"code":"attempt_obsolete"}`},
			rejected: true,
		},
		{
			name:     "problema com tipo próprio",
			reply:    stubReply{status: conflict, contentType: "application/problem+json", body: `{"type":"https://example.invalid/p","title":"t","status":409,"detail":"d","code":"attempt_obsolete"}`},
			rejected: true,
		},
		{name: "409 sem corpo", reply: stubReply{status: conflict}, rejected: true},
		{name: "requisição inválida", reply: problemReply(http.StatusBadRequest, "invalid_request"), code: coordination.CodeInvalidRequest, rejected: true},
		{name: "não autenticado", reply: problemReply(http.StatusUnauthorized, "unauthenticated"), code: coordination.CodeUnauthenticated, rejected: true},
		{name: "proibido", reply: problemReply(http.StatusForbidden, "forbidden"), code: coordination.CodeForbidden, rejected: true},
		{name: "job inexistente", reply: problemReply(http.StatusNotFound, "job_not_found"), code: coordination.CodeJobNotFound, rejected: true},
		{name: "erro interno", reply: problemReply(http.StatusInternalServerError, "internal_error"), code: coordination.CodeInternalError, uncertain: true},
		{name: "coordenação indisponível", reply: problemReply(http.StatusServiceUnavailable, "coordination_unavailable"), code: coordination.CodeCoordinationUnavailable, uncertain: true},
		{name: "gateway sem corpo", reply: stubReply{status: http.StatusBadGateway}, uncertain: true},
		{name: "sucesso sem conteúdo", reply: stubReply{status: http.StatusNoContent}, uncertain: true},
		{name: "criado", reply: stubReply{status: http.StatusCreated, contentType: "application/json", body: activeAcquisitionJSON}, uncertain: true},
		{name: "redirect", reply: stubReply{status: http.StatusFound}, uncertain: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub, client := stubClient(t, tc.reply)

			assignment, err := client.Acquire(context.Background(), acquisitionRequest())

			callErr := assertCallError(t, err, tc.reply.status, tc.uncertain)
			if callErr.Code != tc.code {
				t.Errorf("código: obtido %q, esperado %q", callErr.Code, tc.code)
			}
			if callErr.Operation != "acquire" {
				t.Errorf("operação: %q", callErr.Operation)
			}
			if errors.Is(err, coordination.ErrRejected) != tc.rejected {
				t.Errorf("rejeição: esperado %v em %v", tc.rejected, err)
			}
			if errors.Is(err, application.ErrAttemptUnavailable) != tc.unavailable {
				t.Errorf("indisponibilidade: esperado %v em %v", tc.unavailable, err)
			}
			if errors.Is(err, application.ErrAttemptObsolete) != tc.obsolete {
				t.Errorf("obsolescência: esperado %v em %v", tc.obsolete, err)
			}
			if assignment.Job != nil || assignment.Completed != nil {
				t.Errorf("atribuição devolvida com erro: %+v", assignment)
			}
			if requests := stub.captured(); len(requests) != 1 {
				t.Errorf("chamada repetida automaticamente: %d requisições", len(requests))
			}
		})
	}
}
