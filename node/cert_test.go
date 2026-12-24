package node

import (
	"crypto/tls"
	"path/filepath"
	"testing"
)

func Test_generateSelfSslCertificate(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "1.pem")
	keyPath := filepath.Join(dir, "1.key")

	if err := generateSelfSslCertificate("domain.com", certPath, keyPath); err != nil {
		t.Fatalf("generateSelfSslCertificate failed: %v", err)
	}
	if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
		t.Fatalf("LoadX509KeyPair failed: %v", err)
	}
}
