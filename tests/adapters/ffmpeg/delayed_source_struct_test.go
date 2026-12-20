package ffmpeg_test

import (
	"io"
	"time"
)

type delayedSource struct {
	reader  io.Reader
	delay   time.Duration
	delayed bool
}
