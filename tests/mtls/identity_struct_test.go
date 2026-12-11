package mtls_test

import (
	"crypto/ed25519"
	"crypto/x509"
)

type identity struct {
	cert     *x509.Certificate
	key      ed25519.PrivateKey
	certPath string
	keyPath  string
}
