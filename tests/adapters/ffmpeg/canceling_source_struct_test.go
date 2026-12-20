package ffmpeg_test

import "context"

type cancelingSource struct {
	cancel context.CancelFunc
}
