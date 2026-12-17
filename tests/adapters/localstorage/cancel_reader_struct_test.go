package localstorage_test

import "context"

type cancelReader struct {
	cancel context.CancelFunc
	read   bool
}
