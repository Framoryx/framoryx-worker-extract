package ffmpeg_test

import "time"

type videoFixture struct {
	data       []byte
	timestamps []time.Duration
}
