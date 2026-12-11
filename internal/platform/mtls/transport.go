package mtls

import (
	"errors"
	"net/http"
)

// RoundTrip sends requests only over HTTPS.
func (t *transport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Scheme != "https" {
		if request.Body != nil {
			_ = request.Body.Close()
		}
		return nil, errors.New("o transporte mTLS exige HTTPS")
	}
	return t.base.RoundTrip(request)
}

// CloseIdleConnections closes pooled connections without interrupting active calls.
func (t *transport) CloseIdleConnections() {
	t.base.CloseIdleConnections()
}
