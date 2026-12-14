package mtls

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"os"
)

// NewClient builds a direct HTTPS client with dedicated server trust and a client certificate.
func NewClient(config Config) (*http.Client, error) {
	roots, err := loadServerCAs(config.ServerCAFile)
	if err != nil {
		return nil, err
	}
	certificate, err := tls.LoadX509KeyPair(config.ClientCertificateFile, config.ClientKeyFile)
	if err != nil {
		return nil, errors.New("não foi possível carregar o certificado e a chave da identidade do worker")
	}
	return &http.Client{
		Transport: &transport{base: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:   tls.VersionTLS12,
				RootCAs:      roots,
				Certificates: []tls.Certificate{certificate},
			},
			ForceAttemptHTTP2: true,
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

func loadServerCAs(path string) (*x509.CertPool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("não foi possível ler a CA do serviço de mídia")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("o arquivo de confiança do serviço de mídia exige certificados PEM")
	}
	return roots, nil
}
