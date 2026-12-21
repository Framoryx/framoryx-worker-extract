package ffmpeg_test

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func sampling(format domain.ImageFormat, interval time.Duration, segments ...domain.VideoSegment) domain.ExtractionOptions {
	return domain.ExtractionOptions{Mode: domain.ExtractionModeSampling, FrameInterval: interval, ImageFormat: format, Segments: segments}
}

func stepped(first, last, step int) []int {
	indices := make([]int, 0, (last-first)/step+1)
	for index := first; index <= last; index += step {
		indices = append(indices, index)
	}
	return indices
}

func variableRateDurations() []time.Duration {
	return []time.Duration{frameStep, 4 * frameStep, frameStep, frameStep, 2 * frameStep}
}

func runSelectionCases(t *testing.T, tools toolPaths, fixture videoFixture, cases []selectionCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workspace := t.TempDir()
			processor := newProcessor(t, baseConfig(tools, workspace))
			archive, err := processor.Process(processContext(t), bytes.NewReader(fixture.data), tc.options)
			if err != nil {
				t.Fatalf("processamento falhou: %v", err)
			}
			entries := consumeArchive(t, archive, tc.options.ImageFormat, workspace)
			assertEntries(t, entries, expectedEntries(tc.options.ImageFormat, tc.want...))
		})
	}
}

func runFailureCases(t *testing.T, tools toolPaths, fixture videoFixture, cases map[string]domain.ExtractionOptions, want error) {
	t.Helper()
	for name, options := range cases {
		t.Run(name, func(t *testing.T) {
			workspace := t.TempDir()
			processor := newProcessor(t, baseConfig(tools, workspace))
			source := newTrackingSource(fixture.data)
			archive, err := processor.Process(processContext(t), source, options)
			assertFailure(t, archive, err, want, workspace, source)
		})
	}
}

func TestRealSamplingSelectsFirstFrameAtOrAfterEachTarget(t *testing.T) {
	tools := realTools(t)
	whole := segment(0, fixtureFrames*frameStep)
	cases := []selectionCase{
		{name: "intervalo múltiplo da cadência", options: sampling(domain.ImageFormatPNG, 2*frameStep, whole), want: [][]int{stepped(0, 10, 2)}},
		{name: "intervalo não múltiplo da cadência", options: sampling(domain.ImageFormatJPEG, 300*time.Millisecond, whole), want: [][]int{{0, 3, 5, 8, 10}}},
		{name: "intervalo menor que a cadência não repete frames", options: sampling(domain.ImageFormatPNG, 50*time.Millisecond, segment(0, 4*frameStep)), want: [][]int{span(0, 3)}},
		{name: "intervalo maior que o trecho seleciona o primeiro frame", options: sampling(domain.ImageFormatPNG, time.Second, segment(2*frameStep, 4*frameStep)), want: [][]int{{2}}},
		{name: "início do trecho entre frames", options: sampling(domain.ImageFormatPNG, 2*frameStep, segment(frameStep/2, 6*frameStep)), want: [][]int{{1, 3, 5}}},
		{name: "grade reinicia em cada trecho", options: sampling(domain.ImageFormatPNG, 4*frameStep, segment(frameStep, 4*frameStep), segment(5*frameStep, fixtureFrames*frameStep)), want: [][]int{{1}, {5, 9}}},
	}
	for _, container := range containerCases() {
		t.Run(container.name, func(t *testing.T) {
			runSelectionCases(t, tools, constantRateVideo(t, tools, container, fixtureFrames, fixtureRate), cases)
		})
	}
}

func TestRealSamplingHandlesVariableFrameRate(t *testing.T) {
	tools := realTools(t)
	end := 7 * frameStep
	cases := []selectionCase{
		{name: "alvos sem frame próprio usam o próximo frame uma única vez", options: sampling(domain.ImageFormatPNG, frameStep, segment(0, end)), want: [][]int{span(0, 3)}},
		{name: "intervalo maior que a cadência", options: sampling(domain.ImageFormatPNG, 2*frameStep, segment(0, end)), want: [][]int{{0, 2, 3}}},
		{name: "todos os frames do intervalo variável", options: allFrames(domain.ImageFormatPNG, segment(0, end)), want: [][]int{span(0, 3)}},
	}
	for _, container := range containerCases()[:2] {
		t.Run(container.name, func(t *testing.T) {
			runSelectionCases(t, tools, variableRateVideo(t, tools, container, variableRateDurations()), cases)
		})
	}
}

func TestRealProcessRejectsSegmentsBeyondVideoEnd(t *testing.T) {
	tools := realTools(t)
	videoEnd := fixtureFrames * frameStep
	cases := map[string]domain.ExtractionOptions{
		"trecho inteiro após o fim":            allFrames(domain.ImageFormatPNG, segment(videoEnd+frameStep, videoEnd+time.Second)),
		"trecho iniciando exatamente no fim":   allFrames(domain.ImageFormatPNG, segment(videoEnd, videoEnd+frameStep)),
		"trecho parcial ultrapassando o fim":   allFrames(domain.ImageFormatPNG, segment(videoEnd-2*frameStep, videoEnd+frameStep)),
		"amostragem parcial após o fim":        sampling(domain.ImageFormatPNG, frameStep, segment(videoEnd-frameStep, videoEnd+time.Millisecond)),
		"segundo trecho além do fim":           allFrames(domain.ImageFormatJPEG, segment(0, 4*frameStep), segment(10*frameStep, videoEnd+time.Second)),
		"fim do vídeo medido por frames reais": allFrames(domain.ImageFormatPNG, segment(0, videoEnd+time.Nanosecond)),
	}
	for _, container := range containerCases() {
		t.Run(container.name, func(t *testing.T) {
			runFailureCases(t, tools, constantRateVideo(t, tools, container, fixtureFrames, fixtureRate), cases, ffmpeg.ErrEmptySegment)
		})
	}
}

func TestRealProcessRejectsSegmentsWithoutFrames(t *testing.T) {
	tools := realTools(t)
	gap := segment(2*frameStep, 4*frameStep)
	cases := map[string]domain.ExtractionOptions{
		"todos os frames em lacuna":      allFrames(domain.ImageFormatPNG, gap),
		"amostragem em lacuna":           sampling(domain.ImageFormatPNG, frameStep, gap),
		"lacuna após trecho com frames":  allFrames(domain.ImageFormatPNG, segment(0, 2*frameStep), gap),
		"trecho curto entre dois frames": allFrames(domain.ImageFormatPNG, segment(frameStep+time.Millisecond, 2*frameStep)),
		"lacuna com saída JPEG":          allFrames(domain.ImageFormatJPEG, gap),
		"amostragem JPEG em lacuna":      sampling(domain.ImageFormatJPEG, frameStep, gap),
	}
	for _, container := range containerCases()[:2] {
		t.Run(container.name, func(t *testing.T) {
			runFailureCases(t, tools, variableRateVideo(t, tools, container, variableRateDurations()), cases, ffmpeg.ErrEmptySegment)
		})
	}
}

func TestRealProcessMeasuresTimeFromFirstPresentedFrame(t *testing.T) {
	tools := realTools(t)
	const offset = 5 * time.Second
	cases := []selectionCase{
		{name: "todos os frames relativos ao primeiro", options: allFrames(domain.ImageFormatPNG, segment(0, 4*frameStep)), want: [][]int{span(0, 3)}},
		{name: "amostragem relativa ao primeiro", options: sampling(domain.ImageFormatPNG, 2*frameStep, segment(2*frameStep, 8*frameStep)), want: [][]int{{2, 4, 6}}},
	}
	for _, container := range containerCases()[:2] {
		t.Run(container.name, func(t *testing.T) {
			fixture := encodedVideo(t, tools, videoSpec{container: container, frames: fixtureFrames, rate: fixtureRate, offset: offset})
			runSelectionCases(t, tools, fixture, cases)
			runFailureCases(t, tools, fixture, map[string]domain.ExtractionOptions{
				"tempo absoluto do container": allFrames(domain.ImageFormatPNG, segment(offset, offset+4*frameStep)),
			}, ffmpeg.ErrEmptySegment)
		})
	}
}

func TestRealProcessAppliesDisplayRotation(t *testing.T) {
	tools := realTools(t)
	for _, container := range containerCases()[:2] {
		for _, rotation := range []int{90, 180, 270} {
			t.Run(fmt.Sprintf("%s %d graus", container.name, rotation), func(t *testing.T) {
				fixture := encodedVideo(t, tools, videoSpec{container: container, frames: fixtureFrames, rate: fixtureRate, rotation: rotation})
				workspace := t.TempDir()
				processor := newProcessor(t, baseConfig(tools, workspace))
				options := allFrames(domain.ImageFormatPNG, segment(0, 4*frameStep))
				archive, err := processor.Process(processContext(t), bytes.NewReader(fixture.data), options)
				if err != nil {
					t.Fatalf("processamento falhou: %v", err)
				}
				width, height := frameWidth, frameHeight
				if rotation != 180 {
					width, height = height, width
				}
				entries := consumeRotatedArchive(t, archive, domain.ImageFormatPNG, workspace, rotation)
				assertEntries(t, entries, expectedSizedEntries(domain.ImageFormatPNG, width, height, span(0, 3)))
			})
		}
	}
}
