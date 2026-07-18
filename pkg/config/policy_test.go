package config

import (
	"encoding/json"
	"testing"
)

func TestPolicySectionRoundTrip(t *testing.T) {
	raw := `{"policy":{"policies":[{"name":"restricted","max_memory_mb":256,"allowed_modules":["io"],"enable_sandbox":true}]}}`
	var c Config
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if c.Policy == nil || len(c.Policy.Policies) != 1 {
		t.Fatalf("policy not parsed: %+v", c.Policy)
	}
	p := c.Policy.Policies[0]
	if p.Name != "restricted" || p.MaxMemoryMB != 256 || !p.EnableSandbox || len(p.AllowedModules) != 1 {
		t.Fatalf("fields lost: %+v", p)
	}
	out, err := json.Marshal(&c)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var c2 Config
	if err := json.Unmarshal(out, &c2); err != nil {
		t.Fatalf("re-unmarshal: %v", err)
	}
	if c2.Policy.Policies[0].Name != "restricted" {
		t.Fatalf("round-trip failed: %s", out)
	}
}
