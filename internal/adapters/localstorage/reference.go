package localstorage

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"unicode/utf8"

	domain "github.com/Framoryx/framoryx-worker-extract/internal/domain/extraction"
)

// RelativePath returns the deterministic local name of an opaque object reference.
func RelativePath(reference domain.ObjectReference) (string, error) {
	if err := reference.Validate(); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidReference, err)
	}
	hash := sha256.New()
	for _, value := range []string{reference.Bucket, reference.Key, reference.VersionID} {
		if !utf8.ValidString(value) {
			return "", fmt.Errorf("%w: texto deve ser UTF-8 válido", ErrInvalidReference)
		}
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(value)))
		_, _ = hash.Write(length[:])
		_, _ = hash.Write([]byte(value))
	}
	return "objects/" + hex.EncodeToString(hash.Sum(nil)) + ".data", nil
}
