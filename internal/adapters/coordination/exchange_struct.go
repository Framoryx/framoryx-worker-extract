package coordination

import "net/http"

type exchange struct {
	status    int
	header    http.Header
	body      []byte
	oversized bool
}
