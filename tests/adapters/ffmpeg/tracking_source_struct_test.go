package ffmpeg_test

import (
	"io"
	"sync/atomic"
)

type trackingSource struct {
	reader io.Reader
	reads  atomic.Int64
	closed atomic.Bool
}
