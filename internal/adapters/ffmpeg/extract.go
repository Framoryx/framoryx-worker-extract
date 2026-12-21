package ffmpeg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func (p *Processor) extract(ctx context.Context, input, workspace string, options domain.ExtractionOptions, bounds videoBounds) (int64, error) {
	var count int64
	for index, segment := range options.Segments {
		if !bounds.includes(segment.End) || !bounds.windows[index].found {
			return 0, ErrEmptySegment
		}
		directory := filepath.Join(workspace, fmt.Sprintf("segment-%04d", index+1))
		if err := os.Mkdir(directory, 0700); err != nil {
			return 0, errors.Join(ErrProcessing, err)
		}
		filter, err := selectionFilter(segment, options, bounds)
		if err != nil {
			return 0, err
		}
		if err := p.extractSegment(ctx, input, directory, options.ImageFormat, filter, p.config.MaxFrames-count+1); err != nil {
			return 0, err
		}
		entries, err := os.ReadDir(directory)
		if err != nil {
			return 0, errors.Join(ErrProcessing, err)
		}
		if len(entries) == 0 {
			return 0, ErrEmptySegment
		}
		count += int64(len(entries))
		if count > p.config.MaxFrames {
			return 0, ErrResourceLimit
		}
	}
	if err := os.Remove(input); err != nil {
		return 0, errors.Join(ErrProcessing, err)
	}
	return count, nil
}

func (p *Processor) extractSegment(ctx context.Context, input, directory string, format domain.ImageFormat, filter string, maxFrames int64) error {
	args := []string{"-nostdin", "-n", "-xerror"}
	args = append(args, inputArgs(input)...)
	codec := "png"
	if format == domain.ImageFormatJPEG {
		codec = "mjpeg"
	}
	args = append(args, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf", filter, "-fps_mode", "passthrough", "-c:v", codec, "-threads", "1", "-frames:v", strconv.FormatInt(maxFrames, 10), "-f", "image2", filepath.Join(directory, "frame-%06d."+string(format)))
	cmd := exec.CommandContext(ctx, p.config.Executable, args...)
	cmd.WaitDelay = time.Second
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	err := cmd.Run()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err != nil {
		return ErrProcessing
	}
	return nil
}
