package ffmpeg_test

import "time"

type videoSpec struct {
	container containerCase
	frames    int
	rate      int
	offset    time.Duration
	rotation  int
}
