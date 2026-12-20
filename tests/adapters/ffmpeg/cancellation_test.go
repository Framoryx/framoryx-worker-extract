package ffmpeg_test

import (
	"context"
	"io"
	"os"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func cancelAfterToolStarts(t *testing.T, processor *ffmpeg.Processor, source io.Reader, options domain.ExtractionOptions, pidFile string) (application.ProcessedArchive, error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan processOutcome, 1)
	go func() {
		archive, err := processor.Process(ctx, source, options)
		result <- processOutcome{archive: archive, err: err}
	}()
	startup := time.NewTimer(30 * time.Second)
	defer startup.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	ready := false
	for !ready {
		select {
		case outcome := <-result:
			if outcome.archive.Body != nil {
				_ = outcome.archive.Body.Close()
			}
			t.Fatalf("processamento terminou antes de iniciar a ferramenta: %v", outcome.err)
		case <-startup.C:
			t.Fatal("ferramenta não iniciou dentro do prazo do teste")
		case <-tick.C:
			data, err := os.ReadFile(pidFile)
			ready = err == nil && len(data) > 0
		}
	}
	cancel()
	stopped := time.NewTimer(cancellationBudget)
	defer stopped.Stop()
	select {
	case outcome := <-result:
		return outcome.archive, outcome.err
	case <-stopped.C:
		t.Fatal("processamento não terminou após cancelar a ferramenta iniciada")
		return application.ProcessedArchive{}, nil
	}
}

func TestProcessHonorsExpiredDeadline(t *testing.T) {
	tools, ffmpegPID, ffprobePID := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	processor := newProcessor(t, baseConfig(tools, workspace))
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	source := newTrackingSource([]byte("vídeo"))
	archive, err := processor.Process(ctx, source, validOptions())
	assertFailure(t, archive, err, context.DeadlineExceeded, workspace, source)
	assertNotInvoked(t, ffmpegPID, ffprobePID)
}
