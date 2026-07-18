package policy

import (
	"sync"
	"testing"
	"time"
)

func TestSeedBaseAndDefaultSeeding(t *testing.T) {
	s := NewMemoryStore()
	skipped := s.SeedBase([]Policy{{Name: ""}, {Name: "base1", Active: true}})
	if len(skipped) != 1 || skipped[0] != "" {
		t.Fatalf("expected empty-name entry skipped, got %v", skipped)
	}
	if d, ok := s.Get("default"); !ok || d.Name != "default" {
		t.Fatalf("default not seeded: %v %v", d, ok)
	}
	if b, ok := s.Get("base1"); !ok || !b.Active {
		t.Fatalf("base1 not loaded: %v %v", b, ok)
	}
}

func TestConfigDefaultOverridesBuiltin(t *testing.T) {
	s := NewMemoryStore()
	s.SeedBase([]Policy{{Name: "default", MaxMemoryMB: 7, Active: true}})
	d, ok := s.Get("default")
	if !ok || d.MaxMemoryMB != 7 {
		t.Fatalf("config default should override builtin, got %+v ok=%v", d, ok)
	}
}

func TestSetOverlayShadowsBase(t *testing.T) {
	s := NewMemoryStore()
	s.SeedBase([]Policy{{Name: "p", MaxMemoryMB: 10}})
	if got, _ := s.Get("p"); got.MaxMemoryMB != 10 {
		t.Fatalf("base value wrong: %v", got)
	}
	s.Set(Policy{Name: "p", MaxMemoryMB: 99})
	if got, _ := s.Get("p"); got.MaxMemoryMB != 99 {
		t.Fatalf("overlay should shadow base: %v", got)
	}
}

func TestDeleteTombstonesBaseUntilReseed(t *testing.T) {
	s := NewMemoryStore()
	s.SeedBase([]Policy{{Name: "p"}})
	if !s.Delete("p") {
		t.Fatal("delete should succeed on base entry")
	}
	if _, ok := s.Get("p"); ok {
		t.Fatal("base entry should be hidden by tombstone")
	}
	if pols, _ := s.List("", false); containsName(pols, "p") {
		t.Fatal("tombstoned entry should not appear in list")
	}
	s.SeedBase([]Policy{{Name: "p"}})
	if _, ok := s.Get("p"); !ok {
		t.Fatal("re-seed should clear tombstone")
	}
}

func TestDeleteOverlayOnly(t *testing.T) {
	s := NewMemoryStore()
	s.Set(Policy{Name: "overlay1"})
	if !s.Delete("overlay1") {
		t.Fatal("delete overlay should succeed")
	}
	if _, ok := s.Get("overlay1"); ok {
		t.Fatal("overlay entry should be gone")
	}
}

func TestListFilterAndActiveOnly(t *testing.T) {
	s := NewMemoryStore()
	s.SeedBase([]Policy{{Name: "alpha", Active: true}, {Name: "beta", Active: false}})
	pols, total := s.List("alp", false)
	if total != 1 || pols[0].Name != "alpha" {
		t.Fatalf("filter wrong: %v total=%d", pols, total)
	}
	active, total := s.List("", true)
	// base: alpha(active) + beta(inactive) + default(active) -> 2 active
	if total != 2 {
		t.Fatalf("active_only total wrong: %d (%v)", total, active)
	}
}

func TestAuditLogRecordsAndFilters(t *testing.T) {
	s := NewMemoryStore()
	s.Audit(AuditEntry{Action: "set", Name: "p1", Message: "policy p1 set"})
	s.Audit(AuditEntry{Action: "delete", Name: "p1", Message: "policy p1 deleted"})
	all := s.AuditLog("", time.Time{}, 0)
	if len(all) != 2 {
		t.Fatalf("expected 2 audit entries, got %d", len(all))
	}
	onlyP1 := s.AuditLog("p1", time.Time{}, 0)
	if len(onlyP1) != 2 {
		t.Fatalf("name filter wrong: %d", len(onlyP1))
	}
	limited := s.AuditLog("", time.Time{}, 1)
	if len(limited) != 1 {
		t.Fatalf("limit wrong: %d", len(limited))
	}
}

func TestStoreSetRejectsDefault(t *testing.T) {
	s := NewMemoryStore()
	if _, err := s.Set(Policy{Name: "default", EnableSandbox: true}); err == nil {
		t.Fatal("store.Set should reject the reserved default name")
	}
	// built-in default must remain the open one, not the attempted shadow
	d, ok := s.Get("default")
	if !ok || d.EnableSandbox {
		t.Fatalf("built-in default must remain open, got %+v ok=%v", d, ok)
	}
}

func TestStoreConcurrent(t *testing.T) {
	s := NewMemoryStore()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s.Set(Policy{Name: ""})
			_, _ = s.List("", false)
			_, _ = s.Get("default")
		}(i)
	}
	wg.Wait()
}

func containsName(ps []Policy, n string) bool {
	for _, p := range ps {
		if p.Name == n {
			return true
		}
	}
	return false
}
