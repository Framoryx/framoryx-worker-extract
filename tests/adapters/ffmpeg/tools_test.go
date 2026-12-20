package ffmpeg_test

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

func realToolsRequired(t *testing.T) bool {
	t.Helper()
	switch value := os.Getenv(requiredVariable); value {
	case "", "0":
		return false
	case "1":
		return true
	default:
		t.Fatalf("%s aceita somente 0 ou 1: %q", requiredVariable, value)
		return false
	}
}

func realTools(t *testing.T) toolPaths {
	t.Helper()
	tools := toolPaths{ffmpeg: os.Getenv(ffmpegVariable), ffprobe: os.Getenv(ffprobeVariable)}
	if tools.ffmpeg == "" || tools.ffprobe == "" {
		if realToolsRequired(t) {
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
