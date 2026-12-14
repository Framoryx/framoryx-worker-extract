package localstorage_test

import (
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

type fixtureCoordinator struct {
	assignment application.Assignment
	accepted   *domain.ExtractionResult
}
