package coordination_test

import "github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"

type configCase struct {
	name   string
	mutate func(*coordination.Config)
}
