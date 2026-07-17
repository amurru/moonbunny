package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPackUnpackRoundTrip(t *testing.T) {
	cfg := &Config{
		GRPC: &GRPCConfig{Port: 12345, Host: "127.0.0.1", MaxRecvMsgSize: 4096},
		MCP:  &MCPConfig{Port: 12346, Host: "127.0.0.1"},
		Lua:  &LuaConfig{MaxMemory: 256, Timeout: 5},
	}

	packed, err := PackMBXC(cfg)
	if err != nil {
		t.Fatalf("PackMBXC: %v", err)
	}

	out, err := UnpackMBXC(packed)
	if err != nil {
		t.Fatalf("UnpackMBXC: %v", err)
	}
	if out.GRPC.Port != 12345 || out.GRPC.MaxRecvMsgSize != 4096 ||
		out.MCP.Port != 12346 || out.Lua.MaxMemory != 256 {
		t.Fatalf("round-trip mismatch: %+v", out)
	}
}

func TestUnpackRejectsCorruptChecksum(t *testing.T) {
	packed, err := PackMBXC(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	// Flip a byte inside the config-data region (offset 20 is past the header,
	// inside the JSON payload for the default config).
	packed[20] ^= 0xFF
	if _, err := UnpackMBXC(packed); err == nil {
		t.Fatal("expected checksum mismatch error, got nil")
	}
}

func TestEmbeddedConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "moonbunny")
	// Write a fake binary larger than the 1024-byte read window.
	if err := os.WriteFile(binPath, make([]byte, 2048), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &Config{GRPC: &GRPCConfig{Port: 9999, Host: "1.2.3.4"}}
	if err := WriteEmbeddedConfig(binPath, cfg); err != nil {
		t.Fatalf("WriteEmbeddedConfig: %v", err)
	}

	out, err := ReadEmbeddedConfig(binPath)
	if err != nil {
		t.Fatalf("ReadEmbeddedConfig: %v", err)
	}
	if out.GRPC.Port != 9999 || out.GRPC.Host != "1.2.3.4" {
		t.Fatalf("embedded round-trip mismatch: %+v", out)
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(&Config{GRPC: &GRPCConfig{Port: 0}}); err == nil {
		t.Fatal("expected invalid-port error")
	}
	if err := Validate(&Config{Logging: &LoggingConfig{RemoteEnabled: true}}); err == nil {
		t.Fatal("expected missing-endpoint error")
	}
	if err := Validate(DefaultConfig()); err != nil {
		t.Fatalf("default config should validate: %v", err)
	}
}

func TestValidateMCPMTLS(t *testing.T) {
	// Enabled with a missing cert file must fail.
	cfg := &Config{MCP: &MCPConfig{Port: 50052, MTLS: MCPMTLS{Enabled: true, CertFile: "nope.crt"}}}
	if err := Validate(cfg); err == nil {
		t.Fatal("expected error when mcp.mtls enabled but cert file missing")
	}

	// Enabled with all three files present must pass.
	dir := t.TempDir()
	for _, name := range []string{"server.crt", "server.key", "ca.crt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cfg = &Config{MCP: &MCPConfig{
		Port: 50052,
		MTLS: MCPMTLS{
			Enabled:    true,
			CertFile:   filepath.Join(dir, "server.crt"),
			KeyFile:    filepath.Join(dir, "server.key"),
			CACertFile: filepath.Join(dir, "ca.crt"),
		},
	}}
	if err := Validate(cfg); err != nil {
		t.Fatalf("expected valid mcp.mtls config to pass: %v", err)
	}

	// Disabled (default) must never validate cert paths.
	if err := Validate(DefaultConfig()); err != nil {
		t.Fatalf("default config should validate: %v", err)
	}
}
