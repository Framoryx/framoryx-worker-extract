package localextraction_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/localfiles"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
)

const (
	sourceBucket  = "videos"
	sourceKey     = "entrada/video.mkv"
	sourceVersion = "fonte-1"
	archiveBucket = "arquivos"
	archiveKey    = "saida/frames.zip"
)

func newEnvironment(t *testing.T, tools toolPaths) environment {
	t.Helper()
	return environment{root: t.TempDir(), workspace: t.TempDir(), tools: tools, profile: "local"}
}

func (e environment) getenv(key string) string {
	switch key {
	case "FRAMORYX_PROFILE":
		return e.profile
	case "FRAMORYX_LOCAL_STORAGE_ROOT":
		return e.root
	default:
		return ""
	}
}

func (e environment) args(extra ...string) []string {
	args := []string{
		"--source-bucket", sourceBucket,
		"--source-key", sourceKey,
		"--source-version", sourceVersion,
		"--archive-bucket", archiveBucket,
		"--archive-key", archiveKey,
		"--mode", "sampling",
		"--frame-interval", "250ms",
		"--image-format", "png",
		"--segment", "0s:1s",
		"--ffmpeg", e.tools.ffmpeg,
		"--ffprobe", e.tools.ffprobe,
		"--workspace", e.workspace,
		"--max-input-bytes", strconv.Itoa(64 << 20),
		"--max-frames", "1000",
		"--timeout", "2m",
	}
	return append(args, extra...)
}

func withFlag(args []string, name, value string) []string {
	result := slices.Clone(args)
	for index := 0; index+1 < len(result); index += 2 {
		if result[index] == name {
			result[index+1] = value
			return result
		}
	}
	return append(result, name, value)
}

func withoutFlag(args []string, name string) []string {
	result := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		if args[index] == name && index+1 < len(args) {
			index++
			continue
		}
		result = append(result, args[index])
	}
	return result
}

func sourceReference() domain.ObjectReference {
	return domain.ObjectReference{Bucket: sourceBucket, Key: sourceKey, VersionID: sourceVersion}
}

func archiveReference() domain.ObjectReference {
	return domain.ObjectReference{Bucket: archiveBucket, Key: archiveKey}
}

func (e environment) importSource(t *testing.T, data []byte) {
	t.Helper()
	ref := sourceReference()
	args := []string{"import-source", "--bucket", ref.Bucket, "--key", ref.Key, "--version", ref.VersionID}
	if err := localfiles.Run(context.Background(), args, e.getenv, bytes.NewReader(data), io.Discard); err != nil {
		t.Fatalf("importar vídeo de origem: %v", err)
	}
}

func (e environment) storeArchive(t *testing.T, ref domain.ObjectReference, data []byte) {
	t.Helper()
	runtime, err := storageprofile.Load(e.getenv)
	if err != nil {
		t.Fatal(err)
	}
	_, storeErr := runtime.Archives.Store(context.Background(), ref, bytes.NewReader(data))
	if err := errors.Join(storeErr, runtime.Close()); err != nil {
		t.Fatalf("preparar arquivo existente: %v", err)
	}
}

func (e environment) object(t *testing.T, archives bool, ref domain.ObjectReference) ([]byte, bool) {
	t.Helper()
	runtime, err := storageprofile.Load(e.getenv)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := runtime.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	store := runtime.Sources
	if archives {
		store = runtime.Archives
	}
	body, err := store.Open(context.Background(), ref)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false
	}
	if err != nil {
		t.Fatalf("abrir objeto local: %v", err)
	}
	data, err := io.ReadAll(body)
	if err := errors.Join(err, body.Close()); err != nil {
		t.Fatal(err)
	}
	return data, true
}

func (e environment) archive(t *testing.T, ref domain.ObjectReference) []byte {
	t.Helper()
	args := []string{"get-archive", "--bucket", ref.Bucket, "--key", ref.Key}
	if ref.VersionID != "" {
		args = append(args, "--version", ref.VersionID)
	}
	var output bytes.Buffer
	if err := localfiles.Run(context.Background(), args, e.getenv, bytes.NewReader(nil), &output); err != nil {
		t.Fatalf("recuperar ZIP pelo comando existente: %v", err)
	}
	return output.Bytes()
}

func assertNoArchive(t *testing.T, e environment, ref domain.ObjectReference) {
	t.Helper()
	if data, found := e.object(t, true, ref); found {
		t.Fatalf("ZIP publicado apesar da falha (%d bytes)", len(data))
	}
}

func assertEmptyDirectory(t *testing.T, path, description string) {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("%s com %d entradas: %v", description, len(entries), names)
	}
}

func runContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	return ctx
}
