package localstorage

import "os"

// Store keeps immutable local objects below an opened directory.
type Store struct {
	root *os.Root
}
