package coordination_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/application/processing"
)

const failedSnapshotJSON = `{"kind":"failed","jobId":" job-42 ","attemptId":"attempt-3","failure":{"code":"attempts_exhausted","message":"Limite de tentativas atingido."},"recordedAt":"2026-11-28T12:05:01Z"}`

func TestSupervisorPreservesAcquiredLease(t *testing.T) {
	_, client := stubClient(t, jsonReply(activeAcquisitionJSON))
	supervisor, err := coordination.NewSupervisor(client)
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := supervisor.Reserve(context.Background(), application.ExecutionRequest{JobID: jobID, AcquisitionKey: acquisitionKey})
	if err != nil {
		t.Fatal(err)
	}
	expected, _ := time.Parse(time.RFC3339Nano, "2026-11-28T12:01:00.123456789-03:00")
	if !reservation.LeaseExpiresAt.Equal(expected) || reservation.Assignment.Job == nil || reservation.Assignment.Job.ID != jobID || reservation.Failure != nil {
		t.Fatalf("reserva ou lease alterados: %+v", reservation)
	}
}

func TestSupervisorRequiresClient(t *testing.T) {
	if _, err := coordination.NewSupervisor(nil); !errors.Is(err, coordination.ErrInvalidConfig) {
		t.Fatalf("cliente ausente: %v", err)
	}
}

func TestSupervisorRecognizesRecordedFailures(t *testing.T) {
	for _, operation := range []string{"reserve", "lookup"} {
		t.Run(operation, func(t *testing.T) {
			stub, client := stubClient(t, jsonReply(failedSnapshotJSON))
			s, _ := coordination.NewSupervisor(client)
			var failure *processing.Failure
			if operation == "reserve" {
				r, err := s.Reserve(context.Background(), application.ExecutionRequest{JobID: jobID, AcquisitionKey: acquisitionKey})
				if err != nil {
					t.Fatal(err)
				}
				failure = r.Failure
				if r.Assignment.Job != nil || r.Assignment.Completed != nil || !r.LeaseExpiresAt.IsZero() {
					t.Fatalf("falha contém autorização: %+v", r)
				}
			} else {
				out, err := s.Lookup(context.Background(), jobID)
				if err != nil {
					t.Fatal(err)
				}
				if !out.Accepted || out.Result != nil {
					t.Fatalf("desfecho: %+v", out)
				}
				failure = out.Failure
			}
			if failure == nil || failure.JobID != jobID || failure.AttemptID != attemptID || failure.Code != "attempts_exhausted" || failure.Message != "Limite de tentativas atingido." || failure.RecordedAt.IsZero() {
				t.Fatalf("falha alterada: %+v", failure)
			}
			expectedPath := "/internal/v1/extraction-coordination/lookup"
			if operation == "reserve" {
				expectedPath = "/internal/v1/extraction-coordination/acquire"
			}
			if stub.single(t).Path != expectedPath {
				t.Fatal("rota inesperada")
			}
		})
	}
}

func TestSupervisorRejectsMalformedFailureEvidence(t *testing.T) {
	bodies := map[string]string{
		"job diferente":           strings.Replace(failedSnapshotJSON, `"jobId":" job-42 "`, `"jobId":"other"`, 1),
		"tentativa vazia":         strings.Replace(failedSnapshotJSON, `"attemptId":"attempt-3"`, `"attemptId":" "`, 1),
		"instante ausente":        strings.Replace(failedSnapshotJSON, `,"recordedAt":"2026-11-28T12:05:01Z"`, "", 1),
		"instante inválido":       strings.Replace(failedSnapshotJSON, "2026-11-28T12:05:01Z", "ontem", 1),
		"código vazio":            strings.Replace(failedSnapshotJSON, "attempts_exhausted", "", 1),
		"mensagem vazia":          strings.Replace(failedSnapshotJSON, "Limite de tentativas atingido.", "", 1),
		"falha ausente":           `{"kind":"failed","jobId":" job-42 ","attemptId":"attempt-3","recordedAt":"2026-11-28T12:05:01Z"}`,
		"resultado contraditório": strings.TrimSuffix(failedSnapshotJSON, "}") + `,"result":` + resultJSON + `}`,
		"lease contraditório":     strings.TrimSuffix(failedSnapshotJSON, "}") + `,"leaseExpiresAt":"2026-11-28T12:06:00Z"}`,
		"job ativo contraditório": strings.TrimSuffix(failedSnapshotJSON, "}") + `,"job":{}}`,
	}
	for name, body := range bodies {
		for _, operation := range []string{"reserve", "lookup"} {
			t.Run(name+"/"+operation, func(t *testing.T) {
				_, client := stubClient(t, jsonReply(body))
				s, _ := coordination.NewSupervisor(client)
				var err error
				if operation == "reserve" {
					_, err = s.Reserve(context.Background(), application.ExecutionRequest{JobID: jobID, AcquisitionKey: acquisitionKey})
				} else {
					_, err = s.Lookup(context.Background(), jobID)
				}
				assertInvalidResponse(t, err)
			})
		}
	}
}

func TestSupervisorBridgesTerminalAndRenewOperations(t *testing.T) {
	t.Run("concluir", func(t *testing.T) {
		stub, c := stubClient(t, jsonReply(completedJSON))
		s, _ := coordination.NewSupervisor(c)
		if err := s.Complete(context.Background(), sampleResult()); err != nil {
			t.Fatal(err)
		}
		if stub.single(t).Path != "/internal/v1/extraction-coordination/complete" {
			t.Fatal("rota de conclusão inesperada")
		}
	})
	t.Run("renovar", func(t *testing.T) {
		stub, c := stubClient(t, jsonReply(renewJSON))
		s, _ := coordination.NewSupervisor(c)
		expiration, err := s.Renew(context.Background(), jobID, attemptID)
		expected, _ := time.Parse(time.RFC3339Nano, "2026-11-28T12:05:00.000000001Z")
		if err != nil || !expiration.Equal(expected) {
			t.Fatalf("renovação: %v %v", expiration, err)
		}
		if stub.single(t).Path != "/internal/v1/extraction-coordination/renew" {
			t.Fatal("rota de renovação inesperada")
		}
	})
	t.Run("falhar", func(t *testing.T) {
		body := strings.Replace(failedSnapshotJSON, `"kind":"failed",`, "", 1)
		stub, c := stubClient(t, jsonReply(body))
		s, _ := coordination.NewSupervisor(c)
		request := processing.Failure{JobID: jobID, AttemptID: attemptID, Code: "attempts_exhausted", Message: "Limite de tentativas atingido."}
		recorded, err := s.Fail(context.Background(), request)
		if err != nil || recorded.RecordedAt.IsZero() || recorded.JobID != request.JobID || recorded.Code != request.Code {
			t.Fatalf("relato: %+v %v", recorded, err)
		}
		if stub.single(t).Path != "/internal/v1/extraction-coordination/fail" {
			t.Fatal("rota de falha inesperada")
		}
	})
	t.Run("consulta concluída", func(t *testing.T) {
		_, c := stubClient(t, jsonReply(completedJSON))
		s, _ := coordination.NewSupervisor(c)
		out, err := s.Lookup(context.Background(), jobID)
		if err != nil || !out.Accepted || out.Result == nil || *out.Result != sampleResult() {
			t.Fatalf("consulta: %+v %v", out, err)
		}
	})
	t.Run("consulta ativa não aceita", func(t *testing.T) {
		_, c := stubClient(t, jsonReply(renewJSON))
		s, _ := coordination.NewSupervisor(c)
		out, err := s.Lookup(context.Background(), jobID)
		if err != nil || out.Accepted || out.Result != nil || out.Failure != nil {
			t.Fatalf("consulta ativa: %+v %v", out, err)
		}
	})
}
