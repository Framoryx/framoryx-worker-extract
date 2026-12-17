package storageprofile

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/Framoryx/framoryx-worker-extract/internal/adapters/localstorage"
)

// ErrInvalidProfile indicates an unsupported profile or incomplete storage configuration.
var ErrInvalidProfile = errors.New("perfil de armazenamento inválido")

// Load selects local adapters only when the local profile is explicitly enabled.
func Load(getenv func(string) string) (*Runtime, error) {
	if getenv == nil {
		return nil, ErrInvalidProfile
	}
	profile := getenv("FRAMORYX_PROFILE")
	if profile == "" {
		profile = "default"
	}
	if profile == "default" {
		return &Runtime{Profile: profile}, nil
	}
	if profile != "local" {
		return nil, fmt.Errorf("%w: perfil desconhecido", ErrInvalidProfile)
	}
	root := getenv("FRAMORYX_LOCAL_STORAGE_ROOT")
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("%w: informe uma raiz local absoluta", ErrInvalidProfile)
	}
	sources, err := localstorage.New(filepath.Join(root, "sources"))
	if err != nil {
		return nil, fmt.Errorf("inicializar armazenamento local da origem: %w", err)
	}
	archives, err := localstorage.New(filepath.Join(root, "archives"))
	if err != nil {
		return nil, errors.Join(fmt.Errorf("inicializar armazenamento local dos arquivos: %w", err), sources.Close())
	}
	return &Runtime{Profile: profile, Sources: sources, Archives: archives}, nil
}

// Close releases the local storage handles while preserving stored files.
func (r *Runtime) Close() error {
	if r == nil || r.Sources == nil {
		return nil
	}
	return errors.Join(r.Sources.Close(), r.Archives.Close())
}
