package processing

import "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"

type assignedCoordinator struct {
	assignment extraction.Assignment
	request    extraction.ExecutionRequest
	delegate   Coordinator
}
