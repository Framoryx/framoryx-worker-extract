package ffmpeg_test

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	fixtureTimeout   = time.Minute
	fixtureTolerance = time.Millisecond
)

func containerCases() []containerCase {
	return []containerCase{
		{name: "Matroska FFV1", extension: "mkv", codec: "ffv1"},
		{name: "MP4 MPEG-4", extension: "mp4", codec: "mpeg4"},
		{name: "AVI MPEG-4", extension: "avi", codec: "mpeg4"},
	}
}

func matroskaCase() containerCase {
	return containerCases()[0]
}

func writeIndexedFrames(t *testing.T, directory string, count int) []string {
	t.Helper()
	names := make([]string, 0, count)
	for index := range count {
		name := fmt.Sprintf("frame-%03d.png", index)
		file, err := os.Create(filepath.Join(directory, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, indexedFrame(index)); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

func encoderArgs(container containerCase, output string) []string {
	return []string{"-fps_mode", "passthrough", "-c:v", container.codec, "-q:v", "1", "-pix_fmt", "yuv420p", "-an", output}
}

func constantRateVideo(t *testing.T, tools toolPaths, container containerCase, count, framesPerSecond int) videoFixture {
	t.Helper()
	return encodedVideo(t, tools, videoSpec{container: container, frames: count, rate: framesPerSecond})
}

func encodedVideo(t *testing.T, tools toolPaths, spec videoSpec) videoFixture {
	t.Helper()
	directory := t.TempDir()
	writeIndexedFrames(t, directory, spec.frames)
	output := filepath.Join(directory, "video."+spec.container.extension)
	args := []string{"-hide_banner", "-nostdin", "-v", "error"}
	if spec.rotation != 0 {
		args = append(args, "-noautorotate", "-display_rotation", strconv.Itoa(spec.rotation))
	}
	args = append(args, "-framerate", strconv.Itoa(spec.rate), "-i", filepath.Join(directory, "frame-%03d.png"))
	if spec.offset != 0 {
		args = append(args, "-output_ts_offset", fmt.Sprintf("%.6f", spec.offset.Seconds()))
	}
	runTool(t, tools.ffmpeg, append(args, encoderArgs(spec.container, output)...)...)
	timestamps := make([]time.Duration, spec.frames)
	for index := range timestamps {
		timestamps[index] = spec.offset + time.Duration(index)*time.Second/time.Duration(spec.rate)
	}
	if spec.rotation != 0 {
		assertDisplayRotation(t, tools, output, spec.rotation)
	}
	return loadFixture(t, tools, output, timestamps)
}

func assertDisplayRotation(t *testing.T, tools toolPaths, path string, rotation int) {
	t.Helper()
	output := runTool(t, tools.ffprobe, "-hide_banner", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream_side_data=rotation", "-of", "csv=p=0", path)
	got, err := strconv.Atoi(strings.TrimSpace(strings.Trim(strings.TrimSpace(output), ",")))
	if err != nil {
		t.Fatalf("rotação da fixture ilegível %q: %v", output, err)
	}
	if normalizedRotation(got) != normalizedRotation(rotation) {
		t.Fatalf("fixture com rotação %d, esperado %d", got, rotation)
	}
}

func normalizedRotation(degrees int) int {
	return ((degrees % 360) + 360) % 360
}

func variableRateVideo(t *testing.T, tools toolPaths, container containerCase, durations []time.Duration) videoFixture {
	t.Helper()
	directory := t.TempDir()
	names := writeIndexedFrames(t, directory, len(durations))
	var playlist strings.Builder
	playlist.WriteString("ffconcat version 1.0\n")
	timestamps := make([]time.Duration, len(durations))
	var elapsed time.Duration
	for index, name := range names {
		timestamps[index] = elapsed
		elapsed += durations[index]
		fmt.Fprintf(&playlist, "file %s\noption framerate 1000\nduration %.6f\n", name, durations[index].Seconds())
	}
	list := filepath.Join(directory, "frames.ffconcat")
	if err := os.WriteFile(list, []byte(playlist.String()), 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(directory, "video."+container.extension)
	args := []string{"-hide_banner", "-nostdin", "-v", "error", "-f", "concat", "-safe", "0", "-i", list, "-enc_time_base", "1:1000"}
	runTool(t, tools.ffmpeg, append(args, encoderArgs(container, output)...)...)
	return loadFixture(t, tools, output, timestamps)
}

func loadFixture(t *testing.T, tools toolPaths, path string, want []time.Duration) videoFixture {
	t.Helper()
	output := runTool(t, tools.ffprobe, "-hide_banner", "-v", "error", "-select_streams", "v:0", "-show_entries", "frame=best_effort_timestamp_time", "-of", "csv=p=0", path)
	lines := strings.Fields(strings.TrimSpace(output))
	if len(lines) != len(want) {
		t.Fatalf("fixture com %d frames, esperado %d: %q", len(lines), len(want), output)
	}
	for index, line := range lines {
		got, err := time.ParseDuration(strings.TrimSuffix(line, ",") + "s")
		if err != nil {
			t.Fatalf("timestamp da fixture ilegível %q: %v", line, err)
		}
		if difference := got - want[index]; difference > fixtureTolerance || difference < -fixtureTolerance {
			t.Fatalf("frame %d da fixture em %v, esperado %v", index, got, want[index])
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return videoFixture{data: data, timestamps: want}
}

func runTool(t *testing.T, executable string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), fixtureTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, executable, args...)
	var stderr strings.Builder
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		t.Fatalf("%s %v: %v: %s", filepath.Base(executable), args, err, stderr.String())
	}
	return string(output)
}
