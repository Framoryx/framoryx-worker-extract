package processing_test

import "io"

type closer struct {
	io.Reader
	err error
}
