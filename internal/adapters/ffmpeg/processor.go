package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/logging"
)

var _ application.ArchiveProcessor = (*Processor)(nil)

// New validates the executables and an existing writable workspace root.
func New(config Config) (*Processor, error) {
	if config.MaxInputBytes <= 0 || config.MaxInputBytes == math.MaxInt64 || config.MaxFrames <= 0 || config.MaxFrames == math.MaxInt64 || !filepath.IsAbs(config.Workspace) {
		return nil, ErrInvalidConfig
	}
	executable, err := exec.LookPath(config.Executable)
	if err != nil {
		return nil, ErrInvalidConfig
	}
	probe, err := exec.LookPath(config.ProbeExecutable)
	if err != nil {
		return nil, ErrInvalidConfig
	}
	root, err := filepath.EvalSymlinks(config.Workspace)
	if err != nil {
		return nil, ErrInvalidConfig
	}
	check, err := os.MkdirTemp(root, ".framoryx-check-")
	if err != nil {
		return nil, ErrInvalidConfig
	}
	if err := os.Remove(check); err != nil {
		return nil, ErrInvalidConfig
	}
	config.Executable, err = filepath.Abs(executable)
	if err != nil {
		return nil, ErrInvalidConfig
	}
	config.ProbeExecutable, err = filepath.Abs(probe)
	if err != nil {
		return nil, ErrInvalidConfig
	}
	config.Workspace = root
	return &Processor{config: config}, nil
}

// Process extracts frames and returns a stream whose Close releases its workspace.
func (p *Processor) Process(ctx context.Context, source io.Reader, options domain.ExtractionOptions) (archive application.ProcessedArchive, err error) {
	if ctx == nil || source == nil {
		return archive, ErrInvalidSource
	}
	if err = options.Validate(); err != nil {
		return archive, err
	}
	if err = ctx.Err(); err != nil {
		return archive, err
	}
	started := time.Now()
	slog.DebugContext(ctx, "Processamento do vídeo iniciado", logging.Event("video.processing.started"))
	workspace := ""
	defer func() {
		if err != nil {
			if workspace != "" {
				err = errors.Join(err, os.RemoveAll(workspace))
			}
			archive = application.ProcessedArchive{}
			slog.ErrorContext(ctx, "Falha no processamento do vídeo", logging.Event("video.processing.failed"), logging.Outcome(logging.OutcomeFailure), logging.Duration(time.Since(started)), logging.Error(publicError(err)))
		}
	}()
	workspace, err = os.MkdirTemp(p.config.Workspace, "framoryx-extraction-")
	if err != nil {
		return archive, fmt.Errorf("preparar arquivos temporários: %w", errors.Join(ErrProcessing, err))
	}
	input, err := p.copySource(ctx, workspace, source)
	if err != nil {
		return archive, err
	}
	bounds, err := p.probe(ctx, input, options)
	if err != nil {
		return archive, err
	}
	count, err := p.extract(ctx, input, workspace, options, bounds)
	if err != nil {
		return archive, err
	}
	file, err := packageFrames(ctx, workspace, options.ImageFormat)
	if err != nil {
		return archive, err
	}
	if err := ctx.Err(); err != nil {
		return archive, errors.Join(err, file.Close())
	}
	archive = application.ProcessedArchive{
		Body:               &archiveBody{file: file, workspace: workspace},
		FrameCount:         count,
		ProcessingDuration: time.Since(started),
	}
	slog.InfoContext(ctx, "Processamento do vídeo concluído", logging.Event("video.processing.succeeded"), logging.Outcome(logging.OutcomeSuccess), logging.Duration(archive.ProcessingDuration), slog.Int64("frame_count", count))
	return archive, nil
}

func (p *Processor) copySource(ctx context.Context, workspace string, source io.Reader) (string, error) {
	path := filepath.Join(workspace, "source.video")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", errors.Join(ErrProcessing, err)
	}
	size, copyErr := io.Copy(file, io.LimitReader(contextReader{ctx: ctx, reader: source}, p.config.MaxInputBytes+1))
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return "", errors.Join(ErrProcessing, err)
	}
	if size > p.config.MaxInputBytes {
		return "", ErrResourceLimit
	}
	if size == 0 {
		return "", ErrInvalidSource
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return path, nil
}

func publicError(err error) error {
	for _, candidate := range []error{context.Canceled, context.DeadlineExceeded, ErrResourceLimit, ErrEmptySegment, ErrInvalidSource} {
		if errors.Is(err, candidate) {
			return candidate
		}
	}
	return ErrProcessing
}
