package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSetGetKeyScalars(t *testing.T) {
	cfg := DefaultConfig()

	cases := []struct{ key, value string }{
		{"grpc.port", "60000"},
		{"grpc.host", "127.0.0.1"},
		{"mcp.port", "60001"},
		{"lua.max_memory_mb", "512"},
		{"lua.timeout_seconds", "30"},
		{"server.name", "test-instance"},
	}
	for _, c := range cases {
		if err := SetKey(cfg, c.key, c.value); err != nil {
			t.Fatalf("SetKey(%s): %v", c.key, err)
		}
		got, err := GetKey(cfg, c.key)
		if err != nil {
			t.Fatalf("GetKey(%s): %v", c.key, err)
		}
		if got != c.value {
			t.Errorf("GetKey(%s) = %q, want %q", c.key, got, c.value)
		}
	}
}

func TestSetKeyAllocatesNilSubstruct(t *testing.T) {
	cfg := DefaultConfig() // Logging is nil by default
	if err := SetKey(cfg, "logging.remote_enabled", "true"); err != nil {
		t.Fatalf("SetKey logging.remote_enabled: %v", err)
	}
	if err := SetKey(cfg, "logging.remote_endpoint", "udp://admin:5140"); err != nil {
		t.Fatalf("SetKey logging.remote_endpoint: %v", err)
	}
	if got, _ := GetKey(cfg, "logging.remote_enabled"); got != "true" {
		t.Errorf("remote_enabled = %q, want true", got)
	}
	if got, _ := GetKey(cfg, "logging.remote_endpoint"); got != "udp://admin:5140" {
		t.Errorf("remote_endpoint = %q", got)
	}
}

func TestSetKeyBoolParseError(t *testing.T) {
	cfg := DefaultConfig()
	if err := SetKey(cfg, "logging.remote_enabled", "notabool"); err == nil {
		t.Fatal("expected error for invalid bool")
	}
}

func TestSetKeyIntParseError(t *testing.T) {
	cfg := DefaultConfig()
	if err := SetKey(cfg, "grpc.port", "abc"); err == nil {
		t.Fatal("expected error for invalid int")
	}
}

func TestSetKeyUnknown(t *testing.T) {
	cfg := DefaultConfig()
	if err := SetKey(cfg, "grpc.nope", "1"); err == nil {
		t.Fatal("expected error for unknown key")
	}
	if err := SetKey(cfg, "bogus.port", "1"); err == nil {
		t.Fatal("expected error for unknown top-level key")
	}
}

func TestGetKeyNilSubstruct(t *testing.T) {
	cfg := DefaultConfig() // Logging is nil
	if got, _ := GetKey(cfg, "logging.remote_endpoint"); got != "" {
		t.Errorf("expected empty for nil substruct, got %q", got)
	}
}

func TestLoadSaveFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "moonbunny.json")

	cfg := DefaultConfig()
	if err := SetKey(cfg, "grpc.port", "4242"); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(cfg, "logging.remote_endpoint", "udp://h:1"); err != nil {
		t.Fatal(err)
	}

	if err := SaveFile(path, cfg); err != nil {
		t.Fatalf("SaveFile: %v", err)
	}
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if got, _ := GetKey(loaded, "grpc.port"); got != "4242" {
		t.Errorf("grpc.port = %q, want 4242", got)
	}
	if got, _ := GetKey(loaded, "logging.remote_endpoint"); got != "udp://h:1" {
		t.Errorf("remote_endpoint = %q", got)
	}
}

func TestLoadFileMissingReturnsDefault(t *testing.T) {
	cfg, err := LoadFile(filepath.Join(t.TempDir(), "does-not-exist.json"))
	if err != nil {
		t.Fatalf("LoadFile missing: %v", err)
	}
	if cfg.GRPC.Port != 50051 {
		t.Fatalf("expected default port, got %d", cfg.GRPC.Port)
	}
}

func TestLoadFileMalformed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not json"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(path); err == nil {
		t.Fatal("expected parse error")
	}
}
