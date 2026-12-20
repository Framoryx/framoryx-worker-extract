package processing

import (
	"context"
	"sync/atomic"
)

type leaseGuard struct {
	stop context.CancelFunc
	done chan signal
	lost atomic.Bool
}
