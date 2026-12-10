package coordination_test

import "net/http"

type capturedRequest struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}
