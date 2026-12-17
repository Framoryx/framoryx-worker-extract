package localfiles_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/localfiles"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
)

func TestImportAndExport(t *testing.T) {
	root := t.TempDir()
	env := func(key string) string {
		if key == "FRAMORYX_PROFILE" {
			return "local"
		}
		return root
	}
	args := []string{"--bucket", "videos", "--key", "exemplo.mp4", "--version", "v1"}
	payload := []byte{0, 1, 2, 255}
	var output bytes.Buffer
	err := localfiles.Run(context.Background(), append([]string{"import-source"}, args...), env, bytes.NewReader(payload), &output)
	if err != nil || output.Len() != 0 {
		t.Fatalf("importação = %v, saída %q", err, output.Bytes())
	}
	err = localfiles.Run(context.Background(), append([]string{"get-source"}, args...), env, strings.NewReader(""), &output)
	if err != nil || !bytes.Equal(payload, output.Bytes()) {
		t.Fatalf("exportação = %v, saída %q", err, output.Bytes())
	}

	runtime, err := storageprofile.Load(env)
	if err != nil {
		t.Fatal(err)
	}
	_, err = runtime.Archives.Store(context.Background(), domain.ObjectReference{Bucket: "videos", Key: "exemplo.mp4", VersionID: "v1"}, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if err = runtime.Close(); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	err = localfiles.Run(context.Background(), append([]string{"get-archive"}, args...), env, strings.NewReader(""), &output)
	if err != nil || !bytes.Equal(payload, output.Bytes()) {
		t.Fatalf("ZIP exportado = %v, saída %q", err, output.Bytes())
	}
}

func TestRejectInvalidCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"get-source"}, {"get-source", "--unknown"}, {"get-source", "--bucket", "b", "--key", "k", "extra"}} {
		if err := localfiles.Run(context.Background(), args, func(string) string { return "" }, strings.NewReader(""), io.Discard); !errors.Is(err, localfiles.ErrInvalidCommand) {
			t.Fatalf("args%v: %v", args, err)
		}
	}
	valid := []string{"get-source", "--bucket", "b", "--key", "k"}
	if err := localfiles.Run(context.Background(), valid, func(string) string { return "" }, strings.NewReader(""), io.Discard); !errors.Is(err, localfiles.ErrInvalidCommand) {
		t.Fatal(err)
	}
	if err := localfiles.Run(nil, valid, func(string) string { return "" }, strings.NewReader(""), io.Discard); !errors.Is(err, localfiles.ErrInvalidCommand) {
		t.Fatal(err)
	}
	if err := localfiles.Run(context.Background(), valid, func(string) string { return "invalid" }, strings.NewReader(""), io.Discard); err == nil {
		t.Fatal("perfil inválido aceito")
	}
}
