package ffmpeg_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

const cancellationBudget = 10 * time.Second

func validOptions() domain.ExtractionOptions {
	return allFrames(domain.ImageFormatPNG, segment(0, time.Second))
}

func TestProcessRejectsInvalidOptionsWithoutReadingSource(t *testing.T) {
	valid := validOptions()
	cases := []optionsCase{
		{name: "modo desconhecido", options: domain.ExtractionOptions{Mode: "outro", ImageFormat: domain.ImageFormatPNG, Segments: valid.Segments}, want: domain.ErrInvalidMode},
		{name: "amostragem sem intervalo", options: domain.ExtractionOptions{Mode: domain.ExtractionModeSampling, ImageFormat: domain.ImageFormatPNG, Segments: valid.Segments}, want: domain.ErrInvalidInterval},
		{name: "todos os frames com intervalo", options: domain.ExtractionOptions{Mode: domain.ExtractionModeAllFrames, FrameInterval: time.Second, ImageFormat: domain.ImageFormatPNG, Segments: valid.Segments}, want: domain.ErrInvalidInterval},
		{name: "formato desconhecido", options: domain.ExtractionOptions{Mode: domain.ExtractionModeAllFrames, ImageFormat: "gif", Segments: valid.Segments}, want: domain.ErrInvalidImageFormat},
		{name: "sem trechos", options: allFrames(domain.ImageFormatPNG), want: domain.ErrInvalidSegments},
		{name: "trecho vazio", options: allFrames(domain.ImageFormatPNG, segment(time.Second, time.Second)), want: domain.ErrInvalidSegments},
		{name: "trechos sobrepostos", options: allFrames(domain.ImageFormatPNG, segment(0, 2*time.Second), segment(time.Second, 3*time.Second)), want: domain.ErrInvalidSegments},
	}
	tools, ffmpegPID, ffprobePID := fakeTools(t, fakeModeFail, fakeModeFail)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workspace := t.TempDir()
			processor := newProcessor(t, baseConfig(tools, workspace))
			source := newTrackingSource([]byte("vídeo"))
			archive, err := processor.Process(context.Background(), source, tc.options)
			assertFailure(t, archive, err, tc.want, workspace, source)
			if source.reads.Load() != 0 {
				t.Fatal("origem lida apesar de opções inválidas")
			}
		})
	}
	assertNotInvoked(t, ffmpegPID, ffprobePID)
}

func TestProcessRejectsMissingSource(t *testing.T) {
	tools, _, _ := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	archive, err := processor.Process(context.Background(), nil, validOptions())
	assertFailure(t, archive, err, ffmpeg.ErrInvalidSource, workspace, nil)
}

func TestProcessStopsBeforeReadingWhenContextIsCanceled(t *testing.T) {
	tools, ffmpegPID, ffprobePID := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	source := newTrackingSource([]byte("vídeo"))
	archive, err := processor.Process(ctx, source, validOptions())
	assertFailure(t, archive, err, context.Canceled, workspace, source)
	if source.reads.Load() != 0 {
		t.Fatal("origem lida com contexto cancelado")
	}
	assertNotInvoked(t, ffmpegPID, ffprobePID)
}

func TestProcessEnforcesInputLimitBeforeProbing(t *testing.T) {
	tools, ffmpegPID, ffprobePID := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	config := baseConfig(tools, workspace)
	config.MaxInputBytes = 8
	processor := newProcessor(t, config)
	source := newTrackingSource(bytes.Repeat([]byte{1}, 9))
	archive, err := processor.Process(context.Background(), source, validOptions())
	assertFailure(t, archive, err, ffmpeg.ErrResourceLimit, workspace, source)
	assertNotInvoked(t, ffmpegPID, ffprobePID)
}

func TestProcessAcceptsSourceExactlyAtInputLimit(t *testing.T) {
	tools, _, ffprobePID := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	config := baseConfig(tools, workspace)
	config.MaxInputBytes = 8
	processor := newProcessor(t, config)
	source := newTrackingSource(bytes.Repeat([]byte{1}, 8))
	archive, err := processor.Process(context.Background(), source, validOptions())
	if errors.Is(err, ffmpeg.ErrResourceLimit) {
		t.Fatal("origem no limite exato rejeitada por limite")
	}
	assertFailure(t, archive, err, ffmpeg.ErrInvalidSource, workspace, source)
	assertFakeInvokedAndStopped(t, ffprobePID)
}

func TestProcessRejectsEmptySource(t *testing.T) {
	tools, ffmpegPID, ffprobePID := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	source := newTrackingSource(nil)
	archive, err := processor.Process(context.Background(), source, validOptions())
	assertFailure(t, archive, err, ffmpeg.ErrInvalidSource, workspace, source)
	assertNotInvoked(t, ffmpegPID, ffprobePID)
}

func TestProcessPropagatesSourceReadFailure(t *testing.T) {
	tools, _, _ := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	readErr := errors.New("falha de leitura simulada")
	archive, err := processor.Process(context.Background(), failingSource{err: readErr}, validOptions())
	assertFailure(t, archive, err, readErr, workspace, nil)
}

func TestProcessStopsCopyWhenContextIsCanceled(t *testing.T) {
	tools, ffmpegPID, ffprobePID := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	archive, err := processor.Process(ctx, cancelingSource{cancel: cancel}, validOptions())
	assertFailure(t, archive, err, context.Canceled, workspace, nil)
	assertNotInvoked(t, ffmpegPID, ffprobePID)
}

func TestProcessReportsProbeFailureAsInvalidSource(t *testing.T) {
	tools, ffmpegPID, ffprobePID := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	source := newTrackingSource([]byte("não é um vídeo"))
	archive, err := processor.Process(context.Background(), source, validOptions())
	assertFailure(t, archive, err, ffmpeg.ErrInvalidSource, workspace, source)
	assertFakeInvokedAndStopped(t, ffprobePID)
	assertNotInvoked(t, ffmpegPID)
}

func TestProcessStopsHungProbeOnCancellation(t *testing.T) {
	tools, ffmpegPID, ffprobePID := fakeTools(t, fakeModeFail, fakeModeHang)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	source := newTrackingSource([]byte("vídeo"))
	archive, err := cancelAfterToolStarts(t, processor, source, validOptions(), ffprobePID)
	assertFailure(t, archive, err, context.Canceled, workspace, source)
	assertFakeInvokedAndStopped(t, ffprobePID)
	assertNotInvoked(t, ffmpegPID)
}

func TestProcessFailsWhenProbeDisappearsAfterConfiguration(t *testing.T) {
	tools, _, _ := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	if err := os.Remove(tools.ffprobe); err != nil {
		t.Fatal(err)
	}
	source := newTrackingSource([]byte("vídeo"))
	archive, err := processor.Process(context.Background(), source, validOptions())
	if err == nil {
		t.Fatal("processamento sem ffprobe não falhou")
	}
	if !errors.Is(err, ffmpeg.ErrProcessing) && !errors.Is(err, ffmpeg.ErrInvalidSource) {
		t.Fatalf("erro = %v, esperado ErrProcessing ou ErrInvalidSource", err)
	}
	assertFailure(t, archive, err, err, workspace, source)
}
