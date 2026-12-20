package processing

import (
	"context"
	"sync/atomic"
)

type leaseGuard struct {
	stop context.CancelFunc
	done chan struct{}
	lost atomic.Bool
}
