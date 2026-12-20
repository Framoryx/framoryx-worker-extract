package ffmpeg_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

const (
	fixtureRate   = 8
	fixtureFrames = 12
	frameStep     = time.Second / fixtureRate
	processBudget = 2 * time.Minute
)

func processContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), processBudget)
	t.Cleanup(cancel)
	return ctx
}

func TestRealProcessExtractsEveryFrameOfConstantRateVideo(t *testing.T) {
	tools := realTools(t)
	for _, container := range containerCases() {
		fixture := constantRateVideo(t, tools, container, fixtureFrames, fixtureRate)
		for _, format := range []domain.ImageFormat{domain.ImageFormatPNG, domain.ImageFormatJPEG} {
			t.Run(fmt.Sprintf("%s %s", container.name, format), func(t *testing.T) {
				workspace := t.TempDir()
				processor := newProcessor(t, baseConfig(tools, workspace))
				source := newTrackingSource(fixture.data)
				archive, err := processor.Process(processContext(t), source, allFrames(format, segment(0, fixtureFrames*frameStep)))
				if err != nil {
					t.Fatalf("processamento falhou: %v", err)
				}
				if source.closed.Load() {
					t.Fatal("adapter fechou a origem pertencente ao chamador")
				}
				entries := consumeArchive(t, archive, format, workspace)
				assertEntries(t, entries, expectedEntries(format, span(0, fixtureFrames-1)))
			})
		}
	}
}

func TestRealProcessSplitsAdjacentSegmentsAtInclusiveStart(t *testing.T) {
	tools := realTools(t)
	fixture := constantRateVideo(t, tools, matroskaCase(), fixtureFrames, fixtureRate)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	options := allFrames(domain.ImageFormatPNG, segment(0, 4*frameStep), segment(4*frameStep, fixtureFrames*frameStep))
	archive, err := processor.Process(processContext(t), bytes.NewReader(fixture.data), options)
	if err != nil {
		t.Fatalf("processamento falhou: %v", err)
	}
	entries := consumeArchive(t, archive, domain.ImageFormatPNG, workspace)
	assertEntries(t, entries, expectedEntries(domain.ImageFormatPNG, span(0, 3), span(4, fixtureFrames-1)))
}

func TestRealProcessExcludesFramesBetweenSegments(t *testing.T) {
	tools := realTools(t)
	for _, container := range containerCases() {
		t.Run(container.name, func(t *testing.T) {
			fixture := constantRateVideo(t, tools, container, fixtureFrames, fixtureRate)
			workspace := t.TempDir()
			processor := newProcessor(t, baseConfig(tools, workspace))
			options := allFrames(domain.ImageFormatJPEG, segment(2*frameStep, 6*frameStep), segment(8*frameStep, 10*frameStep))
			archive, err := processor.Process(processContext(t), bytes.NewReader(fixture.data), options)
			if err != nil {
				t.Fatalf("processamento falhou: %v", err)
			}
			entries := consumeArchive(t, archive, domain.ImageFormatJPEG, workspace)
			assertEntries(t, entries, expectedEntries(domain.ImageFormatJPEG, span(2, 5), span(8, 9)))
		})
	}
}

func TestRealProcessKeepsVariableRateFramesWithinSegments(t *testing.T) {
	tools := realTools(t)
	durations := []time.Duration{frameStep, 2 * frameStep, frameStep, 4 * frameStep, frameStep}
	for _, container := range containerCases()[:2] {
		t.Run(container.name, func(t *testing.T) {
			fixture := variableRateVideo(t, tools, container, durations)
			workspace := t.TempDir()
			processor := newProcessor(t, baseConfig(tools, workspace))
			options := allFrames(domain.ImageFormatPNG, segment(frameStep, 4*frameStep), segment(4*frameStep, 7*frameStep))
			archive, err := processor.Process(processContext(t), bytes.NewReader(fixture.data), options)
			if err != nil {
				t.Fatalf("processamento falhou: %v", err)
			}
			entries := consumeArchive(t, archive, domain.ImageFormatPNG, workspace)
			assertEntries(t, entries, expectedEntries(domain.ImageFormatPNG, []int{1, 2}, []int{3}))
		})
	}
}

func TestRealProcessRejectsUnsupportedOrInvalidSources(t *testing.T) {
	tools := realTools(t)
	fixtureDirectory := t.TempDir()
	video := constantRateVideo(t, tools, matroskaCase(), fixtureFrames, fixtureRate)
	videoPath := filepath.Join(fixtureDirectory, "video.mkv")
	if err := os.WriteFile(videoPath, video.data, 0600); err != nil {
		t.Fatal(err)
	}
	var image bytes.Buffer
	if err := encodePNG(&image, indexedFrame(1)); err != nil {
		t.Fatal(err)
	}
	sources := map[string][]byte{
		"bytes arbitrários":     bytes.Repeat([]byte("framoryx"), 512),
		"imagem PNG isolada":    image.Bytes(),
		"lista ffconcat":        []byte("ffconcat version 1.0\nfile " + videoPath + "\n"),
		"playlist HLS":          []byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nfile://" + videoPath + "\n#EXT-X-ENDLIST\n"),
		"Matroska sem conteúdo": video.data[:64],
	}
	for name, data := range sources {
		t.Run(name, func(t *testing.T) {
			workspace := t.TempDir()
			processor := newProcessor(t, baseConfig(tools, workspace))
			source := newTrackingSource(data)
			archive, err := processor.Process(processContext(t), source, allFrames(domain.ImageFormatPNG, segment(0, frameStep)))
			assertFailure(t, archive, err, ffmpeg.ErrInvalidSource, workspace, source)
		})
	}
}

func TestRealProcessEnforcesFrameLimit(t *testing.T) {
	tools := realTools(t)
	fixture := constantRateVideo(t, tools, matroskaCase(), fixtureFrames, fixtureRate)
	options := allFrames(domain.ImageFormatPNG, segment(0, 6*frameStep), segment(6*frameStep, fixtureFrames*frameStep))
	t.Run("acima do limite", func(t *testing.T) {
		workspace := t.TempDir()
		config := baseConfig(tools, workspace)
		config.MaxFrames = fixtureFrames - 1
		processor := newProcessor(t, config)
		source := newTrackingSource(fixture.data)
		archive, err := processor.Process(processContext(t), source, options)
		assertFailure(t, archive, err, ffmpeg.ErrResourceLimit, workspace, source)
	})
	t.Run("no limite exato", func(t *testing.T) {
		workspace := t.TempDir()
		config := baseConfig(tools, workspace)
		config.MaxFrames = fixtureFrames
		processor := newProcessor(t, config)
		archive, err := processor.Process(processContext(t), bytes.NewReader(fixture.data), options)
		if err != nil {
			t.Fatalf("processamento no limite exato falhou: %v", err)
		}
		entries := consumeArchive(t, archive, domain.ImageFormatPNG, workspace)
		assertEntries(t, entries, expectedEntries(domain.ImageFormatPNG, span(0, 5), span(6, fixtureFrames-1)))
	})
}

func TestRealProcessIsolatesConcurrentExtractions(t *testing.T) {
	tools := realTools(t)
	fixture := constantRateVideo(t, tools, matroskaCase(), fixtureFrames, fixtureRate)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	const workers = 4
	outcomes := make([]concurrentOutcome, workers)
	var started, finished sync.WaitGroup
	started.Add(workers)
	finished.Add(workers)
	ctx := processContext(t)
	for worker := range workers {
		go func() {
			defer finished.Done()
			first := worker * 2
			options := allFrames(domain.ImageFormatPNG, segment(time.Duration(first)*frameStep, time.Duration(first+3)*frameStep))
			started.Done()
			started.Wait()
			archive, err := processor.Process(ctx, bytes.NewReader(fixture.data), options)
			if err != nil {
				outcomes[worker] = concurrentOutcome{err: err}
				return
			}
			var buffer bytes.Buffer
			_, err = buffer.ReadFrom(archive.Body)
			if closeErr := archive.Body.Close(); err == nil {
				err = closeErr
			}
			outcomes[worker] = concurrentOutcome{data: buffer.Bytes(), count: archive.FrameCount, err: err}
		}()
	}
	finished.Wait()
	for worker, result := range outcomes {
		if result.err != nil {
			t.Fatalf("execução %d falhou: %v", worker, result.err)
		}
		first := worker * 2
		entries := readArchive(t, result.data, domain.ImageFormatPNG)
		assertEntries(t, entries, expectedEntries(domain.ImageFormatPNG, span(first, first+2)))
		if result.count != 3 {
			t.Fatalf("execução %d FrameCount = %d", worker, result.count)
		}
	}
	assertWorkspaceEntries(t, workspace, 0)
}

func TestRealProcessDurationIncludesSourceCopy(t *testing.T) {
	tools := realTools(t)
	fixture := constantRateVideo(t, tools, matroskaCase(), fixtureFrames, fixtureRate)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	const delay = 400 * time.Millisecond
	source := &delayedSource{reader: bytes.NewReader(fixture.data), delay: delay}
	archive, err := processor.Process(processContext(t), source, allFrames(domain.ImageFormatPNG, segment(0, frameStep)))
	if err != nil {
		t.Fatalf("processamento falhou: %v", err)
	}
	if archive.ProcessingDuration < delay {
		_ = archive.Body.Close()
		t.Fatalf("duração %v não inclui a cópia da origem (atraso %v)", archive.ProcessingDuration, delay)
	}
	consumeArchive(t, archive, domain.ImageFormatPNG, workspace)
}

func TestRealProcessReportsExtractionFailure(t *testing.T) {
	tools := realTools(t)
	fixture := constantRateVideo(t, tools, matroskaCase(), fixtureFrames, fixtureRate)
	failing, pidFile := fakeTool(t, "ffmpeg", fakeModeFail)
	workspace := t.TempDir()
	config := baseConfig(tools, workspace)
	config.Executable = failing
	processor := newProcessor(t, config)
	source := newTrackingSource(fixture.data)
	archive, err := processor.Process(processContext(t), source, allFrames(domain.ImageFormatPNG, segment(0, frameStep)))
	assertFailure(t, archive, err, ffmpeg.ErrProcessing, workspace, source)
	assertFakeInvokedAndStopped(t, pidFile)
}

func TestRealProcessStopsHungExtractionOnCancellation(t *testing.T) {
	tools := realTools(t)
	fixture := constantRateVideo(t, tools, matroskaCase(), fixtureFrames, fixtureRate)
	hanging, pidFile := fakeTool(t, "ffmpeg", fakeModeHang)
	workspace := t.TempDir()
	config := baseConfig(tools, workspace)
	config.Executable = hanging
	processor := newProcessor(t, config)
	source := newTrackingSource(fixture.data)
	archive, err := cancelAfterToolStarts(t, processor, source, allFrames(domain.ImageFormatPNG, segment(0, frameStep)), pidFile)
	assertFailure(t, archive, err, context.Canceled, workspace, source)
	assertFakeInvokedAndStopped(t, pidFile)
}
