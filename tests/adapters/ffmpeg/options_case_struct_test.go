package ffmpeg_test

import domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"

type optionsCase struct {
	name    string
	options domain.ExtractionOptions
	want    error
}
