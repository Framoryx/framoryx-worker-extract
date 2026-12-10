package coordination

import (
	"fmt"
	"net/http"

	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
)

// Error returns a Portuguese description without payload or remote detail.
func (e *Error) Error() string {
	message := "coordenação " + e.Operation
	if e.StatusCode != 0 {
		message += fmt.Sprintf(": status HTTP %d", e.StatusCode)
	}
	if e.Code != "" {
		message += fmt.Sprintf(" (%s)", e.Code)
	}
	if e.Uncertain {
		message += ": resultado incerto"
	} else {
		message += ": rejeitada"
	}
	return message
}

// Unwrap returns the local cause, such as a transport, context or validation error.
func (e *Error) Unwrap() error {
	return e.cause
}

// Is maps the HTTP status and validated problem code to sentinel errors.
func (e *Error) Is(target error) bool {
	switch target {
	case ErrOutcomeUncertain:
		return e.Uncertain
	case ErrRejected:
		return e.rejected()
	case application.ErrAttemptUnavailable:
		return e.conflict() && (e.Code == CodeAttemptUnavailable || e.Code == CodeJobNotEligible)
	case application.ErrAttemptObsolete:
		return e.conflict() && e.Code == CodeAttemptObsolete
	default:
		return false
	}
}

func (e *Error) rejected() bool {
	return !e.Uncertain && e.StatusCode >= http.StatusBadRequest && e.StatusCode < http.StatusInternalServerError
}

func (e *Error) conflict() bool {
	return e.rejected() && e.StatusCode == http.StatusConflict
}
