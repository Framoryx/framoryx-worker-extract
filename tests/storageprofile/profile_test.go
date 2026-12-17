package storageprofile_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
	"github.com/Framoryx/framoryx-worker-extract/internal/platform/storageprofile"
)

func TestProfiles(t *testing.T) {
	for _, profile := range []string{"", "default"} {
		t.Run("default-"+profile, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "absent")
			runtime, err := storageprofile.Load(func(key string) string {
				if key == "FRAMORYX_PROFILE" {
					return profile
				}
				return root
			})
			if err != nil {
				t.Fatal(err)
			}
			if runtime.Profile != "default" || runtime.Sources != nil || runtime.Archives != nil {
				t.Fatal("armazenamento local ativado sem perfil")
			}
			if err := runtime.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("diretório inesperado: %v", err)
			}
		})
	}
	for name, env := range map[string]map[string]string{
		"desconhecido": {"FRAMORYX_PROFILE": "hml"},
		"vazio":        {"FRAMORYX_PROFILE": "local"},
		"relativo":     {"FRAMORYX_PROFILE": "local", "FRAMORYX_LOCAL_STORAGE_ROOT": "temp"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := storageprofile.Load(func(key string) string { return env[key] })
			if !errors.Is(err, storageprofile.ErrInvalidProfile) {
				t.Fatalf("erro inesperado: %v", err)
			}
		})
	}
	if _, err := storageprofile.Load(nil); !errors.Is(err, storageprofile.ErrInvalidProfile) {
		t.Fatal(err)
	}
	var runtime *storageprofile.Runtime
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLocalStoragePersistsAndSeparatesSourceAndArchive(t *testing.T) {
	root := t.TempDir()
	env := func(key string) string {
		if key == "FRAMORYX_PROFILE" {
			return "local"
		}
		return root
	}
	runtime, err := storageprofile.Load(env)
	if err != nil {
		t.Fatal(err)
	}
	ref := domain.ObjectReference{Bucket: "local", Key: "objeto", VersionID: "v1"}
	if _, err = runtime.Sources.Import(context.Background(), ref, strings.NewReader("original")); err != nil {
		t.Fatal(err)
	}
	if _, err = runtime.Archives.Store(context.Background(), ref, strings.NewReader("resultado")); err != nil {
		t.Fatal(err)
	}
	if err = runtime.Close(); err != nil {
		t.Fatal(err)
	}
	runtime, err = storageprofile.Load(env)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	stream, err := runtime.Archives.Open(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	data, err := io.ReadAll(stream)
	if err != nil || string(data) != "resultado" {
		t.Fatalf("conteúdo = %q, erro = %v", data, err)
	}
}

func TestInvalidDirectories(t *testing.T) {
	for _, blocked := range []string{"sources", "archives"} {
		t.Run(blocked, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, blocked), []byte("bloqueado"), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := storageprofile.Load(func(key string) string {
				if key == "FRAMORYX_PROFILE" {
					return "local"
				}
				return root
			})
			if err == nil {
				t.Fatal("esperava falha na configuração")
			}
		})
	}
}
