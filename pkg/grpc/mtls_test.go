package grpc

import (
	"path/filepath"
	"testing"

	"shodow/moonbunny/pkg/certs"
	"shodow/moonbunny/pkg/config"
)

// TestTransportCredentialsWithGeneratedCerts verifies the gRPC server can load
// certificates produced by pkg/certs and build mTLS credentials from them.
func TestTransportCredentialsWithGeneratedCerts(t *testing.T) {
	dir := t.TempDir()
	if err := certs.Generate(dir); err != nil {
		t.Fatalf("certs.Generate: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.Auth = &config.AuthConfig{}
	cfg.Auth.MTLS.Enabled = true
	cfg.Auth.MTLS.CertFile = filepath.Join(dir, certs.CertFile)
	cfg.Auth.MTLS.KeyFile = filepath.Join(dir, certs.KeyFile)
	cfg.Auth.MTLS.CACertFile = filepath.Join(dir, certs.CAFile)

	s, err := NewServer(cfg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer func() { _ = s.Stop() }()

	creds, err := s.transportCredentials()
	if err != nil {
		t.Fatalf("transportCredentials: %v", err)
	}
	if creds == nil {
		t.Fatal("expected non-nil credentials when mTLS is enabled")
	}

	// mTLS disabled -> nil credentials, no error.
	cfg.Auth.MTLS.Enabled = false
	s2, _ := NewServer(cfg)
	defer func() { _ = s2.Stop() }()
	if c, err := s2.transportCredentials(); err != nil || c != nil {
		t.Fatalf("expected nil creds when disabled, got %v (err %v)", c, err)
	}
}
