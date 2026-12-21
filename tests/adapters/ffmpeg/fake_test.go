package ffmpeg_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	fakeModeVariable    = "FRAMORYX_FFMPEG_FAKE_MODE"
	fakePIDFileVariable = "FRAMORYX_FFMPEG_FAKE_PID_FILE"
	fakeModeFail        = "fail"
	fakeModeHang        = "hang"
)

func runFakeTool(mode string) int {
	if path := os.Getenv(fakePIDFileVariable); path != "" {
		if err := os.WriteFile(path+".partial", []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
			return 70
		}
		if err := os.Rename(path+".partial", path); err != nil {
			return 70
		}
	}
	switch mode {
	case fakeModeFail:
		fmt.Fprintln(os.Stderr, "falha simulada da ferramenta")
		return 3
	case fakeModeHang:
		time.Sleep(10 * time.Minute)
		return 0
	default:
		return 64
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func writeFakeTool(t *testing.T, directory, name, mode string) (string, string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(directory, name+".pid")
	script := fmt.Sprintf("#!/bin/sh\n%s=%s %s=%s exec %s \"$@\"\n",
		fakeModeVariable, shellQuote(mode), fakePIDFileVariable, shellQuote(pidFile), shellQuote(executable))
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return path, pidFile
}

func fakeTool(t *testing.T, name, mode string) (string, string) {
	t.Helper()
	return writeFakeTool(t, t.TempDir(), name, mode)
}

func assertFakeInvokedAndStopped(t *testing.T, pidFile string) {
	t.Helper()
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("ferramenta simulada não foi executada: %v", err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		t.Fatalf("PID inválido da ferramenta simulada: %q", data)
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return
	}
	if err := process.Signal(syscall.Signal(0)); err == nil {
		_ = process.Kill()
		t.Fatalf("subprocesso %d continuou em execução após o retorno", pid)
	} else if !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("estado do subprocesso %d indeterminado: %v", pid, err)
	}
}

func assertNotInvoked(t *testing.T, pidFiles ...string) {
	t.Helper()
	for _, pidFile := range pidFiles {
		if _, err := os.Stat(pidFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("ferramenta executada indevidamente (%s): %v", filepath.Base(pidFile), err)
		}
	}
}
