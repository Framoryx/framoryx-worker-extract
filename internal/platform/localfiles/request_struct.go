package localfiles

import domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"

type request struct {
	operation string
	reference domain.ObjectReference
}
