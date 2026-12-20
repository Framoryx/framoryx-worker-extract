package processing

import (
	"strings"
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func validateReservation(reservation Reservation, jobID string, margin time.Duration) (Outcome, error) {
	assignment := reservation.Assignment
	if assignment.Completed != nil || reservation.Failure != nil {
		if assignment.Job != nil || assignment.Destination != (domain.ObjectReference{}) || !reservation.LeaseExpiresAt.IsZero() {
			return Outcome{}, ErrInvalidReservation
		}
		return validateOutcome(Outcome{Accepted: true, Result: assignment.Completed, Failure: reservation.Failure}, jobID)
	}
	job := assignment.Job
	if job == nil || job.ID != jobID || job.Validate() != nil || assignment.Destination.Validate() != nil {
		return Outcome{}, ErrInvalidReservation
	}
	if job.Source.Object.Bucket == assignment.Destination.Bucket && job.Source.Object.Key == assignment.Destination.Key {
		return Outcome{}, ErrInvalidReservation
	}
	if !reservation.LeaseExpiresAt.Add(-margin).After(time.Now()) {
		return Outcome{}, ErrInvalidReservation
	}
	return Outcome{}, nil
}

func validateOutcome(outcome Outcome, jobID string) (Outcome, error) {
	if !outcome.Accepted {
		if outcome.Result != nil || outcome.Failure != nil {
			return Outcome{}, ErrInvalidReservation
		}
		return Outcome{}, nil
	}
	if (outcome.Result == nil) == (outcome.Failure == nil) {
		return Outcome{}, ErrInvalidReservation
	}
	if outcome.Result != nil && (outcome.Result.JobID != jobID || outcome.Result.Validate() != nil) {
		return Outcome{}, ErrInvalidReservation
	}
	if f := outcome.Failure; f != nil && (f.JobID != jobID || strings.TrimSpace(f.AttemptID) == "" ||
		strings.TrimSpace(f.Code) == "" || strings.TrimSpace(f.Message) == "" || f.RecordedAt.IsZero()) {
		return Outcome{}, ErrInvalidReservation
	}
	return outcome, nil
}
