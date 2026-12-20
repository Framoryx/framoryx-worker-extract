package processing

import (
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
)

// Reservation carries an assignment and lease or a recorded terminal failure.
type Reservation struct {
	Assignment     extraction.Assignment
	LeaseExpiresAt time.Time
	Failure        *Failure
}
