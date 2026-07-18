package policy

import (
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

func TestValidateWarningsForUnenforcedFields(t *testing.T) {
	p := Policy{Name: "locked", EnableSandbox: true, RestrictFilesystem: true, AllowedModules: []string{"io"}}
	errs, warns := Validate(p)
	if len(errs) != 0 {
		t.Fatalf("expected no hard errors, got %v", errs)
	}
	if len(warns) == 0 {
		t.Fatalf("expected warnings about unenforced fields, got none")
	}
}
