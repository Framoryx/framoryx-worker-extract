package ffmpeg_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
)

func TestNewRejectsInvalidConfig(t *testing.T) {
	tools, _, _ := fakeTools(t, fakeModeFail, fakeModeFail)
	scratch := t.TempDir()
	notExecutable := filepath.Join(scratch, "ffmpeg-sem-permissao")
	if err := os.WriteFile(notExecutable, []byte("#!/bin/sh\n"), 0600); err != nil {
		t.Fatal(err)
	}
	regularFile := filepath.Join(scratch, "arquivo")
	if err := os.WriteFile(regularFile, nil, 0600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(scratch, "ausente")
	cases := []configCase{
		{name: "ffmpeg vazio", change: func(c *ffmpeg.Config) { c.Executable = "" }},
		{name: "ffmpeg inexistente", change: func(c *ffmpeg.Config) { c.Executable = missing }},
		{name: "ffmpeg não encontrado no PATH", change: func(c *ffmpeg.Config) { c.Executable = "framoryx-ffmpeg-inexistente" }},
		{name: "ffmpeg sem permissão de execução", change: func(c *ffmpeg.Config) { c.Executable = notExecutable }},
		{name: "ffmpeg é diretório", change: func(c *ffmpeg.Config) { c.Executable = scratch }},
		{name: "ffprobe vazio", change: func(c *ffmpeg.Config) { c.ProbeExecutable = "" }},
		{name: "ffprobe inexistente", change: func(c *ffmpeg.Config) { c.ProbeExecutable = missing }},
		{name: "ffprobe sem permissão de execução", change: func(c *ffmpeg.Config) { c.ProbeExecutable = notExecutable }},
		{name: "workspace vazio", change: func(c *ffmpeg.Config) { c.Workspace = "" }},
		{name: "workspace relativo", change: func(c *ffmpeg.Config) { c.Workspace = "scratch" }},
		{name: "workspace inexistente", change: func(c *ffmpeg.Config) { c.Workspace = missing }},
		{name: "workspace é arquivo", change: func(c *ffmpeg.Config) { c.Workspace = regularFile }},
		{name: "limite de bytes zero", change: func(c *ffmpeg.Config) { c.MaxInputBytes = 0 }},
		{name: "limite de bytes negativo", change: func(c *ffmpeg.Config) { c.MaxInputBytes = -1 }},
		{name: "limite de frames zero", change: func(c *ffmpeg.Config) { c.MaxFrames = 0 }},
		{name: "limite de frames negativo", change: func(c *ffmpeg.Config) { c.MaxFrames = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := baseConfig(tools, t.TempDir())
			tc.change(&config)
			processor, err := ffmpeg.New(config)
			if !errors.Is(err, ffmpeg.ErrInvalidConfig) {
				t.Fatalf("erro = %v, esperado ErrInvalidConfig", err)
			}
			if processor != nil {
				t.Fatal("configuração inválida retornou processador")
			}
		})
	}
}

func TestNewRejectsReadOnlyWorkspace(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissões de diretório não restringem o usuário root")
	}
	tools, _, _ := fakeTools(t, fakeModeFail, fakeModeFail)
	workspace := t.TempDir()
	if err := os.Chmod(workspace, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(workspace, 0700) })
	if _, err := ffmpeg.New(baseConfig(tools, workspace)); !errors.Is(err, ffmpeg.ErrInvalidConfig) {
		t.Fatalf("erro = %v, esperado ErrInvalidConfig", err)
	}
}

func TestNewAcceptsExecutablesResolvedFromPath(t *testing.T) {
	directory := t.TempDir()
	writeFakeTool(t, directory, "ffmpeg", fakeModeFail)
	writeFakeTool(t, directory, "ffprobe", fakeModeFail)
	t.Setenv("PATH", directory)
	workspace := t.TempDir()
	processor, err := ffmpeg.New(ffmpeg.Config{Executable: "ffmpeg", ProbeExecutable: "ffprobe", Workspace: workspace, MaxInputBytes: 1, MaxFrames: 1})
	if err != nil || processor == nil {
		t.Fatalf("New = %v, %v", processor, err)
	}
	assertWorkspaceEntries(t, workspace, 0)
}
