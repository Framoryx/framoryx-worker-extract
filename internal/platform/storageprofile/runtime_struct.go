package storageprofile

import "github.com/Framoryx/framoryx-worker-extract/internal/adapters/localstorage"

// Runtime holds the storage adapters selected by the worker profile.
type Runtime struct {
	Profile  string
	Sources  *localstorage.Store
	Archives *localstorage.Store
}
