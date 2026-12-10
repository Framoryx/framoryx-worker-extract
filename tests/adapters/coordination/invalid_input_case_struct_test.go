package coordination_test

import (
	"context"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"
)

type invalidInputCase struct {
	name string
	call func(context.Context, *coordination.Client) error
}
