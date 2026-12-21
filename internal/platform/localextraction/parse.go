package localextraction

import (
	"errors"
	"flag"
	"io"
	"path/filepath"
	"strings"
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func parse(args []string) (request, error) {
	var command request
	flags := flag.NewFlagSet("local-extract", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	bindReference(flags, "source", &command.source)
	bindReference(flags, "archive", &command.archive)
	mode := flags.String("mode", "", "")
	format := flags.String("image-format", "", "")
	flags.DurationVar(&command.options.FrameInterval, "frame-interval", 0, "")
	flags.Func("segment", "", func(value string) error {
		segment, err := parseSegment(value)
		if err == nil {
			command.options.Segments = append(command.options.Segments, segment)
		}
		return err
	})
	flags.StringVar(&command.processor.Executable, "ffmpeg", "ffmpeg", "")
	flags.StringVar(&command.processor.ProbeExecutable, "ffprobe", "ffprobe", "")
	flags.StringVar(&command.processor.Workspace, "workspace", "", "")
	flags.Int64Var(&command.processor.MaxInputBytes, "max-input-bytes", 0, "")
	flags.Int64Var(&command.processor.MaxFrames, "max-frames", 0, "")
	flags.DurationVar(&command.timeout, "timeout", 0, "")
	if err := flags.Parse(args); err != nil {
		return command, errors.Join(ErrInvalidCommand, err)
	}
	if flags.NArg() != 0 {
		return command, ErrInvalidCommand
	}
	command.options.Mode = domain.ExtractionMode(*mode)
	command.options.ImageFormat = domain.ImageFormat(*format)
	if err := command.validate(); err != nil {
		return command, errors.Join(ErrInvalidCommand, err)
	}
	return command, nil
}

func bindReference(flags *flag.FlagSet, prefix string, reference *domain.ObjectReference) {
	flags.StringVar(&reference.Bucket, prefix+"-bucket", "", "")
	flags.StringVar(&reference.Key, prefix+"-key", "", "")
	flags.StringVar(&reference.VersionID, prefix+"-version", "", "")
}

func parseSegment(value string) (domain.VideoSegment, error) {
	start, end, ok := strings.Cut(value, ":")
	if !ok {
		return domain.VideoSegment{}, ErrInvalidCommand
	}
	first, firstErr := time.ParseDuration(start)
	last, lastErr := time.ParseDuration(end)
	return domain.VideoSegment{Start: first, End: last}, errors.Join(firstErr, lastErr)
}

func (r request) validate() error {
	if err := r.source.Validate(); err != nil {
		return err
	}
	if err := r.archive.Validate(); err != nil {
		return err
	}
	if err := r.options.Validate(); err != nil {
		return err
	}
	if r.timeout <= 0 || r.processor.MaxInputBytes <= 0 || r.processor.MaxFrames <= 0 || !filepath.IsAbs(r.processor.Workspace) {
		return ErrInvalidCommand
	}
	return nil
}
