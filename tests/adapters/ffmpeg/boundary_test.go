package ffmpeg_test

import (
	"fmt"
	"testing"
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func framesInWindow(rate int, start, end time.Duration) []int {
	var indices []int
	for index := 0; ; index++ {
		position := time.Duration(index) * time.Second
		if position >= end*time.Duration(rate) {
			return indices
		}
		if position >= start*time.Duration(rate) {
			indices = append(indices, index)
		}
	}
}

func TestRealProcessKeepsDecimalBoundariesExact(t *testing.T) {
	tools := realTools(t)
	const duration = 1200 * time.Millisecond
	boundaries := []time.Duration{0, 100 * time.Millisecond, 300 * time.Millisecond, 700 * time.Millisecond, time.Second, duration}
	for _, rate := range []int{10, 30} {
		segments := make([]domain.VideoSegment, 0, len(boundaries)-1)
		expected := make([][]int, 0, len(boundaries)-1)
		for index := 1; index < len(boundaries); index++ {
			segments = append(segments, segment(boundaries[index-1], boundaries[index]))
			expected = append(expected, framesInWindow(rate, boundaries[index-1], boundaries[index]))
		}
		frames := int(duration.Seconds() * float64(rate))
		cases := []selectionCase{
			{name: "todos os frames em fronteiras decimais", options: allFrames(domain.ImageFormatPNG, segments...), want: expected},
			{name: "amostragem a cada 0,1 s", options: sampling(domain.ImageFormatPNG, 100*time.Millisecond, segment(0, duration)), want: [][]int{stepped(0, frames-1, rate/10)}},
			{name: "amostragem a cada 0,3 s", options: sampling(domain.ImageFormatPNG, 300*time.Millisecond, segment(0, duration)), want: [][]int{stepped(0, frames-1, 3*rate/10)}},
			{name: "amostragem iniciando em 0,7 s", options: sampling(domain.ImageFormatPNG, 100*time.Millisecond, segment(700*time.Millisecond, duration)), want: [][]int{stepped(7*rate/10, frames-1, rate/10)}},
		}
		for _, container := range containerCases() {
			t.Run(fmt.Sprintf("%s %d fps", container.name, rate), func(t *testing.T) {
				runSelectionCases(t, tools, constantRateVideo(t, tools, container, frames, rate), cases)
			})
		}
	}
}
