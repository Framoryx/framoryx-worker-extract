package localextraction_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const (
	ffmpegVariable   = "FRAMORYX_TEST_FFMPEG"
	ffprobeVariable  = "FRAMORYX_TEST_FFPROBE"
	requiredVariable = "FRAMORYX_TEST_FFMPEG_REQUIRED"
)

func realTools(t *testing.T) toolPaths {
	t.Helper()
	tools := toolPaths{ffmpeg: os.Getenv(ffmpegVariable), ffprobe: os.Getenv(ffprobeVariable)}
	required := os.Getenv(requiredVariable)
	if required != "" && required != "0" && required != "1" {
		t.Fatalf("%s aceita somente 0 ou 1: %q", requiredVariable, required)
	}
	if tools.ffmpeg == "" || tools.ffprobe == "" {
		if required == "1" {
			t.Fatalf("%s=1 exige %s e %s com executáveis reais", requiredVariable, ffmpegVariable, ffprobeVariable)
		}
		t.Skipf("teste com FFmpeg real ignorado: defina %s e %s (ou %s=1 para tornar obrigatório)", ffmpegVariable, ffprobeVariable, requiredVariable)
	}
	for variable, path := range map[string]string{ffmpegVariable: tools.ffmpeg, ffprobeVariable: tools.ffprobe} {
		if !filepath.IsAbs(path) {
			t.Fatalf("%s deve ser um caminho absoluto: %q", variable, path)
		}
		if _, err := exec.LookPath(path); err != nil {
			t.Fatalf("%s não aponta para um executável: %v", variable, err)
		}
	}
	return tools
}

func missingTools(t *testing.T) toolPaths {
	t.Helper()
	directory := t.TempDir()
	return toolPaths{ffmpeg: filepath.Join(directory, "ffmpeg-ausente"), ffprobe: filepath.Join(directory, "ffprobe-ausente")}
}
