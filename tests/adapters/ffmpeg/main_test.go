package ffmpeg_test

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeModeVariable); mode != "" {
		os.Exit(runFakeTool(mode))
	}
	os.Exit(m.Run())
}
