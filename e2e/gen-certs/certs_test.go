package main

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateCerts(t *testing.T) {
	dir := t.TempDir()
	if err := GenerateCerts(dir); err != nil {
		t.Fatalf("GenerateCerts: %v", err)
	}

	ca := loadCert(t, filepath.Join(dir, "ca.crt"))
	pool := x509.NewCertPool()
	pool.AddCert(ca)

	// Server cert verifies against the CA and carries the moonbunny SAN.
	srv := loadCert(t, filepath.Join(dir, "server.crt"))
	if _, err := srv.Verify(x509.VerifyOptions{
		Roots:     pool,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		t.Fatalf("server cert does not verify against CA: %v", err)
	}
	if !hasDNS(srv, "moonbunny") {
		t.Fatalf("server cert missing SAN moonbunny: %v", srv.DNSNames)
	}

	// Client cert verifies against the CA.
	client := loadCert(t, filepath.Join(dir, "client.crt"))
	if _, err := client.Verify(x509.VerifyOptions{
		Roots:     pool,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err != nil {
		t.Fatalf("client cert does not verify against CA: %v", err)
	}

	// Rogue client cert must NOT verify against the trusted CA.
	rogue := loadCert(t, filepath.Join(dir, "rogue-client.crt"))
	if _, err := rogue.Verify(x509.VerifyOptions{
		Roots:     pool,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err == nil {
		t.Fatal("rogue client cert must NOT verify against the trusted CA")
	}

	// Every key file exists and is non-empty.
	for _, name := range []string{"ca", "server", "client", "rogue-ca", "rogue-client"} {
		fi, err := os.Stat(filepath.Join(dir, name+".key"))
		if err != nil || fi.Size() == 0 {
			t.Fatalf("missing or empty key for %s", name)
		}
	}
}

func loadCert(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	block, _ := pem.Decode(b)
	if block == nil {
		t.Fatalf("no PEM block in %s", path)
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return c
}

func hasDNS(c *x509.Certificate, dns string) bool {
	for _, d := range c.DNSNames {
		if d == dns {
			return true
		}
	}
	return false
}
