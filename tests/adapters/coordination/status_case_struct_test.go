package coordination_test

import "github.com/Framoryx/framoryx-worker-extract/internal/adapters/coordination"

type statusCase struct {
	name        string
	reply       stubReply
	code        coordination.ProblemCode
	rejected    bool
	uncertain   bool
	unavailable bool
	obsolete    bool
}
