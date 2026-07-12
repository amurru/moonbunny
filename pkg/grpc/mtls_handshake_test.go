package grpc_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"shodow/moonbunny/pkg/certs"
	"shodow/moonbunny/pkg/config"
	grpcserver "shodow/moonbunny/pkg/grpc"
	pb "shodow/moonbunny/proto"
)

// TestMTLSHandshake drives a full mutual-TLS gRPC call: the server loads
// generated certs via transportCredentials, and a real client authenticates with
// the CA and a client certificate.
func TestMTLSHandshake(t *testing.T) {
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

	srv, err := grpcserver.NewServer(cfg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })

	// NewGRPCServer installs the mTLS transport credentials.
	g, err := srv.NewGRPCServer()
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = g.Serve(ln) }()
	t.Cleanup(g.GracefulStop)

	// Client: trust the CA, present a client cert (the generated server cert
	// carries clientAuth EKU, so it doubles as the client cert here).
	caPEM, err := os.ReadFile(filepath.Join(dir, certs.CAFile))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("failed to parse CA")
	}
	clientCert, err := tls.LoadX509KeyPair(
		filepath.Join(dir, certs.CertFile), filepath.Join(dir, certs.KeyFile))
	if err != nil {
		t.Fatalf("load client keypair: %v", err)
	}
	creds := credentials.NewTLS(&tls.Config{
		RootCAs:      pool,
		Certificates: []tls.Certificate{clientCert},
		ServerName:   "localhost",
	})

	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(creds))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	h, err := pb.NewStatusServiceClient(conn).GetHealth(context.Background(), &pb.HealthRequest{})
	if err != nil {
		t.Fatalf("GetHealth over mTLS: %v", err)
	}
	if h.Status != pb.HealthStatus_HEALTH_STATUS_SERVING {
		t.Fatalf("status = %v", h.Status)
	}

	// A client with no certificate must be rejected (RequireAndVerifyClientCert).
	noCertCreds := credentials.NewTLS(&tls.Config{
		RootCAs:    pool,
		ServerName: "localhost",
	})
	conn2, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(noCertCreds))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn2.Close() }()
	if _, err := pb.NewStatusServiceClient(conn2).GetHealth(context.Background(), &pb.HealthRequest{}); err == nil {
		t.Fatal("expected mTLS to reject a client with no certificate")
	}
}
