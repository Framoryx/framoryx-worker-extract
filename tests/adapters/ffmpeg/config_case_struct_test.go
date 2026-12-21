package ffmpeg_test

import "github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"

type configCase struct {
	name   string
	change func(config *ffmpeg.Config)
}
