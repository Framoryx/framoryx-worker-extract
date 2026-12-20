package localextraction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
)

// ErrInvalidCommand indicates invalid local extraction arguments or dependencies.
var ErrInvalidCommand = errors.New("comando de extração local inválido")

// Run processes a locally stored video and writes its archive receipt after cleanup.
func Run(ctx context.Context, args []string, getenv func(string) string, output io.Writer) error {
	if ctx == nil || getenv == nil || output == nil {
		return ErrInvalidCommand
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	command, err := parse(args)
	if err != nil {
		return err
	}
	if getenv("FRAMORYX_PROFILE") != "local" {
		return fmt.Errorf("ative FRAMORYX_PROFILE=local: %w", errors.Join(ErrInvalidCommand, storageprofile.ErrInvalidProfile))
	}
	execution, cancel := context.WithTimeout(ctx, command.timeout)
	defer cancel()
	processor, err := ffmpeg.New(command.processor)
	if err != nil {
		return errors.Join(ErrInvalidCommand, err)
	}
	result, err := execute(execution, command, getenv, processor)
	if err != nil {
		return err
	}
	if err := execution.Err(); err != nil {
		return err
	}
	if err := json.NewEncoder(output).Encode(result); err != nil {
		return fmt.Errorf("escrever recibo da extração local: %w", err)
	}
	return nil
}

func execute(ctx context.Context, command request, getenv func(string) string, processor *ffmpeg.Processor) (result report, err error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}
	runtime, err := storageprofile.Load(getenv)
	if err != nil {
		if errors.Is(err, storageprofile.ErrInvalidProfile) {
			err = errors.Join(ErrInvalidCommand, err)
		}
		return result, err
	}
	defer closeResource(runtime, "fechar armazenamento local", &err)
	if runtime.Profile != "local" {
		return result, errors.Join(ErrInvalidCommand, storageprofile.ErrInvalidProfile)
	}
	source, err := runtime.Sources.Open(ctx, command.source)
	if err != nil {
		return result, fmt.Errorf("abrir vídeo local: %w", err)
	}
	defer closeResource(source, "fechar vídeo local", &err)
	archive, err := processor.Process(ctx, source, command.options)
	if archive.Body != nil {
		defer closeResource(archive.Body, "fechar ZIP gerado", &err)
	}
	if err != nil {
		return result, err
	}
	receipt, err := runtime.Archives.Store(ctx, command.archive, archive.Body)
	if err != nil {
		return result, fmt.Errorf("armazenar ZIP local: %w", err)
	}
	result = report{
		Bucket: receipt.Object.Bucket, Key: receipt.Object.Key, VersionID: receipt.Object.VersionID,
		FrameCount: archive.FrameCount, ArchiveSizeBytes: receipt.SizeBytes,
		ProcessingDurationMs: archive.ProcessingDuration.Milliseconds(),
	}
	return result, nil
}

func closeResource(resource io.Closer, operation string, result *error) {
	if err := resource.Close(); err != nil {
		*result = errors.Join(*result, fmt.Errorf("%s: %w", operation, err))
	}
}
