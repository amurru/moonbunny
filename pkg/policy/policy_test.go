package policy

import (
	"testing"
	"time"
)

func TestPolicyRoundTrip(t *testing.T) {
	original := Policy{
		Name: "restricted", Description: "demo", Active: true,
		CreatedAt:        time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC),
		UpdatedAt:        time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC),
		MaxExecutionTime: 30 * time.Second, MaxMemoryMB: 256,
		AllowedModules: []string{"io"}, BlockedModules: []string{"os"},
		MaxFileOperations: 10, MaxNetworkConnections: 2, AllowNetworkAccess: true,
		EnableSandbox: true, RestrictFilesystem: true, RestrictNetwork: false,
		CustomRules: map[string]string{"paths": "/tmp"},
	}
	back := PolicyFromProto(original.ToProto())
	if back.Name != original.Name || back.MaxMemoryMB != 256 ||
		back.MaxExecutionTime != 30*time.Second || back.EnableSandbox != true ||
		len(back.AllowedModules) != 1 || back.CustomRules["paths"] != "/tmp" {
		t.Fatalf("round-trip lost data: %+v", back)
	}
}

func TestBuiltinDefaultIsOpen(t *testing.T) {
	d := BuiltinDefault()
	if d.Name != "default" || d.Active != true {
		t.Fatalf("default policy should be active, got %+v", d)
	}
	if d.EnableSandbox || d.RestrictFilesystem || d.RestrictNetwork ||
		d.MaxMemoryMB != 0 || d.MaxExecutionTime != 0 {
		t.Fatalf("default must be open/full-access, got %+v", d)
	}
}
