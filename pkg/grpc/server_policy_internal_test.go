package grpc

import (
	"testing"

	"shodow/moonbunny/pkg/config"
)

// TestNewServerSeedsPolicyStore is a white-box check (package grpc) that
// NewServer seeds the policy store from config: built-in default present,
// config base policies loaded, malformed entries skipped non-fatally.
func TestNewServerSeedsPolicyStore(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Policy = &config.PolicyConfig{Policies: []config.PolicyDef{
		{Name: "basep", Active: true, MaxMemoryMB: 128},
		{Name: ""},                                // empty name -> skipped by SeedBase
		{Name: "baddur", MaxExecutionTime: "nope"}, // invalid duration -> skipped by configToPolicy
	}}
	srv, err := NewServer(cfg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })

	if _, ok := srv.policy.Get("default"); !ok {
		t.Fatal("built-in default policy should be seeded")
	}
	got, ok := srv.policy.Get("basep")
	if !ok || got.MaxMemoryMB != 128 {
		t.Fatalf("basep not seeded from config: %+v ok=%v", got, ok)
	}
	if _, ok := srv.policy.Get("baddur"); ok {
		t.Fatal("malformed-duration policy should be skipped")
	}
	if _, ok := srv.policy.Get(""); ok {
		t.Fatal("empty-name policy should be skipped")
	}
}
