package mtls

// Config identifies the PEM files for server trust and the worker's TLS identity.
type Config struct {
	ServerCAFile          string
	ClientCertificateFile string
	ClientKeyFile         string
}
