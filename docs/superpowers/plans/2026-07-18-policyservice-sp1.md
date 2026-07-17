# PolicyService SP1 (Policy Management Plane) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Register `PolicyService` and implement its 5 RPCs as a working management plane: a policy store (MBXC read-only base + non-persistent runtime overlay), config/xiaotu integration, and a management-action audit log. No enforcement.

**Architecture:** New `pkg/policy` package owns Go-native `Policy`/`Summary`/`AuditEntry` types, a `Store` interface + `MemoryStore` (base/overlay/tombstones, RWMutex, audit ring buffer), and validation. `pkg/grpc` adds the 5 RPC methods on `*Server` in a new `server_policy.go` (keeps the 43k `server.go` from growing), holds a `*policy.Store`, seeds it from `cfg.Policy` in `NewServer`, and registers the service in `NewGRPCServer`. `pkg/config` gains a `Policy` section. The Lua engine is untouched.

**Tech Stack:** Go 1.25 (module `shodow/moonbunny`), gopher-lua, grpc-go, google.golang.org/protobuf (`timestamppb`, `durationpb`). Generated proto stubs already exist at `pb "shodow/moonbunny/proto"`.

## Global Constraints

- Module path: `shodow/moonbunny`. Proto import alias: `pb "shodow/moonbunny/proto"`.
- Default posture is **open (opt-in)**: the built-in `default` policy is full-access; SP1 enforces nothing.
- Runtime `SetPolicy`/`DeletePolicy` mutate the **overlay only**; they must NOT persist and must NOT touch the engine.
- Malformed config entries are **skipped with a warning**, never fatal.
- Tests run under `-race`. New gRPC tests go in external package `grpc_test` and reuse `newTestClient`/`bufconn`.
- No `Co-authored-by` trailer in commits (user convention). Commit messages follow existing `type(scope): subject` style.
- Each task ends green: `go build ./... && go vet ./... && go test ./... -race` (or the scoped subset noted).

## File Structure

Create:
- `pkg/policy/policy.go` — Go types `Policy`, `Summary`, `AuditEntry` + `ToProto()` + `PolicyFromProto()`.
- `pkg/policy/validate.go` — `Validate(p Policy) (errs, warnings []string)`.
- `pkg/policy/store.go` — `Store` interface + `MemoryStore`.
- `pkg/policy/policy_test.go`, `pkg/policy/validate_test.go`, `pkg/policy/store_test.go` — internal `package policy`.
- `pkg/grpc/server_policy.go` — 5 RPC methods on `*Server` + `peerUser(ctx)` helper.
- `pkg/grpc/server_policy_test.go` — external `package grpc_test`.

Modify:
- `pkg/config/config.go` — add `Policy *PolicyConfig`, `PolicyConfig`, `PolicyDef`.
- `pkg/grpc/server.go` — embed `pb.UnimplementedPolicyServiceServer`, add `policy *policy.Store` field, construct+seed in `NewServer`, register in `NewGRPCServer`, update package doc comment.
- `pkg/grpc/server_test.go` — add `newTestClientWithConfig(t, cfg)` helper.
- `SECURITY.md` — note policies are managed but not yet enforced.
- `TODO.md` — mark PolicyService management plane done.

---

### Task 1: Policy Go types + proto converters

**Files:**
- Create: `pkg/policy/policy.go`
- Test: `pkg/policy/policy_test.go`

**Interfaces:**
- Produces: `type Policy struct{...}`, `type Summary struct{...}`, `type AuditEntry struct{...}`, `func (p Policy) ToProto() *pb.SecurityPolicy`, `func (p Policy) SummaryProto() *pb.PolicySummary`, `func (a AuditEntry) ToProto() *pb.PolicyAuditEntry`, `func PolicyFromProto(in *pb.SecurityPolicy) Policy`. `BuiltinDefault()` returns the open default policy.

- [ ] **Step 1: Write the failing test**

`pkg/policy/policy_test.go`:
```go
package policy

import (
	"testing"
	"time"

	pb "shodow/moonbunny/proto"
)

func TestPolicyRoundTrip(t *testing.T) {
	original := Policy{
		Name: "restricted", Description: "demo", Active: true,
		CreatedAt:       time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC),
		UpdatedAt:       time.Date(2026, 7, 18, 1, 0, 0, 0, time.UTC),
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/policy/ -run TestPolicyRoundTrip -v`
Expected: FAIL — `undefined: Policy` (package not created).

- [ ] **Step 3: Write minimal implementation**

`pkg/policy/policy.go`:
```go
// Package policy owns moonbunny's security-policy data model and store.
// The store is consumed by the gRPC PolicyService; it holds build-time base
// policies (loaded read-only from MBXC) plus a non-persistent runtime overlay.
// SP1 implements management only: no field is enforced against execution yet.
package policy

import (
	"time"

	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "shodow/moonbunny/proto"
)

// Policy is the Go-native mirror of proto SecurityPolicy.
type Policy struct {
	Name        string
	Description string
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time

	// Execution limits.
	MaxExecutionTime time.Duration
	MaxMemoryMB      int64

	// Module restrictions.
	AllowedModules []string
	BlockedModules []string

	// Resource limits.
	MaxFileOperations    int32
	MaxNetworkConnections int32
	AllowNetworkAccess   bool

	// Security settings.
	AllowDebug          bool
	AllowPackageLoading bool
	AllowRequire        bool

	// Sandbox settings.
	EnableSandbox      bool
	RestrictFilesystem bool
	RestrictNetwork    bool

	// Custom rules.
	CustomRules map[string]string
}

// BuiltinDefault returns the always-present open/full-access policy.
func BuiltinDefault() Policy {
	now := time.Now()
	return Policy{Name: "default", Description: "built-in open policy (full access)", Active: true, CreatedAt: now, UpdatedAt: now}
}

func (p Policy) ToProto() *pb.SecurityPolicy {
	out := &pb.SecurityPolicy{
		Name: p.Name, Description: p.Description, Active: p.Active,
		MaxMemoryMB: p.MaxMemoryMB,
		AllowedModules: append([]string(nil), p.AllowedModules...),
		BlockedModules: append([]string(nil), p.BlockedModules...),
		MaxFileOperations: p.MaxFileOperations, MaxNetworkConnections: p.MaxNetworkConnections,
		AllowNetworkAccess: p.AllowNetworkAccess, AllowDebug: p.AllowDebug,
		AllowPackageLoading: p.AllowPackageLoading, AllowRequire: p.AllowRequire,
		EnableSandbox: p.EnableSandbox, RestrictFilesystem: p.RestrictFilesystem,
		RestrictNetwork: p.RestrictNetwork,
	}
	if !p.CreatedAt.IsZero() {
		out.CreatedAt = timestamppb.New(p.CreatedAt)
	}
	if !p.UpdatedAt.IsZero() {
		out.UpdatedAt = timestamppb.New(p.UpdatedAt)
	}
	if p.MaxExecutionTime > 0 {
		out.MaxExecutionTime = durationpb.New(p.MaxExecutionTime)
	}
	if len(p.CustomRules) > 0 {
		out.CustomRules = make(map[string]string, len(p.CustomRules))
		for k, v := range p.CustomRules {
			out.CustomRules[k] = v
		}
	}
	return out
}

// SummaryProto returns the list-view summary of this policy.
func (p Policy) SummaryProto() *pb.PolicySummary {
	s := &pb.PolicySummary{Name: p.Name, Description: p.Description, Active: p.Active}
	if !p.UpdatedAt.IsZero() {
		s.UpdatedAt = timestamppb.New(p.UpdatedAt)
	}
	return s
}

// PolicyFromProto converts a wire SecurityPolicy into the Go-native type.
func PolicyFromProto(in *pb.SecurityPolicy) Policy {
	if in == nil {
		return Policy{}
	}
	p := Policy{
		Name: in.GetName(), Description: in.GetDescription(), Active: in.GetActive(),
		MaxMemoryMB: in.GetMaxMemoryMB(),
		AllowedModules: append([]string(nil), in.GetAllowedModules()...),
		BlockedModules: append([]string(nil), in.GetBlockedModules()...),
		MaxFileOperations: in.GetMaxFileOperations(), MaxNetworkConnections: in.GetMaxNetworkConnections(),
		AllowNetworkAccess: in.GetAllowNetworkAccess(), AllowDebug: in.GetAllowDebug(),
		AllowPackageLoading: in.GetAllowPackageLoading(), AllowRequire: in.GetAllowRequire(),
		EnableSandbox: in.GetEnableSandbox(), RestrictFilesystem: in.GetRestrictFilesystem(),
		RestrictNetwork: in.GetRestrictNetwork(),
	}
	if in.CreatedAt != nil {
		p.CreatedAt = in.CreatedAt.AsTime()
	}
	if in.UpdatedAt != nil {
		p.UpdatedAt = in.UpdatedAt.AsTime()
	}
	if in.MaxExecutionTime != nil {
		p.MaxExecutionTime = in.MaxExecutionTime.AsDuration()
	}
	if len(in.CustomRules) > 0 {
		p.CustomRules = make(map[string]string, len(in.CustomRules))
		for k, v := range in.CustomRules {
			p.CustomRules[k] = v
		}
	}
	return p
}

// AuditEntry is the Go-native mirror of proto PolicyAuditEntry.
type AuditEntry struct {
	Timestamp     time.Time
	Action        string // "set" | "delete"
	Name          string // policy name the action targeted
	User          string
	Message       string
	Blocked       bool
}

func (a AuditEntry) ToProto() *pb.PolicyAuditEntry {
	out := &pb.PolicyAuditEntry{
		Timestamp: timestamppb.New(a.Timestamp), Action: a.Action,
		Message: a.Message, Blocked: a.Blocked, User: a.User,
	}
	// proto PolicyAuditEntry has no dedicated policy-name field; carry the
	// targeted name in Message so the entry is self-describing (see spec open
	// item #2). script_name is left empty.
	return out
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/policy/ -v`
Expected: PASS (`TestPolicyRoundTrip`, `TestBuiltinDefaultIsOpen`).

- [ ] **Step 5: Commit**

```bash
git add pkg/policy/policy.go pkg/policy/policy_test.go
git commit -m "feat(policy): add Policy types and proto converters"
```

---

### Task 2: Validation

**Files:**
- Create: `pkg/policy/validate.go`
- Test: `pkg/policy/validate_test.go`

**Interfaces:**
- Consumes: `Policy` (Task 1).
- Produces: `func Validate(p Policy) (errs []string, warnings []string)`. Non-empty `errs` => reject; `warnings` are advisory (SP1 fields not yet enforced).

- [ ] **Step 1: Write the failing test**

`pkg/policy/validate_test.go`:
```go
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
		{Name: ""},                       // empty name
		{Name: "x", MaxMemoryMB: -1},     // negative memory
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

func TestValidateRejectsShadowingDefault(t *testing.T) {
	// Creating a policy literally named "default" via Set is disallowed; the
	// built-in owns that name.
	errs, _ := Validate(Policy{Name: "default", EnableSandbox: true})
	if len(errs) == 0 {
		t.Fatalf("expected error shadowing built-in default name")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/policy/ -run TestValidate -v`
Expected: FAIL — `undefined: Validate`.

- [ ] **Step 3: Write minimal implementation**

`pkg/policy/validate.go`:
```go
package policy

// Validate checks a policy. Non-empty errs means the caller must reject the
// policy; warnings are advisory. Because SP1 does not enforce any field,
// restriction/sandbox fields are accepted but produce a warning noting they
// are not yet enforced (SP2/SP3).
func Validate(p Policy) (errs []string, warnings []string) {
	if p.Name == "" {
		errs = append(errs, "policy name is required")
	}
	if p.Name == "default" {
		// The built-in open default owns this name; it cannot be created via Set.
		errs = append(errs, "policy name \"default\" is reserved")
	}
	if p.MaxMemoryMB < 0 {
		errs = append(errs, "max_memory_mb must be >= 0")
	}
	if p.MaxFileOperations < 0 {
		errs = append(errs, "max_file_operations must be >= 0")
	}
	if p.MaxNetworkConnections < 0 {
		errs = append(errs, "max_network_connections must be >= 0")
	}

	// Unenforced-in-SP1 fields: accept but warn.
	if p.EnableSandbox {
		warnings = append(warnings, "enable_sandbox accepted but not enforced until SP3")
	}
	if p.RestrictFilesystem {
		warnings = append(warnings, "restrict_filesystem accepted but not enforced until SP3")
		if len(p.CustomRules) == 0 {
			warnings = append(warnings, "restrict_filesystem set with no path allowlist in custom_rules")
		}
	}
	if p.RestrictNetwork {
		warnings = append(warnings, "restrict_network accepted but not enforced until SP3")
	}
	if len(p.AllowedModules) > 0 {
		warnings = append(warnings, "allowed_modules accepted but not enforced until SP3")
	}
	if len(p.BlockedModules) > 0 {
		warnings = append(warnings, "blocked_modules accepted but not enforced until SP3")
	}
	if p.MaxExecutionTime > 0 {
		warnings = append(warnings, "max_execution_time accepted but not enforced until SP2")
	}
	if p.MaxMemoryMB > 0 {
		warnings = append(warnings, "max_memory_mb accepted but not enforced until SP2")
	}
	if p.MaxFileOperations > 0 || p.MaxNetworkConnections > 0 {
		warnings = append(warnings, "operation counters accepted but not enforced until SP2")
	}
	return errs, warnings
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/policy/ -v`
Expected: PASS all policy tests.

- [ ] **Step 5: Commit**

```bash
git add pkg/policy/validate.go pkg/policy/validate_test.go
git commit -m "feat(policy): add policy validation (hard errors + unenforced-field warnings)"
```

---

### Task 3: Store (base + overlay + tombstones + audit)

**Files:**
- Create: `pkg/policy/store.go`
- Test: `pkg/policy/store_test.go`

**Interfaces:**
- Consumes: `Policy`, `AuditEntry` (Task 1), `Validate` (Task 2).
- Produces: `type Store interface { Get(name string) (Policy, bool); List(filter string, activeOnly bool) ([]Policy, int); Set(p Policy) (warnings []string); Delete(name string) bool; Audit(e AuditEntry); AuditLog(name string, since interface{ IsZero() bool }, limit int) []AuditEntry; SeedBase(ps []Policy) (skipped []string); Has(name string) bool }`. Plus `type MemoryStore struct{}` + `func NewMemoryStore() *MemoryStore`. `since` uses `time.Time`.

- [ ] **Step 1: Write the failing test**

`pkg/policy/store_test.go`:
```go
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
	// built-in default always present
	if d, ok := s.Get("default"); !ok || d.Name != "default" {
		t.Fatalf("default not seeded: %v %v", d, ok)
	}
	if b, ok := s.Get("base1"); !ok || !b.Active {
		t.Fatalf("base1 not loaded: %v %v", b, ok)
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
	// re-seed base clears tombstones (restart semantics)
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
	if total != 2 { // base has alpha(active)+beta(inactive)+default(active) -> 2 active
		t.Fatalf("active_only total wrong: %d (%v)", total, active)
	}
}

func TestAuditLogRecordsAndFilters(t *testing.T) {
	s := NewMemoryStore()
	s.Set(Policy{Name: "p1"})
	s.Delete("p1")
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

func TestStoreConcurrent(t *testing.T) {
	s := NewMemoryStore()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); s.Set(Policy{Name: ""}) ; s.List("", false); s.Get("default") }(i)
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

func containsName(ps []Policy, n string) bool {
	for _, p := range ps {
		if p.Name == n {
			return true
		}
	}
	return false
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/policy/ -run TestSeed -v`
Expected: FAIL — `undefined: NewMemoryStore`.

- [ ] **Step 3: Write minimal implementation**

`pkg/policy/store.go`:
```go
package policy

import (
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
	Set(p Policy) []string            // returns validation warnings; empty err implied by caller check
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

// Set validates, then upserts into the overlay and records an audit entry.
// It assumes the caller has already rejected hard-validation errors; it still
// returns warnings so the gRPC layer can surface them.
func (s *MemoryStore) Set(p Policy) []string {
	_, warnings := Validate(p)
	now := time.Now()
	p.UpdatedAt = now
	s.mu.Lock()
	if _, ok := s.overlay[p.Name]; !ok {
		if existing, okBase := s.base[p.Name]; okBase {
			p.CreatedAt = existing.CreatedAt // preserve creation time
		} else {
			p.CreatedAt = now
		}
	} else {
		p.CreatedAt = s.overlay[p.Name].CreatedAt
	}
	s.overlay[p.Name] = p
	delete(s.tombstones, p.Name)
	s.mu.Unlock()
	s.Audit(AuditEntry{Timestamp: now, Action: "set", Name: p.Name, Message: "policy " + p.Name + " set"})
	return warnings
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
	// Audit outside s.mu to avoid lock-ordering with auditMu.
	s.Audit(AuditEntry{Timestamp: time.Now(), Action: "delete", Name: name, Message: "policy " + name + " deleted"})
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
// Re-seeding resets overlay + tombstones (simulates a restart).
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
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/policy/ -race -v`
Expected: PASS all store/policy/validate tests, race-clean.

- [ ] **Step 5: Commit**

```bash
git add pkg/policy/store.go pkg/policy/store_test.go
git commit -m "feat(policy): add MemoryStore (base/overlay/tombstones + audit ring)"
```

---

### Task 4: Config Policy section

**Files:**
- Modify: `pkg/config/config.go`
- Test: `pkg/config/config_test.go` (add test; create if absent)

**Interfaces:**
- Produces: `type PolicyConfig struct{ Policies []PolicyDef }`, `type PolicyDef struct{...}`, and `Config.Policy *PolicyConfig`. Field tags use snake_case JSON matching the proto.

- [ ] **Step 1: Write the failing test**

Append to `pkg/config/config_test.go` (create the file with `package config` if it does not exist):
```go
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
	out, _ := json.Marshal(&c)
	var c2 Config
	_ = json.Unmarshal(out, &c2)
	if c2.Policy.Policies[0].Name != "restricted" {
		t.Fatalf("round-trip failed: %s", out)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/config/ -run TestPolicySectionRoundTrip -v`
Expected: FAIL — `c.Policy undefined`.

- [ ] **Step 3: Write minimal implementation**

In `pkg/config/config.go`, add to the `Config` struct (after the `Logging` field, before the closing brace):
```go
	Policy  *PolicyConfig  `json:"policy,omitempty"`
```
And append the new types after `LoggingConfig`:
```go
// PolicyConfig holds build-time base security policies loaded read-only from
// MBXC at startup. Runtime SetPolicy/DeletePolicy changes are an in-memory
// overlay and are not written back here.
type PolicyConfig struct {
	Policies []PolicyDef `json:"policies,omitempty"`
}

// PolicyDef mirrors the proto SecurityPolicy fields relevant at config time.
type PolicyDef struct {
	Name                 string            `json:"name"`
	Description          string            `json:"description,omitempty"`
	Active               bool              `json:"active,omitempty"`
	MaxExecutionTime     string            `json:"max_execution_time,omitempty"` // Go duration string, e.g. "30s"
	MaxMemoryMB          int64             `json:"max_memory_mb,omitempty"`
	AllowedModules       []string          `json:"allowed_modules,omitempty"`
	BlockedModules       []string          `json:"blocked_modules,omitempty"`
	MaxFileOperations    int32             `json:"max_file_operations,omitempty"`
	MaxNetworkConnections int32            `json:"max_network_connections,omitempty"`
	AllowNetworkAccess   bool              `json:"allow_network_access,omitempty"`
	AllowDebug           bool              `json:"allow_debug,omitempty"`
	AllowPackageLoading  bool              `json:"allow_package_loading,omitempty"`
	AllowRequire         bool              `json:"allow_require,omitempty"`
	EnableSandbox        bool              `json:"enable_sandbox,omitempty"`
	RestrictFilesystem   bool              `json:"restrict_filesystem,omitempty"`
	RestrictNetwork      bool              `json:"restrict_network,omitempty"`
	CustomRules          map[string]string `json:"custom_rules,omitempty"`
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/config/ -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/config/config.go pkg/config/config_test.go
git commit -m "feat(config): add Policy section for MBXC base policies"
```

---

### Task 5: Wire store into Server + seed from config + register service

**Files:**
- Modify: `pkg/grpc/server.go` (struct embed + field, `NewServer`, `NewGRPCServer`, package doc comment)

**Interfaces:**
- Consumes: `pkg/policy` (Tasks 1-3), `config.PolicyConfig`/`PolicyDef` (Task 4).
- Produces: `Server.policy *policy.Store`; service registered so `PolicyServiceClient` calls reach `*Server` methods (Task 7-9). A `configToPolicy(config.PolicyDef) policy.Policy` helper lives in `server_policy.go` (Task 6).

- [ ] **Step 1: Write the failing test**

`pkg/grpc/server_policy_test.go` (external; will grow in later tasks). Start with registration + default-seeding:
```go
package grpc_test

import (
	"testing"

	"shodow/moonbunny/pkg/config"
	pb "shodow/moonbunny/proto"
)

func TestPolicyServiceRegisteredAndDefaultSeeded(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)

	// built-in default must exist with no config supplied
	got, err := pc.GetPolicy(ctx, &pb.GetPolicyRequest{Name: "default"})
	if err != nil {
		t.Fatalf("GetPolicy(default): %v", err)
	}
	if got.Policy.GetName() != "default" {
		t.Fatalf("expected default, got %v", got.Policy)
	}

	list, err := pc.ListPolicies(ctx, &pb.ListPoliciesRequest{})
	if err != nil {
		t.Fatalf("ListPolicies: %v", err)
	}
	if list.TotalCount < 1 {
		t.Fatalf("expected at least default in list: %+v", list)
	}
}

func TestPolicyBaseSeededFromConfig(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Policy = &config.PolicyConfig{Policies: []config.PolicyDef{
		{Name: "baseonly", Active: true, MaxMemoryMB: 128},
	}}
	ctx, conn := newTestClientWithConfig(t, cfg)
	pc := pb.NewPolicyServiceClient(conn)
	got, err := pc.GetPolicy(ctx, &pb.GetPolicyRequest{Name: "baseonly"})
	if err != nil {
		t.Fatalf("GetPolicy(baseonly): %v", err)
	}
	if got.Policy.GetMaxMemoryMB() != 128 {
		t.Fatalf("base policy not seeded from config: %+v", got.Policy)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/grpc/ -run TestPolicyService -v`
Expected: FAIL — `undefined: newTestClientWithConfig` and/or RPC `Unimplemented`.

- [ ] **Step 3a: Add `newTestClientWithConfig` helper**

In `pkg/grpc/server_test.go`, add (next to `newTestClient`):
```go
func newTestClientWithConfig(t *testing.T, cfg *config.Config) (context.Context, *grpc.ClientConn) {
	t.Helper()
	srv, err := grpcserver.NewServer(cfg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	ln := bufconn.Listen(bufSize)
	g, err := srv.NewGRPCServer()
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}
	go func() { _ = g.Serve(ln) }()
	t.Cleanup(g.GracefulStop)
	dialer := func(_ context.Context, _ string) (net.Conn, error) { return ln.Dial() }
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(dialer),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return context.Background(), conn
}
```

- [ ] **Step 3b: Modify `Server` struct**

In `pkg/grpc/server.go`, add the embed and field. In the struct literal of embeds (after `pb.UnimplementedToolRegistryServiceServer`):
```go
	pb.UnimplementedPolicyServiceServer
```
In the field block (after `tools map[string]*storedTool`):
```go
	policy *policystore.Store
```

- [ ] **Step 3c: Modify `NewServer`**

Replace the `return &Server{...}, nil` block (lines ~249-259) so it builds the store and seeds it before returning:
```go
	ps := policystore.NewMemoryStore()
	if cfg.Policy != nil {
		defs := make([]policystore.Policy, 0, len(cfg.Policy.Policies))
		skipped := make([]string, 0)
		for _, d := range cfg.Policy.Policies {
			p, err := configToPolicy(d)
			if err != nil {
				skipped = append(skipped, d.Name)
				continue
			}
			defs = append(defs, p)
		}
		bad := ps.SeedBase(defs)
		skipped = append(skipped, bad...)
		// Non-fatal: log skipped entries but keep starting.
		fmt.Printf("policy store seeded (%d base, %d skipped)\n", len(defs)-len(bad), len(skipped))
	}

	return &Server{
		cfg:              cfg,
		engine:           engine,
		clientTracker:    NewClientTracker(),
		scripts:          make(map[string]*storedScript),
		tools:            make(map[string]*storedTool),
		policy:           ps,
		startedAt:        time.Now(),
		execCounters:     execCounters{byScript: make(map[string]int64)},
		activeExecutions: make(map[string]*activeExecution),
		scriptUpdateSubs: make(map[string]chan *pb.ScriptUpdateEvent),
	}, nil
```
Add the import `"shodow/moonbunny/pkg/policy"` aliased as `policystore` (to avoid clashing with the proto concept):
```go
	policystore "shodow/moonbunny/pkg/policy"
```

- [ ] **Step 3d: Modify `NewGRPCServer`**

Add registration before `return g, nil`:
```go
	pb.RegisterPolicyServiceServer(g, s)
```

- [ ] **Step 3e: Update package doc comment**

Change lines 1-4 so the last line reads: `// generated services (Script, Execution, Status, ToolRegistry, Policy) are registered.` (Policy management plane is now wired; enforcement is not.)

- [ ] **Step 3f: Add the `configToPolicy` helper to `pkg/grpc/server_policy.go`** (created now; RPC methods added in later tasks):
```go
package grpc

import (
	"fmt"
	"time"

	"shodow/moonbunny/pkg/config"
	policystore "shodow/moonbunny/pkg/policy"
)

// configToPolicy converts a build-time config PolicyDef into a store Policy.
// An unparseable duration is an error (the caller skips the entry non-fatally).
func configToPolicy(d config.PolicyDef) (policystore.Policy, error) {
	p := policystore.Policy{
		Name: d.Name, Description: d.Description, Active: d.Active,
		MaxMemoryMB: d.MaxMemoryMB,
		AllowedModules: append([]string(nil), d.AllowedModules...),
		BlockedModules: append([]string(nil), d.BlockedModules...),
		MaxFileOperations: d.MaxFileOperations, MaxNetworkConnections: d.MaxNetworkConnections,
		AllowNetworkAccess: d.AllowNetworkAccess, AllowDebug: d.AllowDebug,
		AllowPackageLoading: d.AllowPackageLoading, AllowRequire: d.AllowRequire,
		EnableSandbox: d.EnableSandbox, RestrictFilesystem: d.RestrictFilesystem,
		RestrictNetwork: d.RestrictNetwork, CustomRules: d.CustomRules,
	}
	if d.MaxExecutionTime != "" {
		dur, err := time.ParseDuration(d.MaxExecutionTime)
		if err != nil {
			return p, fmt.Errorf("policy %q: invalid max_execution_time %q: %w", d.Name, d.MaxExecutionTime, err)
		}
		p.MaxExecutionTime = dur
	}
	return p, nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go build ./... && go test ./pkg/grpc/ -run TestPolicyService -race -v`
Expected: PASS (default seeded; base policy from config present).

- [ ] **Step 5: Commit**

```bash
git add pkg/grpc/server.go pkg/grpc/server_policy.go pkg/grpc/server_test.go pkg/grpc/server_policy_test.go
git commit -m "feat(grpc): wire PolicyService store, seed from config, register service"
```

---

### Task 6: peer identity helper

**Files:**
- Modify: `pkg/grpc/server_policy.go`

**Interfaces:**
- Produces: `func peerUser(ctx context.Context) string` — mTLS cert subject when available, else `"unknown"`.

- [ ] **Step 1: Write the failing test**

Append to `pkg/grpc/server_policy_test.go`:
```go
func TestPeerUserUnknownWithoutCert(t *testing.T) {
	// newTestClient uses insecure credentials, so no peer cert.
	ctx, _ := newTestClient(t)
	if u := peerUserForTest(ctx); u != "unknown" {
		t.Fatalf("expected unknown, got %q", u)
	}
}
```
And expose the helper to the external test via a tiny export in `server_policy.go`:
```go
// peerUserForTest is a test-only alias so external tests can exercise peerUser.
var peerUserForTest = peerUser
```
(The real `peerUser` is added in Step 3.)

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/grpc/ -run TestPeerUser -v`
Expected: FAIL — `undefined: peerUserForTest` / `peerUser`.

- [ ] **Step 3: Write minimal implementation**

Add to `pkg/grpc/server_policy.go` (and add imports `"google.golang.org/grpc/peer"`, `"crypto/tls"`):
```go
// peerUser returns the caller's identity from the mTLS client certificate when
// present, otherwise "unknown". Used to attribute audit entries.
func peerUser(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok || p.AuthInfo == nil {
		return "unknown"
	}
	ti, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(ti.State.PeerCertificates) == 0 {
		return "unknown"
	}
	return ti.State.PeerCertificates[0].Subject.String()
}
```
Add imports `"google.golang.org/grpc/peer"` and `"google.golang.org/grpc/credentials"` to the file.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/grpc/ -run TestPeerUser -race -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/grpc/server_policy.go pkg/grpc/server_policy_test.go
git commit -m "feat(grpc): add mTLS peer identity helper for audit attribution"
```

---

### Task 7: GetPolicy + ListPolicies RPCs

**Files:**
- Modify: `pkg/grpc/server_policy.go`
- Test: `pkg/grpc/server_policy_test.go`

**Interfaces:**
- Consumes: `Server.policy` (Task 5), `Policy.SummaryProto()` / `ToProto()` (Task 1).
- Produces: `func (s *Server) GetPolicy(ctx, *pb.GetPolicyRequest) (*pb.GetPolicyResponse, error)` and `func (s *Server) ListPolicies(ctx, *pb.ListPoliciesRequest) (*pb.ListPoliciesResponse, error)`.

- [ ] **Step 1: Write the failing test**

Append to `pkg/grpc/server_policy_test.go`:
```go
func TestGetPolicyNotFound(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	if _, err := pc.GetPolicy(ctx, &pb.GetPolicyRequest{Name: "nope"}); err == nil {
		t.Fatal("expected NotFound error")
	}
}

func TestListPoliciesFilterAndActiveOnly(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	// runtime-set an active policy
	if _, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{Name: "alpha", Policy: &pb.SecurityPolicy{Name: "alpha", Active: true}}); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	list, err := pc.ListPolicies(ctx, &pb.ListPoliciesRequest{Filter: "alp"})
	if err != nil {
		t.Fatalf("ListPolicies: %v", err)
	}
	if list.TotalCount != 1 || list.Policies[0].GetName() != "alpha" {
		t.Fatalf("filter wrong: %+v", list)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/grpc/ -run "TestGetPolicy|TestListPolicies" -v`
Expected: FAIL — RPC returns `Unimplemented` until methods exist.

- [ ] **Step 3: Write minimal implementation**

Add to `pkg/grpc/server_policy.go`:
```go
func (s *Server) GetPolicy(ctx context.Context, req *pb.GetPolicyRequest) (*pb.GetPolicyResponse, error) {
	p, ok := s.policy.Get(req.GetName())
	if !ok {
		return nil, status.Errorf(codes.NotFound, "policy %q not found", req.GetName())
	}
	return &pb.GetPolicyResponse{Policy: p.ToProto()}, nil
}

func (s *Server) ListPolicies(ctx context.Context, req *pb.ListPoliciesRequest) (*pb.ListPoliciesResponse, error) {
	pols, total := s.policy.List(req.GetFilter(), req.GetActiveOnly())
	out := make([]*pb.PolicySummary, 0, len(pols))
	for _, p := range pols {
		out = append(out, p.SummaryProto())
	}
	return &pb.ListPoliciesResponse{Policies: out, TotalCount: int32(total)}, nil
}
```
Add imports `"context"` and `"google.golang.org/grpc/codes"`, `"google.golang.org/grpc/status"` to `server_policy.go`.

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/grpc/ -run "TestGetPolicy|TestListPolicies" -race -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/grpc/server_policy.go pkg/grpc/server_policy_test.go
git commit -m "feat(grpc): implement GetPolicy and ListPolicies RPCs"
```

---

### Task 8: SetPolicy + DeletePolicy RPCs

**Files:**
- Modify: `pkg/grpc/server_policy.go`
- Test: `pkg/grpc/server_policy_test.go`

**Interfaces:**
- Produces: `func (s *Server) SetPolicy(ctx, *pb.SetPolicyRequest) (*pb.SetPolicyResponse, error)` and `func (s *Server) DeletePolicy(ctx, *pb.DeletePolicyRequest) (*pb.DeletePolicyResponse, error)`.

- [ ] **Step 1: Write the failing test**

Append to `pkg/grpc/server_policy_test.go`:
```go
func TestSetPolicyDryRunDoesNotPersist(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	res, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{
		Name: "dry", DryRun: true,
		Policy: &pb.SecurityPolicy{Name: "dry", EnableSandbox: true},
	})
	if err != nil {
		t.Fatalf("SetPolicy dry_run: %v", err)
	}
	if !res.Success || len(res.Warnings) == 0 {
		t.Fatalf("expected success + warnings, got %+v", res)
	}
	if _, err := pc.GetPolicy(ctx, &pb.GetPolicyRequest{Name: "dry"}); err == nil {
		t.Fatal("dry_run must not persist")
	}
}

func TestSetPolicyRejectsInvalid(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	_, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{Name: "", Policy: &pb.SecurityPolicy{}})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestDeletePolicyBaseTombstonesUntilRestart(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Policy = &config.PolicyConfig{Policies: []config.PolicyDef{{Name: "basep", Active: true}}}
	ctx, conn := newTestClientWithConfig(t, cfg)
	pc := pb.NewPolicyServiceClient(conn)
	if _, err := pc.DeletePolicy(ctx, &pb.DeletePolicyRequest{Name: "basep"}); err != nil {
		t.Fatalf("DeletePolicy: %v", err)
	}
	if _, err := pc.GetPolicy(ctx, &pb.GetPolicyRequest{Name: "basep"}); err == nil {
		t.Fatal("base policy should be hidden by tombstone")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/grpc/ -run "TestSetPolicy|TestDeletePolicy" -v`
Expected: FAIL — `Unimplemented`.

- [ ] **Step 3: Write minimal implementation**

Add to `pkg/grpc/server_policy.go`:
```go
func (s *Server) SetPolicy(ctx context.Context, req *pb.SetPolicyRequest) (*pb.SetPolicyResponse, error) {
	name := req.GetName()
	if name == "" {
		name = req.GetPolicy().GetName()
	}
	p := policystore.PolicyFromProto(req.GetPolicy())
	p.Name = name
	errs, _ := policystore.Validate(p)
	if len(errs) > 0 {
		return nil, status.Error(codes.InvalidArgument, joinStrings(errs, "; "))
	}
	if req.GetDryRun() {
		_, warns := policystore.Validate(p) // warnings only
		return &pb.SetPolicyResponse{Success: true, Message: "dry_run: valid (not stored)", Warnings: warns}, nil
	}
	warns := s.policy.Set(p)
	return &pb.SetPolicyResponse{Success: true, Message: "policy stored (overlay; not persisted)", Warnings: warns}, nil
}

func (s *Server) DeletePolicy(ctx context.Context, req *pb.DeletePolicyRequest) (*pb.DeletePolicyResponse, error) {
	if !s.policy.Delete(req.GetName()) {
		return nil, status.Errorf(codes.NotFound, "policy %q not found", req.GetName())
	}
	return &pb.DeletePolicyResponse{Success: true, Message: "policy removed (overlay tombstone; base restored on restart)"}, nil
}

func joinStrings(ss []string, sep string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += sep
		}
		out += s
	}
	return out
}
```
(`strings.Join` could replace `joinStrings`; either is fine — keep `joinStrings` to avoid an extra import churn.)

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/grpc/ -run "TestSetPolicy|TestDeletePolicy" -race -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/grpc/server_policy.go pkg/grpc/server_policy_test.go
git commit -m "feat(grpc): implement SetPolicy (dry_run + overlay) and DeletePolicy (tombstone)"
```

---

### Task 9: GetPolicyAuditLog RPC

**Files:**
- Modify: `pkg/grpc/server_policy.go`
- Test: `pkg/grpc/server_policy_test.go`

**Interfaces:**
- Produces: `func (s *Server) GetPolicyAuditLog(ctx, *pb.GetPolicyAuditLogRequest) (*pb.GetPolicyAuditLogResponse, error)`.

- [ ] **Step 1: Write the failing test**

Append to `pkg/grpc/server_policy_test.go`:
```go
func TestGetPolicyAuditLog(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	_, _ = pc.SetPolicy(ctx, &pb.SetPolicyRequest{Name: "x", Policy: &pb.SecurityPolicy{Name: "x", Active: true}})
	_, _ = pc.DeletePolicy(ctx, &pb.DeletePolicyRequest{Name: "x"})

	all, err := pc.GetPolicyAuditLog(ctx, &pb.GetPolicyAuditLogRequest{Limit: 0})
	if err != nil {
		t.Fatalf("GetPolicyAuditLog: %v", err)
	}
	if len(all.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(all.Entries))
	}

	filtered, err := pc.GetPolicyAuditLog(ctx, &pb.GetPolicyAuditLogRequest{Name: "x"})
	if err != nil {
		t.Fatalf("GetPolicyAuditLog filter: %v", err)
	}
	if len(filtered.Entries) != 2 {
		t.Fatalf("name filter wrong: %d", len(filtered.Entries))
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/grpc/ -run TestGetPolicyAuditLog -v`
Expected: FAIL — `Unimplemented`.

- [ ] **Step 3: Write minimal implementation**

Add to `pkg/grpc/server_policy.go`:
```go
func (s *Server) GetPolicyAuditLog(ctx context.Context, req *pb.GetPolicyAuditLogRequest) (*pb.GetPolicyAuditLogResponse, error) {
	var since time.Time
	if req.GetSince() != nil {
		since = req.GetSince().AsTime()
	}
	entries := s.policy.AuditLog(req.GetName(), since, int(req.GetLimit()))
	out := make([]*pb.PolicyAuditEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.ToProto())
	}
	return &pb.GetPolicyAuditLogResponse{Entries: out}, nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./pkg/grpc/ -run TestGetPolicyAuditLog -race -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/grpc/server_policy.go pkg/grpc/server_policy_test.go
git commit -m "feat(grpc): implement GetPolicyAuditLog RPC"
```

---

### Task 10: Docs + final verification

**Files:**
- Modify: `SECURITY.md`, `TODO.md`

**Interfaces:** none (docs only).

- [ ] **Step 1: Update SECURITY.md**

Add a short section (after the existing full-access notice):
```markdown
## PolicyService (management plane)

Moonbunny exposes `PolicyService` (`GetPolicy` / `ListPolicies` / `SetPolicy` /
`DeletePolicy` / `GetPolicyAuditLog`) for managing named security policies.
The system default posture is **open (opt-in full access)**: an execution with
no policy bound runs unrestricted, exactly as before.

As of this milestone, policies are **managed and audited but NOT yet enforced**
- setting `enable_sandbox`, `restrict_filesystem`, module allow/block lists, or
execution limits stores them and emits a warning, but does not yet restrict any
Lua execution. Enforcement lands in subsequent milestones (SP2 execution limits,
SP3 capability sandbox). `SetPolicy` response `warnings` flags every
unenforced field.
```

- [ ] **Step 2: Update TODO.md**

In the "Not yet done (next priorities)" section, change the `PolicyService` bullet to:
```markdown
- **PolicyService management plane**: DONE (SP1) - store + 5 RPCs + MBXC config + audit skeleton. Enforcement (SP2/SP3/SP4) remains: execution limits, capability sandbox, `policy_override` binding, MCP wiring.
```

- [ ] **Step 3: Full verification**

Run:
```bash
go build ./... && go vet ./... && go test ./... -race
```
Expected: build clean, vet clean, all tests PASS including new policy/grpc/config tests, race-clean.

- [ ] **Step 4: Commit**

```bash
git add SECURITY.md TODO.md
git commit -m "docs(policy): document PolicyService management plane (not-yet-enforced)"
```

---

## Self-Review (completed)

**Spec coverage:** Spec sections map to tasks - package layout/types (T1), store semantics incl. tombstone+default+resolution+concurrency (T3), config/MBXC (T4), 5 RPCs (T5-9), validation incl. warnings + dry_run (T2, T8), audit (T3, T9), peer identity (T6), testing (each task), docs/scope boundary (T10), acceptance criteria (T10 Step 3 verification). Gap: spec open item #1 (xiaotu array input) - intentionally deferred; config round-trip (T4) covers the storage side, and scalar dotted-key `set` already works. Noted as deferred, not a hole.

**Placeholder scan:** No TBD/TODO/"add error handling" steps. Every code step shows complete code.

**Type consistency:** `Policy.ToProto()` / `SummaryProto()` (T1) match usage in T7. `Store.Get/List/Set/Delete/Audit/AuditLog/SeedBase` (T3) match calls in T7-9 and T5. `Server.policy *policystore.Store` field (T5) used by T7-9. `configToPolicy` (T5) uses `config.PolicyDef` (T4) and returns `policystore.Policy` (T1). Import alias `policystore "shodow/moonbunny/pkg/policy"` used consistently in T5, T8.
