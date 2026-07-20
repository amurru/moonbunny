package policy

import (
	"strings"
	"testing"
)

func TestValidateAcceptsOpen(t *testing.T) {
	errs, warns := Validate(BuiltinDefault())
	if len(errs) != 0 {
		t.Fatalf("default should be valid, got errs=%v", errs)
	}
	if len(warns) != 0 {
		t.Fatalf("open policy should produce no warnings, got %v", warns)
	}
}

func TestValidateHardErrors(t *testing.T) {
	cases := []Policy{
		{Name: ""},                   // empty name
		{Name: "x", MaxMemoryMB: -1}, // negative memory
	}
	for _, c := range cases {
		if errs, _ := Validate(c); len(errs) == 0 {
			t.Fatalf("expected hard error for %+v", c)
		}
	}
}

func TestValidateEnforcedCapabilityFieldsNoWarning(t *testing.T) {
	// As of SP3 the capability/sandbox fields are enforced; none should warn
	// "not enforced".
	p := Policy{
		Name: "locked", EnableSandbox: true,
		RestrictFilesystem: true, RestrictNetwork: true,
		AllowedModules: []string{"io"}, BlockedModules: []string{"debug"},
		CustomRules: map[string]string{"fs_allow": "/tmp"},
	}
	errs, warns := Validate(p)
	if len(errs) != 0 {
		t.Fatalf("expected no hard errors, got %v", errs)
	}
	for _, w := range warns {
		if strings.Contains(w, "not enforced") {
			t.Fatalf("enforced capability field should not warn 'not enforced': %q", w)
		}
	}
}

func TestValidateMemoryStillWarns(t *testing.T) {
	_, warns := Validate(Policy{Name: "mem", MaxMemoryMB: 16})
	var found bool
	for _, w := range warns {
		if strings.Contains(w, "max_memory_mb") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected a max_memory_mb advisory warning")
	}
}

func TestValidateRestrictFSNoAllowlistAdvisory(t *testing.T) {
	_, warns := Validate(Policy{Name: "fs", RestrictFilesystem: true})
	var found bool
	for _, w := range warns {
		if strings.Contains(w, "fs_allow") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected an fs_allow advisory when restrict_filesystem has no allowlist")
	}
}
