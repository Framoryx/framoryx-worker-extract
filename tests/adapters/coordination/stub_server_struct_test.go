package coordination_test

import (
	"net/http/httptest"
	"sync"
)

type stubServer struct {
	server   *httptest.Server
	mu       sync.Mutex
	requests []capturedRequest
}
