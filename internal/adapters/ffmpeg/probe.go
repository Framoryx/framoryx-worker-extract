package ffmpeg

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

const allowedFormats = "mov,matroska,webm,avi"

func inputArgs(input string) []string {
	return []string{"-v", "error", "-protocol_whitelist", "file", "-format_whitelist", allowedFormats, "-i", input}
}

func (p *Processor) probe(ctx context.Context, input string, options domain.ExtractionOptions) (videoBounds, error) {
	var document probeDocument
	err := p.readProbe(ctx, input, []string{"-show_streams", "-show_entries", "stream=time_base:stream_tags=:stream_disposition=:stream_side_data="}, func(decoder *json.Decoder) error {
		return decoder.Decode(&document)
	})
	if err != nil {
		return videoBounds{}, err
	}
	if len(document.Streams) != 1 {
		return videoBounds{}, ErrInvalidSource
	}
	var bounds videoBounds
	if err := bounds.setTimeBase(document.Streams[0].TimeBase); err != nil {
		return bounds, err
	}
	if err := bounds.prepareWindows(options.Segments); err != nil {
		return bounds, err
	}
	err = p.readProbe(ctx, input, []string{"-show_frames", "-show_entries", "frame=best_effort_timestamp,duration,pkt_duration"}, func(decoder *json.Decoder) error {
		var decodeErr error
		bounds, decodeErr = decodeBounds(ctx, decoder, bounds)
		return decodeErr
	})
	if err != nil {
		return videoBounds{}, err
	}
	if !bounds.found || bounds.end <= bounds.origin {
		return videoBounds{}, ErrInvalidSource
	}
	if bounds.origin < 0 && bounds.end > int64(1<<63-1)+bounds.origin {
		return videoBounds{}, ErrInvalidSource
	}
	bounds.end -= bounds.origin
	if bounds.end > 1<<52 || bounds.origin < -(1<<52) || bounds.origin > 1<<52 {
		return videoBounds{}, ErrInvalidSource
	}
	return bounds, nil
}

func (p *Processor) readProbe(ctx context.Context, input string, entries []string, consume func(*json.Decoder) error) error {
	args := append(inputArgs(input), "-select_streams", "v:0")
	args = append(args, entries...)
	args = append(args, "-of", "json")
	cmd := exec.CommandContext(ctx, p.config.ProbeExecutable, args...)
	cmd.WaitDelay = time.Second
	diagnostic := &errorOutput{}
	cmd.Stderr = diagnostic
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ErrProcessing
	}
	if err := cmd.Start(); err != nil {
		return errors.Join(ErrProcessing, ctx.Err())
	}
	decodeErr := consume(json.NewDecoder(stdout))
	if decodeErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if decodeErr != nil || waitErr != nil || diagnostic.seen {
		return ErrInvalidSource
	}
	return nil
}

func decodeBounds(ctx context.Context, decoder *json.Decoder, bounds videoBounds) (videoBounds, error) {
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return bounds, ErrInvalidSource
	}
	foundArray := false
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return bounds, err
		}
		if key != "frames" || foundArray {
			return bounds, ErrInvalidSource
		}
		foundArray = true
		token, err := decoder.Token()
		if err != nil || token != json.Delim('[') {
			return bounds, ErrInvalidSource
		}
		for decoder.More() {
			if err := ctx.Err(); err != nil {
				return bounds, err
			}
			var frame probeFrame
			if err := decoder.Decode(&frame); err != nil {
				return bounds, err
			}
			if err := bounds.add(frame); err != nil {
				return bounds, err
			}
		}
		if token, err = decoder.Token(); err != nil || token != json.Delim(']') {
			return bounds, ErrInvalidSource
		}
	}
	if token, err = decoder.Token(); err != nil || token != json.Delim('}') {
		return bounds, ErrInvalidSource
	}
	if bounds.numerator <= 0 || bounds.denominator <= 0 {
		return bounds, ErrInvalidSource
	}
	if _, err := decoder.Token(); err != io.EOF {
		return bounds, ErrInvalidSource
	}
	return bounds, nil
}

func (b *videoBounds) add(frame probeFrame) error {
	if frame.Timestamp == nil {
		return ErrInvalidSource
	}
	timestamp := *frame.Timestamp
	duration := frame.Duration
	if duration == nil {
		duration = frame.PacketDuration
	}
	if duration == nil || *duration <= 0 || timestamp > int64(1<<63-1)-*duration {
		return ErrInvalidSource
	}
	length := *duration
	if !b.found {
		b.origin, b.last, b.end = timestamp, timestamp, timestamp+length
		b.found = true
	}
	if timestamp < b.last {
		return ErrInvalidSource
	}
	if b.origin < 0 && timestamp > int64(1<<63-1)+b.origin {
		return ErrInvalidSource
	}
	b.markWindow(timestamp - b.origin)
	b.last = timestamp
	if end := timestamp + length; end > b.end {
		b.end = end
	}
	return nil
}

func (b *videoBounds) setTimeBase(value string) error {
	numerator, denominator, found := strings.Cut(value, "/")
	if !found || b.numerator != 0 {
		return ErrInvalidSource
	}
	n, err := strconv.ParseInt(numerator, 10, 64)
	if err != nil || n <= 0 {
		return ErrInvalidSource
	}
	d, err := strconv.ParseInt(denominator, 10, 64)
	if err != nil || d <= 0 {
		return ErrInvalidSource
	}
	b.numerator, b.denominator = n, d
	return nil
}

func (b *videoBounds) prepareWindows(segments []domain.VideoSegment) error {
	for _, segment := range segments {
		start, err := b.tickAtOrAfter(segment.Start)
		if err != nil {
			return ErrEmptySegment
		}
		end, err := b.tickAtOrAfter(segment.End)
		if err != nil {
			return ErrEmptySegment
		}
		b.windows = append(b.windows, frameWindow{start: start, end: end})
	}
	return nil
}

func (b *videoBounds) markWindow(timestamp int64) {
	for b.cursor < len(b.windows) && timestamp >= b.windows[b.cursor].end {
		b.cursor++
	}
	if b.cursor < len(b.windows) && timestamp >= b.windows[b.cursor].start {
		b.windows[b.cursor].found = true
	}
}
