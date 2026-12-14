package mtls

import "net/http"

type transport struct {
	base *http.Transport
}
