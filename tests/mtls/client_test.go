package mtls_test

import (
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Framoryx/framoryx-worker-extract/internal/platform/mtls"
)

func TestMutualTLSAuthenticatesBothPeers(t *testing.T) {
	serverCA, clientCA := ca(t, "Mídia"), ca(t, "Worker")
	serverID := issue(t, &serverCA, &x509.Certificate{
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	workerURI := &url.URL{Scheme: "urn", Opaque: "framoryx:worker:teste"}
	clientID := issue(t, &clientCA, &x509.Certificate{
		URIs: []*url.URL{workerURI}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	})
	config := mtls.Config{ServerCAFile: serverCA.certPath, ClientCertificateFile: clientID.certPath, ClientKeyFile: clientID.keyPath}
	var served atomic.Int32
	s := server(t, serverID, clientCA, func(w http.ResponseWriter, r *http.Request) {
		served.Add(1)
		uris := r.TLS.VerifiedChains[0][0].URIs
		if len(uris) != 1 || uris[0].String() != workerURI.String() || r.Header.Get("Authorization") != "" {
			t.Errorf("identidade do cliente diverge do certificado: %v", uris)
		}
		http.Redirect(w, r, "/redirecionado", http.StatusTemporaryRedirect)
	})
	newClient := func(t *testing.T, config mtls.Config) *http.Client {
		t.Helper()
		client, err := mtls.NewClient(config)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(client.CloseIdleConnections)
		return client
	}
	t.Run("certificado e URI enviados somente ao primeiro destino", func(t *testing.T) {
		client := newClient(t, config)
		response, err := client.Get(s.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusTemporaryRedirect || served.Load() != 1 {
			t.Fatal("o transporte seguiu o redirecionamento")
		}
	})
	t.Run("servidor reprova ausência de certificado", func(t *testing.T) {
		if _, err := s.Client().Get(s.URL); err == nil {
			t.Fatal("servidor aceitou um cliente sem certificado")
		}
	})
	t.Run("servidor reprova certificado de outra CA", func(t *testing.T) {
		other := issue(t, &serverCA, &x509.Certificate{ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
		wrong := config
		wrong.ClientCertificateFile, wrong.ClientKeyFile = other.certPath, other.keyPath
		if _, err := newClient(t, wrong).Get(s.URL); err == nil {
			t.Fatal("servidor aceitou identidade não confiável")
		}
	})
	t.Run("CA do servidor é dedicada", func(t *testing.T) {
		wrong := config
		wrong.ServerCAFile = clientCA.certPath
		_, err := newClient(t, wrong).Get(s.URL)
		var untrusted x509.UnknownAuthorityError
		if !errors.As(err, &untrusted) {
			t.Fatalf("esperada rejeição da CA do servidor: %v", err)
		}
	})
	t.Run("nome do servidor precisa corresponder", func(t *testing.T) {
		wrong := issue(t, &serverCA, &x509.Certificate{
			DNSNames: []string{"midia.example.test"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		})
		remote := server(t, wrong, clientCA, func(http.ResponseWriter, *http.Request) { t.Error("hostname incorreto aceito") })
		_, err := newClient(t, config).Get(remote.URL)
		var mismatch x509.HostnameError
		if !errors.As(err, &mismatch) {
			t.Fatalf("esperada rejeição do hostname: %v", err)
		}
	})
	t.Run("HTTP é recusado antes da conexão", func(t *testing.T) {
		cleartext := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("HTTP alcançou servidor") }))
		defer cleartext.Close()
		if _, err := newClient(t, config).Post(cleartext.URL, "text/plain", strings.NewReader("teste")); err == nil {
			t.Fatal("transporte aceitou HTTP")
		}
	})
	if served.Load() != 1 {
		t.Errorf("requisição sem certificado confiável entrou no serviço: %d", served.Load())
	}
}

func TestInvalidCredentialFilesReturnSanitizedErrors(t *testing.T) {
	root, other := ca(t, "A"), ca(t, "B")
	for _, config := range []mtls.Config{
		{},
		{ServerCAFile: root.keyPath},
		{ServerCAFile: root.certPath, ClientCertificateFile: root.certPath},
		{ServerCAFile: root.certPath, ClientCertificateFile: root.certPath, ClientKeyFile: other.keyPath},
	} {
		client, err := mtls.NewClient(config)
		if err == nil || client != nil {
			t.Fatal("configuração inválida aceita")
		}
		for _, path := range []string{config.ServerCAFile, config.ClientCertificateFile, config.ClientKeyFile} {
			if path != "" && strings.Contains(err.Error(), path) {
				t.Fatal("o erro expôs o caminho do material da identidade")
			}
		}
	}
}
