package localstorage

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"

	application "github.com/Framoryx/framoryx-worker-extract/internal/application/extraction"
	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

// Import atomically adds bytes to an immutable local object, accepting identical retries.
func (s *Store) Import(ctx context.Context, reference domain.ObjectReference, body io.Reader) (receipt application.UploadReceipt, err error) {
	if err := s.check(ctx); err != nil {
		return receipt, err
	}
	if body == nil {
		return receipt, fmt.Errorf("%w: conteúdo ausente", ErrInvalidInput)
	}
	name, err := RelativePath(reference)
	if err != nil {
		return receipt, err
	}
	if err := s.root.MkdirAll("objects", 0700); err != nil {
		return receipt, fmt.Errorf("preparar objetos locais: %w", err)
	}
	temporaryName := "objects/.pending-" + rand.Text()
	file, err := s.root.OpenFile(temporaryName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return receipt, fmt.Errorf("criar objeto temporário: %w", err)
	}
	defer func() {
		if removeErr := s.root.Remove(temporaryName); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("remover objeto temporário: %w", removeErr))
		}
	}()
	hash := sha256.New()
	size, copyErr := io.Copy(io.MultiWriter(file, hash), contextReader{ctx: ctx, reader: body})
	if copyErr == nil {
		copyErr = file.Sync()
	}
	closeErr := file.Close()
	if err := errors.Join(copyErr, closeErr, ctx.Err()); err != nil {
		return receipt, fmt.Errorf("gravar objeto temporário: %w", err)
	}
	if err := s.root.Link(temporaryName, name); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return receipt, fmt.Errorf("confirmar objeto local: %w", err)
		}
		if err := s.matchExisting(ctx, reference, hash.Sum(nil), size); err != nil {
			return receipt, err
		}
	}
	if err := s.syncObjects(); err != nil {
		return receipt, err
	}
	return application.UploadReceipt{Object: reference, SizeBytes: size}, nil
}

func (s *Store) matchExisting(ctx context.Context, reference domain.ObjectReference, expected []byte, size int64) error {
	file, err := s.Open(ctx, reference)
	if err != nil {
		return err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(hash, contextReader{ctx: ctx, reader: file})
	if err := errors.Join(copyErr, file.Close(), ctx.Err()); err != nil {
		return fmt.Errorf("comparar objeto local: %w", err)
	}
	if written != size || !bytes.Equal(hash.Sum(nil), expected) {
		return ErrConflict
	}
	return nil
}

func (s *Store) syncObjects() error {
	directory, err := s.root.Open("objects")
	if err != nil {
		return fmt.Errorf("abrir diretório de objetos: %w", err)
	}
	if err := errors.Join(directory.Sync(), directory.Close()); err != nil {
		return fmt.Errorf("sincronizar diretório de objetos: %w", err)
	}
	return nil
}
