package processing

import "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"

// Handler executes one delivery while supervising its lease and final outcome.
type Handler struct {
	config      Config
	coordinator Coordinator
	sources     extraction.SourceStorage
	processor   extraction.ArchiveProcessor
	archives    extraction.ArchiveStorage
}
