package localextraction_test

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	frameWidth   = 64
	frameHeight  = 48
	indexBits    = 4
	fixtureRate  = 4
	fixtureCount = 8
)

func indexedFrame(index int) *image.Gray {
	picture := image.NewGray(image.Rect(0, 0, frameWidth, frameHeight))
	cell := frameWidth / indexBits
	for x := range frameWidth {
		set := index&(1<<(x/cell)) != 0
		for y := range frameHeight {
			if set == (y < frameHeight/2) {
				picture.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	return picture
}

func frameIndex(picture image.Image) (int, error) {
	bounds := picture.Bounds()
	if bounds.Dx() != frameWidth || bounds.Dy() != frameHeight {
		return 0, fmt.Errorf("dimensões %dx%d", bounds.Dx(), bounds.Dy())
	}
	cell := frameWidth / indexBits
	index := 0
	for bit := range indexBits {
		x := bounds.Min.X + bit*cell + cell/2
		upper := color.GrayModel.Convert(picture.At(x, bounds.Min.Y+frameHeight/4)).(color.Gray).Y
		lower := color.GrayModel.Convert(picture.At(x, bounds.Min.Y+frameHeight*3/4)).(color.Gray).Y
		switch {
		case upper > 192 && lower < 64:
			index |= 1 << bit
		case upper < 64 && lower > 192:
		default:
			return 0, fmt.Errorf("bit %d ambíguo (%d, %d)", bit, upper, lower)
		}
	}
	return index, nil
}

func constantRateVideo(t *testing.T, tools toolPaths) []byte {
	t.Helper()
	directory := t.TempDir()
	for index := range fixtureCount {
		file, err := os.Create(filepath.Join(directory, fmt.Sprintf("frame-%03d.png", index)))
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
	}
	output := filepath.Join(directory, "video.mkv")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, tools.ffmpeg, "-hide_banner", "-nostdin", "-v", "error",
		"-framerate", fmt.Sprint(fixtureRate), "-i", filepath.Join(directory, "frame-%03d.png"),
		"-c:v", "ffv1", "-pix_fmt", "yuv420p", "-an", output)
	var stderr strings.Builder
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		t.Fatalf("gerar vídeo de teste: %v: %s", err, stderr.String())
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
