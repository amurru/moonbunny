package policy

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

const auditLimit = 1024

// Store is the policy management surface consumed by the gRPC PolicyService.
type Store interface {
	Get(name string) (Policy, bool)
	List(filter string, activeOnly bool) ([]Policy, int)
	Set(p Policy) ([]string, error) // returns validation warnings; rejects the reserved "default" name
	Delete(name string) bool
	Audit(e AuditEntry)
	AuditLog(name string, since time.Time, limit int) []AuditEntry
	SeedBase(ps []Policy) (skipped []string)
}

// MemoryStore holds read-only base policies plus a non-persistent runtime
// overlay and tombstones. base is immutable after SeedBase; re-calling
// SeedBase resets overlay + tombstones (restart semantics).
type MemoryStore struct {
	mu         sync.RWMutex
	base       map[string]Policy
	overlay    map[string]Policy
	tombstones map[string]struct{}

	auditMu sync.Mutex
	audit   []AuditEntry
}

// NewMemoryStore returns a store seeded with the built-in open default policy.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		base:       map[string]Policy{BuiltinDefault().Name: BuiltinDefault()},
		overlay:    map[string]Policy{},
		tombstones: map[string]struct{}{},
	}
}

func (s *MemoryStore) Get(name string) (Policy, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if p, ok := s.overlay[name]; ok {
		return p, true
	}
	if _, tombed := s.tombstones[name]; tombed {
		return Policy{}, false
	}
	if p, ok := s.base[name]; ok {
		return p, true
	}
	return Policy{}, false
}

func (s *MemoryStore) List(filter string, activeOnly bool) ([]Policy, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	merged := map[string]Policy{}
	for k, v := range s.base {
		merged[k] = v
	}
	for k, v := range s.overlay {
		merged[k] = v
	}
	filter = strings.ToLower(filter)
	out := make([]Policy, 0, len(merged))
	for name, p := range merged {
		if _, tombed := s.tombstones[name]; tombed {
			continue
		}
		if activeOnly && !p.Active {
			continue
		}
		if filter != "" && !strings.Contains(strings.ToLower(name), filter) {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, len(out)
}

// Set validates, then upserts into the overlay. It assumes the caller has
// already rejected hard field-validation errors; it still returns warnings so
// the gRPC layer can surface them. It enforces one store-level invariant: the
// reserved "default" name cannot be shadowed by a runtime overlay - the
// built-in owns it, and only SeedBase (config) may override it. This is
// defense-in-depth alongside the gRPC SetPolicy check (which also gates dry_run).
func (s *MemoryStore) Set(p Policy) ([]string, error) {
	if p.Name == "default" {
		return nil, fmt.Errorf("policy name \"default\" is reserved")
	}
	_, warnings := Validate(p)
	now := time.Now()
	p.UpdatedAt = now
	s.mu.Lock()
	if cur, ok := s.overlay[p.Name]; ok {
		p.CreatedAt = cur.CreatedAt
	} else if existing, okBase := s.base[p.Name]; okBase {
		p.CreatedAt = existing.CreatedAt
	} else {
		p.CreatedAt = now
	}
	s.overlay[p.Name] = p
	delete(s.tombstones, p.Name)
	s.mu.Unlock()
	return warnings, nil
}

func (s *MemoryStore) Delete(name string) bool {
	s.mu.Lock()
	_, inOverlay := s.overlay[name]
	_, inBase := s.base[name]
	if !inOverlay && !inBase {
		s.mu.Unlock()
		return false
	}
	if _, tombed := s.tombstones[name]; tombed && !inOverlay {
		s.mu.Unlock()
		return false
	}
	if inOverlay {
		delete(s.overlay, name)
	}
	s.tombstones[name] = struct{}{}
	s.mu.Unlock()
	return true
}

func (s *MemoryStore) Audit(e AuditEntry) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	s.audit = append(s.audit, e)
	if len(s.audit) > auditLimit {
		s.audit = s.audit[len(s.audit)-auditLimit:]
	}
}

func (s *MemoryStore) AuditLog(name string, since time.Time, limit int) []AuditEntry {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	out := make([]AuditEntry, 0, limit)
	for i := len(s.audit) - 1; i >= 0 && len(out) < limit; i-- {
		e := s.audit[i]
		if name != "" && e.Name != name {
			continue
		}
		if !since.IsZero() && e.Timestamp.Before(since) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// SeedBase loads read-only base policies from config. Malformed entries (those
// that fail validation, e.g. empty name) are skipped and their names returned.
// A config entry named "default" overrides the built-in. Re-seeding resets
// overlay + tombstones (simulates a restart).
func (s *MemoryStore) SeedBase(ps []Policy) (skipped []string) {
	s.mu.Lock()
	s.base = map[string]Policy{BuiltinDefault().Name: BuiltinDefault()}
	s.overlay = map[string]Policy{}
	s.tombstones = map[string]struct{}{}
	s.mu.Unlock()
	for _, p := range ps {
		errs, _ := Validate(p)
		if p.Name == "" || len(errs) > 0 {
			skipped = append(skipped, p.Name)
			continue
		}
		if p.CreatedAt.IsZero() {
			p.CreatedAt = time.Now()
		}
		if p.UpdatedAt.IsZero() {
			p.UpdatedAt = p.CreatedAt
		}
		s.mu.Lock()
		s.base[p.Name] = p
		s.mu.Unlock()
	}
	return skipped
}
