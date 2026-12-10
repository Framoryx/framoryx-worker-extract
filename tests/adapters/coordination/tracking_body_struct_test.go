package coordination_test

import (
	"io"
	"sync/atomic"
)

type trackingBody struct {
	data    io.Reader
	failure error
	closed  atomic.Bool
}
