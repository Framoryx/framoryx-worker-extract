package ffmpeg_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"testing"
	"time"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

const (
	frameWidth      = 128
	frameHeight     = 96
	indexBits       = 8
	defaultMaxBytes = 64 << 20
	defaultMaxFrame = 10_000
)

func baseConfig(tools toolPaths, workspace string) ffmpeg.Config {
	return ffmpeg.Config{
		Executable:      tools.ffmpeg,
		ProbeExecutable: tools.ffprobe,
		Workspace:       workspace,
		MaxInputBytes:   defaultMaxBytes,
		MaxFrames:       defaultMaxFrame,
	}
}

func fakeTools(t *testing.T, ffmpegMode, ffprobeMode string) (toolPaths, string, string) {
	t.Helper()
	directory := t.TempDir()
	ffmpegPath, ffmpegPID := writeFakeTool(t, directory, "ffmpeg", ffmpegMode)
	ffprobePath, ffprobePID := writeFakeTool(t, directory, "ffprobe", ffprobeMode)
	return toolPaths{ffmpeg: ffmpegPath, ffprobe: ffprobePath}, ffmpegPID, ffprobePID
}

func newProcessor(t *testing.T, config ffmpeg.Config) *ffmpeg.Processor {
	t.Helper()
	processor, err := ffmpeg.New(config)
	if err != nil {
		t.Fatalf("configuração válida rejeitada: %v", err)
	}
	return processor
}

func allFrames(format domain.ImageFormat, segments ...domain.VideoSegment) domain.ExtractionOptions {
	return domain.ExtractionOptions{Mode: domain.ExtractionModeAllFrames, ImageFormat: format, Segments: segments}
}

func segment(start, end time.Duration) domain.VideoSegment {
	return domain.VideoSegment{Start: start, End: end}
}

func assertWorkspaceEntries(t *testing.T, workspace string, want int) {
	t.Helper()
	entries, err := os.ReadDir(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != want {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("workspace com %d entradas, esperado %d: %v", len(entries), want, names)
	}
}

func assertFailure(t *testing.T, archive application.ProcessedArchive, err error, want error, workspace string, source *trackingSource) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("erro = %v, esperado %v", err, want)
	}
	if archive.Body != nil {
		_ = archive.Body.Close()
		t.Fatal("falha retornou Body não nulo")
	}
	assertWorkspaceEntries(t, workspace, 0)
	if source != nil && source.closed.Load() {
		t.Fatal("adapter fechou a origem pertencente ao chamador")
	}
}

func consumeArchive(t *testing.T, archive application.ProcessedArchive, format domain.ImageFormat, workspace string) []archiveEntry {
	t.Helper()
	return consumeRotatedArchive(t, archive, format, workspace, 0)
}

func consumeRotatedArchive(t *testing.T, archive application.ProcessedArchive, format domain.ImageFormat, workspace string, rotation int) []archiveEntry {
	t.Helper()
	if archive.Body == nil {
		t.Fatal("sucesso sem Body")
	}
	assertWorkspaceEntries(t, workspace, 1)
	data, err := io.ReadAll(archive.Body)
	if closeErr := archive.Body.Close(); closeErr != nil {
		t.Fatalf("fechar ZIP: %v", closeErr)
	}
	if err != nil {
		t.Fatalf("ler ZIP: %v", err)
	}
	assertWorkspaceEntries(t, workspace, 0)
	if archive.ProcessingDuration <= 0 {
		t.Fatalf("duração do processamento não positiva: %v", archive.ProcessingDuration)
	}
	entries := readRotatedArchive(t, data, format, rotation)
	if int64(len(entries)) != archive.FrameCount {
		t.Fatalf("FrameCount = %d, ZIP contém %d imagens", archive.FrameCount, len(entries))
	}
	return entries
}

func readArchive(t *testing.T, data []byte, format domain.ImageFormat) []archiveEntry {
	t.Helper()
	return readRotatedArchive(t, data, format, 0)
}

func readRotatedArchive(t *testing.T, data []byte, format domain.ImageFormat, rotation int) []archiveEntry {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("ZIP inválido: %v", err)
	}
	entries := make([]archiveEntry, 0, len(reader.File))
	for _, file := range reader.File {
		content, err := readEntry(file)
		if err != nil {
			t.Fatalf("entrada %s ilegível: %v", file.Name, err)
		}
		picture, err := decodeImage(content, format)
		if err != nil {
			t.Fatalf("entrada %s não é %s válido: %v", file.Name, format, err)
		}
		index, err := frameIndex(undoDisplayRotation(picture, rotation))
		if err != nil {
			t.Fatalf("entrada %s sem índice identificável: %v", file.Name, err)
		}
		bounds := picture.Bounds()
		entries = append(entries, archiveEntry{name: file.Name, index: index, width: bounds.Dx(), height: bounds.Dy()})
	}
	return entries
}

func readEntry(file *zip.File) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	content, err := io.ReadAll(reader)
	return content, errors.Join(err, reader.Close())
}

func decodeImage(content []byte, format domain.ImageFormat) (image.Image, error) {
	switch format {
	case domain.ImageFormatPNG:
		return png.Decode(bytes.NewReader(content))
	case domain.ImageFormatJPEG:
		return jpeg.Decode(bytes.NewReader(content))
	default:
		return nil, fmt.Errorf("formato inesperado %q", format)
	}
}

func expectedEntries(format domain.ImageFormat, segments ...[]int) []archiveEntry {
	return expectedSizedEntries(format, frameWidth, frameHeight, segments...)
}

func expectedSizedEntries(format domain.ImageFormat, width, height int, segments ...[]int) []archiveEntry {
	var entries []archiveEntry
	for segmentIndex, indices := range segments {
		for frameNumber, index := range indices {
			entries = append(entries, archiveEntry{
				name:   fmt.Sprintf("segment-%04d/frame-%06d.%s", segmentIndex+1, frameNumber+1, format),
				index:  index,
				width:  width,
				height: height,
			})
		}
	}
	return entries
}

func assertEntries(t *testing.T, got, want []archiveEntry) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ZIP com %d imagens, esperado %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("imagem %d = %+v, esperado %+v", i, got[i], want[i])
		}
	}
}

func span(first, last int) []int {
	indices := make([]int, 0, last-first+1)
	for index := first; index <= last; index++ {
		indices = append(indices, index)
	}
	return indices
}
