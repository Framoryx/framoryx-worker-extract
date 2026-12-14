package localstorage

import "io"

type contextReadCloser struct {
	reader contextReader
	closer io.Closer
}
