package certs

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "certs")
	if err := Generate(dir); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	ca := parseCert(t, filepath.Join(dir, CAFile))
	if !ca.IsCA {
		t.Fatal("ca.crt is not a CA")
	}

	srv := parseCert(t, filepath.Join(dir, CertFile))
	if srv.IsCA {
		t.Fatal("server cert should not be a CA")
	}
	if err := srv.CheckSignatureFrom(ca); err != nil {
		t.Fatalf("server cert not signed by CA: %v", err)
	}
	if len(srv.DNSNames) == 0 || srv.DNSNames[0] != "localhost" {
		t.Fatalf("expected localhost SAN, got %v", srv.DNSNames)
	}
	if len(srv.IPAddresses) == 0 || !srv.IPAddresses[0].Equal(net.ParseIP("127.0.0.1")) {
		t.Fatalf("expected 127.0.0.1 SAN, got %v", srv.IPAddresses)
	}

	keyPEM, err := os.ReadFile(filepath.Join(dir, KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		t.Fatal("key file is not PEM")
	}
	if _, err := x509.ParseECPrivateKey(block.Bytes); err != nil {
		t.Fatalf("parse EC key: %v", err)
	}
}

func parseCert(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatalf("%s is not PEM", path)
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return c
}
