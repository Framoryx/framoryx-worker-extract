package localstorage_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/localstorage"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

func newStore(t *testing.T) *localstorage.Store {
	t.Helper()
	store, err := localstorage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func reference() domain.ObjectReference {
	return domain.ObjectReference{Bucket: "videos", Key: "caminho/video.mp4", VersionID: "versao-1"}
}

func content(t *testing.T, store *localstorage.Store, ref domain.ObjectReference) []byte {
	t.Helper()
	reader, err := store.Open(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRoundTripOpaqueReferences(t *testing.T) {
	store := newStore(t)
	cases := map[string]domain.ObjectReference{
		"original":              reference(),
		"sem versão":            {Bucket: "videos", Key: "caminho/video.mp4"},
		"outra versão":          {Bucket: "videos", Key: "caminho/video.mp4", VersionID: "versao-2"},
		"outro bucket":          {Bucket: "zips", Key: "caminho/video.mp4", VersionID: "versao-1"},
		"key opaca":             {Bucket: "../videos", Key: "../../arquivo.zip", VersionID: "/versao"},
		"unicode":               {Bucket: "vídeos", Key: " filme/🎬.mp4 ", VersionID: " versão "},
		"componentes distintos": {Bucket: "videos/caminho", Key: "video.mp4", VersionID: "versao-1"},
	}
	for name, ref := range cases {
		t.Run(name, func(t *testing.T) {
			receipt, err := store.Import(context.Background(), ref, strings.NewReader(name))
			if err != nil || receipt.Object != ref || receipt.SizeBytes != int64(len(name)) {
				t.Fatalf("recibo = %+v, erro = %v", receipt, err)
			}
		})
	}
	for name, ref := range cases {
		if string(content(t, store, ref)) != name {
			t.Errorf("conteúdo alterado para %q", name)
		}
	}
}

func TestImportAndStoreShareImmutableSemantics(t *testing.T) {
	store := newStore(t)
	ref := reference()
	first, err := store.Store(context.Background(), ref, strings.NewReader("zip"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Import(context.Background(), ref, strings.NewReader("zip"))
	if err != nil || first != second {
		t.Fatalf("repetição = %+v, %v", second, err)
	}
	if _, err := store.Store(context.Background(), ref, strings.NewReader("outro")); !errors.Is(err, localstorage.ErrConflict) {
		t.Fatalf("esperava conflito, obtive %v", err)
	}
	if got := string(content(t, store, ref)); got != "zip" {
		t.Fatalf("objeto confirmado alterado: %q", got)
	}
}

func TestInvalidReferencesAndArguments(t *testing.T) {
	store := newStore(t)
	cases := map[string]domain.ObjectReference{
		"bucket vazio": {Key: "a"}, "key vazia": {Bucket: "a"},
		"bucket branco": {Bucket: " ", Key: "a"},
		"key branca":    {Bucket: "a", Key: "\t"},
		"UTF8 bucket":   {Bucket: string([]byte{0xff}), Key: "a"},
		"UTF8 key":      {Bucket: "a", Key: string([]byte{0xff})},
		"UTF8 versão":   {Bucket: "a", Key: "a", VersionID: string([]byte{0xff})},
	}
	for name, ref := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := store.Store(context.Background(), ref, strings.NewReader("a")); !errors.Is(err, localstorage.ErrInvalidReference) {
				t.Errorf("Store erro = %v", err)
			}
			if _, err := store.Open(context.Background(), ref); !errors.Is(err, localstorage.ErrInvalidReference) {
				t.Errorf("Open erro = %v", err)
			}
		})
	}
	if _, err := store.Store(nil, reference(), strings.NewReader("a")); err == nil {
		t.Error("contexto nil aceito")
	}
	if _, err := store.Open(nil, reference()); err == nil {
		t.Error("contexto nil aceito")
	}
	if _, err := store.Store(context.Background(), reference(), nil); err == nil {
		t.Error("reader nil aceito")
	}
	if _, err := localstorage.New("relativo"); err == nil {
		t.Error("root relativo aceito")
	}
	if _, err := localstorage.New(""); err == nil {
		t.Error("root vazio aceito")
	}
}

func TestFailureAndCancellationDoNotExposePartialObjects(t *testing.T) {
	for name, reader := range map[string]io.Reader{
		"erro parcial": &failingReader{err: io.ErrUnexpectedEOF},
		"vazio":        bytes.NewReader(nil),
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			store, err := localstorage.New(root)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			_, err = store.Store(context.Background(), reference(), reader)
			if name == "vazio" {
				if err != nil {
					t.Fatalf("bytes vazios devem ser representáveis pelo adapter: %v", err)
				}
				return
			}
			if !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("causa perdida: %v", err)
			}
			if _, err := store.Open(context.Background(), reference()); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("parcial visível, erro = %v", err)
			}
			assertNoTemporaryFiles(t, root)
		})
	}
	t.Run("cancelado antes", func(t *testing.T) {
		store := newStore(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := store.Store(ctx, reference(), strings.NewReader("a")); !errors.Is(err, context.Canceled) {
			t.Fatalf("Store erro = %v", err)
		}
		if _, err := store.Open(ctx, reference()); !errors.Is(err, context.Canceled) {
			t.Fatalf("Open erro = %v", err)
		}
	})
	t.Run("cancelado durante", func(t *testing.T) {
		root := t.TempDir()
		store, err := localstorage.New(root)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_, err = store.Store(ctx, reference(), &cancelReader{cancel: cancel})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelamento perdido: %v", err)
		}
		if _, err := store.Open(context.Background(), reference()); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("parcial visível, erro = %v", err)
		}
		assertNoTemporaryFiles(t, root)
	})
}

func assertNoTemporaryFiles(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			t.Errorf("arquivo parcial restante: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (r *failingReader) Read(buffer []byte) (int, error) {
	if r.read {
		return 0, r.err
	}
	r.read = true
	return copy(buffer, "parcial"), r.err
}

func (r *cancelReader) Read(buffer []byte) (int, error) {
	if r.read {
		return 0, io.EOF
	}
	r.read = true
	r.cancel()
	return copy(buffer, "parcial"), nil
}

func TestConcurrentPublicationsHaveOneImmutableWinner(t *testing.T) {
	store := newStore(t)
	var workers sync.WaitGroup
	errorsChannel := make(chan error, 16)
	for index := 0; index < 16; index++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			value := "primeiro"
			if index%2 == 1 {
				value = "segundo"
			}
			_, err := store.Store(context.Background(), reference(), strings.NewReader(value))
			errorsChannel <- err
		}(index)
	}
	workers.Wait()
	close(errorsChannel)
	successes := 0
	for err := range errorsChannel {
		if err == nil {
			successes++
		} else if !errors.Is(err, localstorage.ErrConflict) {
			t.Errorf("erro inesperado: %v", err)
		}
	}
	if successes != 8 {
		t.Fatalf("sucessos = %d, esperado 8 para o conteúdo vencedor", successes)
	}
	winner := string(content(t, store, reference()))
	if winner != "primeiro" && winner != "segundo" {
		t.Fatalf("conteúdo misturado: %q", winner)
	}
}

func TestSymlinkCannotEscapeStoreRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "objects")); err != nil {
		t.Fatal(err)
	}
	store, err := localstorage.New(root)
	if err != nil {
		return
	}
	defer store.Close()
	if _, err := store.Store(context.Background(), reference(), strings.NewReader("externo")); err == nil {
		t.Error("escrita através de symlink externo permitida")
	}
	if _, err := store.Open(context.Background(), reference()); err == nil {
		t.Error("leitura através de symlink externo permitida")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatalf("diretório externo alterado: %v, %v", entries, err)
	}
}

func TestClosedStoreDoesNotAcceptOperations(t *testing.T) {
	store := newStore(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(context.Background(), reference()); err == nil {
		t.Error("Open aceito após fechamento")
	}
	if _, err := store.Store(context.Background(), reference(), strings.NewReader("a")); err == nil {
		t.Error("Store aceito após fechamento")
	}
}

func TestReferenceNamesAreStableAndUnambiguous(t *testing.T) {
	first := domain.ObjectReference{Bucket: "ab", Key: "c", VersionID: "d"}
	second := domain.ObjectReference{Bucket: "a", Key: "bc", VersionID: "d"}
	name, err := localstorage.RelativePath(first)
	if err != nil {
		t.Fatal(err)
	}
	again, err := localstorage.RelativePath(first)
	if err != nil || name != again {
		t.Fatalf("nome instável: %q, %q, %v", name, again, err)
	}
	different, err := localstorage.RelativePath(second)
	if err != nil || name == different {
		t.Fatalf("referências distintas possuem alias: %q, %q, %v", name, different, err)
	}
	if !filepath.IsLocal(name) || len(filepath.Base(name)) != 69 {
		t.Fatalf("nome local inesperado: %q", name)
	}
}

func TestOpenedReaderObservesCancellation(t *testing.T) {
	store := newStore(t)
	if _, err := store.Import(context.Background(), reference(), strings.NewReader("arquivo")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	reader, err := store.Open(ctx, reference())
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	cancel()
	if _, err := io.ReadAll(reader); !errors.Is(err, context.Canceled) {
		t.Fatalf("reader ignorou cancelamento: %v", err)
	}
}

func TestFilesystemFailuresRemainErrors(t *testing.T) {
	t.Run("root é arquivo", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(name, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := localstorage.New(name); err == nil {
			t.Fatal("arquivo aceito como diretório")
		}
	})
	t.Run("objetos é arquivo", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "objects"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		store, err := localstorage.New(root)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		if _, err := store.Store(context.Background(), reference(), strings.NewReader("a")); err == nil {
			t.Fatal("Store aceitou estrutura inválida")
		}
	})
	t.Run("objeto é diretório", func(t *testing.T) {
		root := t.TempDir()
		path, err := localstorage.RelativePath(reference())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, path), 0700); err != nil {
			t.Fatal(err)
		}
		store, err := localstorage.New(root)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		if _, err := store.Open(context.Background(), reference()); err == nil {
			t.Fatal("diretório aceito como conteúdo")
		}
		if _, err := store.Store(context.Background(), reference(), strings.NewReader("a")); err == nil {
			t.Fatal("diretório substituído por objeto")
		}
	})
}
