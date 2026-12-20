package localextraction_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/ffmpeg"
	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/localstorage"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/localextraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
)

func preparedEnvironment(t *testing.T) (environment, []byte) {
	t.Helper()
	tools := realTools(t)
	e := newEnvironment(t, tools)
	video := constantRateVideo(t, tools)
	e.importSource(t, video)
	return e, video
}

func assertSourcePreserved(t *testing.T, e environment, video []byte) {
	t.Helper()
	data, found := e.object(t, false, sourceReference())
	if !found || !bytes.Equal(data, video) {
		t.Fatal("vídeo de origem alterado ou removido")
	}
}

func assertFailedRun(t *testing.T, e environment, video []byte, output *bytes.Buffer, err error, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("erro = %v, esperado %v", err, want)
	}
	if output.Len() != 0 {
		t.Fatalf("falha escreveu relatório: %q", output.String())
	}
	assertNoArchive(t, e, archiveReference())
	assertEmptyDirectory(t, e.workspace, "workspace")
	assertSourcePreserved(t, e, video)
}

func TestRunExtractsSampledPNGFramesAcrossSegments(t *testing.T) {
	e, video := preparedEnvironment(t)
	const version = "zip-1"
	args := withFlag(withFlag(e.args("--archive-version", version, "--segment", "1s:2s"), "--frame-interval", "500ms"), "--segment", "0s:1s")
	var output bytes.Buffer
	if err := localextraction.Run(runContext(t), args, e.getenv, &output); err != nil {
		t.Fatalf("extração local falhou: %v", err)
	}
	ref := archiveReference()
	ref.VersionID = version
	archive := e.archive(t, ref)
	assertReport(t, decodeReport(t, output.Bytes()), version, 4, archive)
	assertEntries(t, readArchive(t, archive, "png"), expectedEntries("png", []int{0, 2}, []int{4, 6}))
	assertEmptyDirectory(t, e.workspace, "workspace")
	assertSourcePreserved(t, e, video)
}

func TestRunExtractsAllJPEGFramesWithoutArchiveVersion(t *testing.T) {
	e, video := preparedEnvironment(t)
	args := withoutFlag(e.args("--segment", "1s:1500ms"), "--frame-interval")
	args = withFlag(withFlag(withFlag(args, "--mode", "all_frames"), "--image-format", "jpeg"), "--segment", "250ms:750ms")
	var output bytes.Buffer
	if err := localextraction.Run(runContext(t), args, e.getenv, &output); err != nil {
		t.Fatalf("extração local falhou: %v", err)
	}
	archive := e.archive(t, archiveReference())
	assertReport(t, decodeReport(t, output.Bytes()), "", 4, archive)
	assertEntries(t, readArchive(t, archive, "jpeg"), expectedEntries("jpeg", []int{1, 2}, []int{4, 5}))
	assertEmptyDirectory(t, e.workspace, "workspace")
	assertSourcePreserved(t, e, video)
}

func TestRunAcceptsExplicitZeroIntervalForAllFrames(t *testing.T) {
	e, _ := preparedEnvironment(t)
	args := withFlag(withFlag(e.args(), "--mode", "all_frames"), "--frame-interval", "0s")
	var output bytes.Buffer
	if err := localextraction.Run(runContext(t), args, e.getenv, &output); err != nil {
		t.Fatalf("extração local falhou: %v", err)
	}
	archive := e.archive(t, archiveReference())
	assertReport(t, decodeReport(t, output.Bytes()), "", 4, archive)
	assertEntries(t, readArchive(t, archive, "png"), expectedEntries("png", []int{0, 1, 2, 3}))
}

func TestRunUsesDefaultToolNamesFromPath(t *testing.T) {
	e, _ := preparedEnvironment(t)
	directory := t.TempDir()
	for name, target := range map[string]string{"ffmpeg": e.tools.ffmpeg, "ffprobe": e.tools.ffprobe} {
		if err := os.Symlink(target, filepath.Join(directory, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", directory)
	args := withoutFlag(withoutFlag(e.args(), "--ffmpeg"), "--ffprobe")
	var output bytes.Buffer
	if err := localextraction.Run(runContext(t), args, e.getenv, &output); err != nil {
		t.Fatalf("extração com ferramentas do PATH falhou: %v", err)
	}
	archive := e.archive(t, archiveReference())
	assertReport(t, decodeReport(t, output.Bytes()), "", 4, archive)
}

func TestRunPreservesConflictingArchive(t *testing.T) {
	e, video := preparedEnvironment(t)
	previous := []byte("arquivo anterior diferente")
	e.storeArchive(t, archiveReference(), previous)
	var output bytes.Buffer
	err := localextraction.Run(runContext(t), e.args(), e.getenv, &output)
	if !errors.Is(err, localstorage.ErrConflict) {
		t.Fatalf("erro = %v, esperado ErrConflict", err)
	}
	if output.Len() != 0 {
		t.Fatalf("conflito escreveu relatório: %q", output.String())
	}
	if data, found := e.object(t, true, archiveReference()); !found || !bytes.Equal(data, previous) {
		t.Fatal("arquivo existente alterado pelo conflito")
	}
	assertEmptyDirectory(t, e.workspace, "workspace")
	assertSourcePreserved(t, e, video)
}

func TestRunKeepsCommittedArchiveWhenReportFails(t *testing.T) {
	e, video := preparedEnvironment(t)
	writeErr := errors.New("saída indisponível")
	output := &failingWriter{err: writeErr}
	err := localextraction.Run(runContext(t), e.args(), e.getenv, output)
	if !errors.Is(err, writeErr) || output.writes == 0 {
		t.Fatalf("erro = %v após %d escritas, esperado falha da saída", err, output.writes)
	}
	archive := e.archive(t, archiveReference())
	assertEntries(t, readArchive(t, archive, "png"), expectedEntries("png", []int{0, 1, 2, 3}))
	assertEmptyDirectory(t, e.workspace, "workspace")
	assertSourcePreserved(t, e, video)
}

func TestRunPublishesNothingWhenProcessingFails(t *testing.T) {
	cases := map[string]failureCase{
		"trecho além do fim": {args: func(e environment) []string { return withFlag(e.args(), "--segment", "1s:5s") }, want: ffmpeg.ErrEmptySegment},
		"limite de frames":   {args: func(e environment) []string { return withFlag(e.args(), "--max-frames", "3") }, want: ffmpeg.ErrResourceLimit},
		"limite de bytes":    {args: func(e environment) []string { return withFlag(e.args(), "--max-input-bytes", "16") }, want: ffmpeg.ErrResourceLimit},
		"timeout do comando": {args: func(e environment) []string { return withFlag(e.args(), "--timeout", "1ms") }, want: context.DeadlineExceeded},
		"origem inexistente": {args: func(e environment) []string { return withFlag(e.args(), "--source-version", "outra") }, want: os.ErrNotExist},
		"origem sem versão":  {args: func(e environment) []string { return withoutFlag(e.args(), "--source-version") }, want: os.ErrNotExist},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e, video := preparedEnvironment(t)
			var output bytes.Buffer
			err := localextraction.Run(runContext(t), tc.args(e), e.getenv, &output)
			assertFailedRun(t, e, video, &output, err, tc.want)
		})
	}
}

func TestRunRejectsInvalidStoredVideo(t *testing.T) {
	tools := realTools(t)
	e := newEnvironment(t, tools)
	invalid := bytes.Repeat([]byte("não é vídeo"), 64)
	e.importSource(t, invalid)
	var output bytes.Buffer
	err := localextraction.Run(runContext(t), e.args(), e.getenv, &output)
	assertFailedRun(t, e, invalid, &output, err, ffmpeg.ErrInvalidSource)
}

func TestRunStopsWhenParentContextIsCanceledDuringProcessing(t *testing.T) {
	e, video := preparedEnvironment(t)
	ctx, cancel := context.WithCancel(runContext(t))
	cancel()
	var output bytes.Buffer
	err := localextraction.Run(ctx, e.args(), e.getenv, &output)
	assertFailedRun(t, e, video, &output, err, context.Canceled)
}

func TestRunRejectsRelativeStorageRoot(t *testing.T) {
	tools := realTools(t)
	e := newEnvironment(t, tools)
	e.root = "armazenamento-relativo"
	var output bytes.Buffer
	err := localextraction.Run(runContext(t), e.args(), e.getenv, &output)
	if !errors.Is(err, storageprofile.ErrInvalidProfile) {
		t.Fatalf("erro = %v, esperado ErrInvalidProfile", err)
	}
	if output.Len() != 0 {
		t.Fatalf("falha escreveu relatório: %q", output.String())
	}
	if _, statErr := os.Stat(e.root); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("raiz relativa criada: %v", statErr)
	}
	assertEmptyDirectory(t, e.workspace, "workspace")
}
