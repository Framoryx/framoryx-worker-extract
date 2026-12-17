package localstorage

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

var _ application.SourceStorage = (*Store)(nil)
var _ application.ArchiveStorage = (*Store)(nil)

// New opens an absolute directory for immutable local objects.
func New(rootDirectory string) (*Store, error) {
	if !filepath.IsAbs(rootDirectory) {
		return nil, fmt.Errorf("%w: diretório absoluto obrigatório", ErrInvalidInput)
	}
	if err := os.MkdirAll(rootDirectory, 0700); err != nil {
		return nil, fmt.Errorf("preparar diretório local: %w", err)
	}
	root, err := os.OpenRoot(rootDirectory)
	if err != nil {
		return nil, fmt.Errorf("abrir diretório local: %w", err)
	}
	return &Store{root: root}, nil
}

// Close releases the local directory handle without deleting its objects.
func (s *Store) Close() error {
	if s == nil || s.root == nil {
		return os.ErrClosed
	}
	return s.root.Close()
}

// Open reads the requested object and transfers stream ownership to the caller.
func (s *Store) Open(ctx context.Context, reference domain.ObjectReference) (io.ReadCloser, error) {
	if err := s.check(ctx); err != nil {
		return nil, err
	}
	name, err := RelativePath(reference)
	if err != nil {
		return nil, err
	}
	file, err := s.root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("abrir objeto local: %w", err)
	}
	information, err := file.Stat()
	if err != nil || !information.Mode().IsRegular() {
		_ = file.Close()
		if err != nil {
			return nil, fmt.Errorf("consultar objeto local: %w", err)
		}
		return nil, fmt.Errorf("%w: objeto deve ser arquivo regular", ErrInvalidInput)
	}
	return &contextReadCloser{reader: contextReader{ctx: ctx, reader: file}, closer: file}, nil
}

// Store commits archive bytes without changing an existing object or owning the reader.
func (s *Store) Store(ctx context.Context, destination domain.ObjectReference, body io.Reader) (application.UploadReceipt, error) {
	return s.Import(ctx, destination, body)
}

func (s *Store) check(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("%w: contexto ausente", ErrInvalidInput)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s == nil || s.root == nil {
		return os.ErrClosed
	}
	return nil
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

func (r *contextReadCloser) Read(buffer []byte) (int, error) {
	return r.reader.Read(buffer)
}

func (r *contextReadCloser) Close() error {
	return r.closer.Close()
}
