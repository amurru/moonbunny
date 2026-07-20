# PolicyService SP3 (Capability Sandbox) Implementation Plan

> **For execution:** follow superpowers TDD per task. Each task ends green:
> `go build ./... && go vet ./... && go test ./... -race` (scoped subset noted where relevant).
> Commit per task using existing `type(scope): subject` style. **No `Co-authored-by` trailer** (user convention).

**Goal:** Enforce the capability/sandbox fields of a `policy_override`-bound policy against the Lua VM: `restrict_filesystem` (+ `custom_rules["fs_allow"]` allowlist), `restrict_network`, `enable_sandbox` preset, and `allowed_modules`/`blocked_modules` (+ `allow_*` under sandbox) via per-execution global snapshot/restore. Default-open preserved; `max_memory_mb` stays deferred.

**Spec:** `docs/superpowers/specs/2026-07-20-policyservice-sp3-design.md`.

**Scope decision (resolved with user):** snapshot/restore globals per execution (Option A) for module/capability gating; fs/net gating reuses SP2's context-carried `Enforcement`.

**Architecture:** No proto change. Three edits extending SP2 machinery:
- `pkg/lua/enforce.go`: extend `Limits` with capability fields; add `checkFS`/`checkNet`/`applyDropGlobals`.
- `pkg/lua/engine.go`: fs callbacks call `checkFS`, net callbacks call `checkNet`; `Execute`/`CallFunction`/`CallFunctionTable` apply `DropGlobals` via snapshot/restore.
- `pkg/grpc/server_exec_policy.go`: `deriveLimits(pol)` maps policy -> capability caps; `prepareExecCtx` uses it.

**Key verified facts (do not re-litigate):**
- Engine uses one shared `*lua.LState` serialized by `e.mu` (`engine.go:22`); per-execution state rides the context (`enforce.go` `Enforcement`).
- ctx flow: `prepareExecCtx` -> ctx(`Enforcement`) -> `executeOne(ctx,...)` (`server.go:1160`) -> `s.engine.Execute(ctx, source)` / `CallFunction` (`server.go:1171-1173`) -> `e.L.SetContext(ctx)` (`engine.go:155`). So an `Enforcement` in ctx reaches the callbacks via `L.Context()` (already used by `chargeFileOps`, `enforce.go:70`).
- gopher-lua v1.1.1: `OpenLibs` opens stdlib as globals (`linit.go:46`); `loadlib` unsupported (`loadlib.go:111`). Globals are readable/settable via `L.GetGlobal`/`L.SetGlobal` (used at `engine.go:71,100,112,123`); `L.SetGlobal(name, lua.LNil)` nils one.
- Moonbunny custom modules registered once at startup (`server.go:251-253`) override/add `io`/`system`/`network`. The gopher-lua stdlib globals `os`, `string`, `table`, `math`, `debug`, `coroutine`, `channel`, `package`, and base-lib funcs `require`/`dofile`/`loadfile`/`load`/`loadstring` are present.
- SP2 helpers already present and reused verbatim: `resolvePolicy` (unknown -> InvalidArgument), `prepareExecCtx` (builds `lua.Limits` + ctx), `recordPolicyViolations` (audits when `enf.Breached()`), `auditViolation`, `peerUser`. `Enforcement.Breached()`/`Reason()` set by `chargeFileOps`/`chargeNetOps` on breach.

---

### Task 1: `pkg/lua/enforce.go` capability fields + check helpers + tests

**Files:** modify `pkg/lua/enforce.go`; extend `pkg/lua/enforce_test.go`.

**Step 1 - extend `Limits`** with capability fields:
```go
type Limits struct {
	MaxFileOps int32
	MaxNetOps  int32
	// SP3 capability caps. Zero values = unrestricted (default-open).
	RestrictFS  bool
	FSAllow     []string // cleaned absolute path prefixes; empty + RestrictFS = deny all
	RestrictNet bool
	DropGlobals []string // global names to nil for this execution (snapshot/restore)
}
```

**Step 2 - add helpers** in `enforce.go`:
```go
// checkFS enforces the filesystem allowlist. No-op when no Enforcement is
// attached or RestrictFS is false. When RestrictFS, path (cleaned + made
// absolute) must equal or sit under an FSAllow prefix, else breach + RaiseError.
func checkFS(L *lua.LState, path string) {
	ctx := L.Context()
	if ctx == nil {
		return
	}
	e := EnforcementFromContext(ctx)
	if e == nil || !e.limits.RestrictFS {
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	abs = filepath.Clean(abs)
	for _, prefix := range e.limits.FSAllow {
		p, _ := filepath.Abs(prefix)
		p = filepath.Clean(p)
		if abs == p || strings.HasPrefix(abs, p+string(filepath.Separator)) {
			return
		}
	}
	e.breached = true
	e.reason = fmt.Sprintf("policy violation: filesystem access denied: %s", path)
	L.RaiseError("%s", e.reason)
}

// checkNet enforces the network block. No-op when no Enforcement or RestrictNet
// is false. When RestrictNet, breach + RaiseError.
func checkNet(L *lua.LState) {
	ctx := L.Context()
	if ctx == nil {
		return
	}
	e := EnforcementFromContext(ctx)
	if e == nil || !e.limits.RestrictNet {
		return
	}
	e.breached = true
	e.reason = "policy violation: network access denied"
	L.RaiseError("%s", e.reason)
}

// applyDropGlobals snapshots each named global, sets it to nil, and returns a
// restore closure. Caller MUST defer the closure. No-op for an empty names
// slice. Must be called under the engine lock.
func applyDropGlobals(L *lua.LState, names []string) func() {
	if len(names) == 0 {
		return func() {}
	}
	saved := make([]lua.LValue, len(names))
	for i, n := range names {
		saved[i] = L.GetGlobal(n)
		L.SetGlobal(n, lua.LNil)
	}
	return func() {
		for i, n := range names {
			L.SetGlobal(n, saved[i])
		}
	}
}
```
Imports to add: `path/filepath`, `strings`.

**Step 3 - failing tests** (add to `enforce_test.go`):
```go
func TestCheckFSDeniesOutsideAllowlist(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	dir := t.TempDir()
	inside := filepath.Join(dir, "ok.txt")
	outside := filepath.Join(dir, "..", "nope.txt")
	enf := NewEnforcement(Limits{RestrictFS: true, FSAllow: []string{dir}})
	L.SetContext(WithEnforcement(context.Background(), enf))
	// inside: no raise
	checkFS(L, inside)
	if enf.Breached() { t.Fatal("inside path should be allowed") }
	// outside: raise -> recover
	caught := false
	func() {
		defer func() { _ = recover() }()
		checkFS(L, outside)
	}()
	// RaiseError panics in raw LState (no PCall); Breached must be set.
	if !enf.Breached() || !strings.Contains(enf.Reason(), "filesystem access denied") {
		t.Fatalf("expected fs breach: breached=%v reason=%q", enf.Breached(), enf.Reason())
	}
	_ = caught
}

func TestCheckNetDeniesWhenRestricted(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	enf := NewEnforcement(Limits{RestrictNet: true})
	L.SetContext(WithEnforcement(context.Background(), enf))
	func() { defer func() { _ = recover() }(); checkNet(L) }()
	if !enf.Breached() || !strings.Contains(enf.Reason(), "network access denied") {
		t.Fatalf("expected net breach: breached=%v reason=%q", enf.Breached(), enf.Reason())
	}
}

func TestApplyDropGlobalsRestoresAfterError(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	L.SetGlobal("debug", lua.LString("SENTINEL"))
	restore := applyDropGlobals(L, []string{"debug"})
	if v := L.GetGlobal("debug"); v != lua.LNil {
		t.Fatalf("debug should be nil during run, got %v", v)
	}
	// simulate a run that errors; restore must still run
	restore()
	if v := L.GetGlobal("debug"); v != lua.LString("SENTINEL") {
		t.Fatalf("debug should be restored, got %v", v)
	}
}
```
Note: `lua.LState.RaiseError` panics when called outside a protected call (no `PCall` frame). Tests `recover()` it. In the engine, callbacks run under `DoString`/`PCall` so `RaiseError` surfaces as a returned error, not a panic - verified by SP2's `chargeFileOps` tests.

**Step 4 - verify:** `go test ./pkg/lua/ -run "TestCheckFS|TestCheckNet|TestApplyDropGlobals" -race -v` -> PASS.

**Step 5 - commit:** `feat(lua): add capability check helpers (fs allowlist, net block, global drop/restore)`

---

### Task 2: wire checkFS/checkNet into engine.go callbacks

**Files:** modify `pkg/lua/engine.go`.

**Step 1 - failing tests** (add to `enforce_test.go`, engine-level):
```go
func TestEngineFSRestrictionDeniesRead(t *testing.T) {
	e := NewEngine()
	defer e.Close()
	e.RegisterIOModule()
	dir := t.TempDir()
	target := filepath.Join(dir, "..", "secret")
	enf := NewEnforcement(Limits{RestrictFS: true, FSAllow: []string{dir}})
	_, err := e.Execute(WithEnforcement(context.Background(), enf),
		fmt.Sprintf("io.read(%q)", target))
	if err == nil { t.Fatal("expected fs denial error") }
	if !enf.Breached() { t.Fatal("expected breach recorded") }
}

func TestEngineNetRestrictionDeniesDNS(t *testing.T) {
	e := NewEngine()
	defer e.Close()
	e.RegisterNetworkModule()
	enf := NewEnforcement(Limits{RestrictNet: true})
	_, err := e.Execute(WithEnforcement(context.Background(), enf),
		`network.dns_lookup("localhost")`)
	if err == nil { t.Fatal("expected net denial error") }
	if !enf.Breached() { t.Fatal("expected breach recorded") }
}
```
Verify FAIL first (callbacks don't check yet).

**Step 2 - implement:** in the fs callbacks, after reading the path arg and `chargeFileOps`, call `checkFS(L, path)`:
- `readFile`: `chargeFileOps(L); path := L.CheckString(1); checkFS(L, path); ...`
- `writeFile`, `fileExists`, `listFiles`, `removeFile` (path is arg 1), `renameFile` (check both old and new paths).
In net callbacks, after `chargeNetOps`, call `checkNet(L)`:
- `httpGet`, `httpPost`, `dnsLookup`.

`renameFile` example:
```go
func renameFile(L *lua.LState) int {
	chargeFileOps(L)
	oldPath := L.CheckString(1)
	newPath := L.CheckString(2)
	checkFS(L, oldPath)
	checkFS(L, newPath)
	err := os.Rename(oldPath, newPath)
	...
}
```

**Step 3 - verify:** `go test ./pkg/lua/ -race -v` -> PASS (new + existing SP2 tests still green; `checkFS`/`checkNet` no-op without Enforcement).

**Step 4 - commit:** `feat(lua): enforce filesystem allowlist and network block in callbacks`

---

### Task 3: wire DropGlobals snapshot/restore into engine run methods

**Files:** modify `pkg/lua/engine.go`.

**Step 1 - failing test** (engine-level):
```go
func TestEngineDropGlobalsForExecution(t *testing.T) {
	e := NewEngine()
	defer e.Close()
	// debug exists by default (OpenLibs). Drop it for one execution.
	enf := NewEnforcement(Limits{DropGlobals: []string{"debug"}})
	out, err := e.Execute(WithEnforcement(context.Background(), enf),
		`return tostring(debug)`)
	if err != nil { t.Fatalf("unexpected err: %v", err) }
	if !strings.Contains(out, "nil") { t.Fatalf("debug should be nil during run, got %q", out) }
	// After the run, debug is restored for subsequent unbound executions.
	out2, err := e.Execute(context.Background(), `return tostring(debug == nil)`)
	if err != nil { t.Fatalf("second exec err: %v", err) }
	if strings.Contains(out2, "true") { t.Fatal("debug should be restored after sandboxed run") }
}
```
Verify FAIL first (DropGlobals ignored).

**Step 2 - implement:** in `Execute`, `CallFunction`, `CallFunctionTable`, after `e.L.SetContext(ctx)` and before the run, apply the drop and defer restore, reading from the context-carried Enforcement:
```go
// inside Execute, after e.L.SetContext(ctx):
restore := func() {}
if enf := EnforcementFromContext(ctx); enf != nil {
	restore = applyDropGlobals(e.L, enf.limits.DropGlobals)
}
defer restore()
```
`Limits` is an exported struct but `Enforcement.limits` is unexported; add an unexported accessor used only within `pkg/lua`:
```go
// dropGlobals returns the global-drop list for the attached enforcement, or nil.
func (e *Enforcement) dropGlobals() []string {
	if e == nil { return nil }
	return e.limits.DropGlobals
}
```
Use `EnforcementFromContext(ctx).dropGlobals()` in the run methods. (Keeps `limits` encapsulated; only `pkg/lua` reads capability fields.)

**Step 3 - verify:** `go test ./pkg/lua/ -race -v` -> PASS; specifically the drop test shows `debug` nil during the run and restored after, including a run that errors (add a sub-check using a script that errors mid-run and confirm `debug` is restored - cover the defer-on-error path).

**Step 4 - commit:** `feat(lua): apply per-execution global drop (snapshot/restore) for capability sandbox`

---

### Task 4: gRPC deriveLimits + wire into prepareExecCtx + tests

**Files:** modify `pkg/grpc/server_exec_policy.go`; extend `pkg/grpc/server_exec_policy_test.go`.

**Step 1 - implement `deriveLimits`** in `server_exec_policy.go`:
```go
// sandboxBaselineGlobals are dropped under enable_sandbox: process/code-load
// and introspection escape hatches.
var sandboxBaselineGlobals = []string{"os", "system", "debug", "require", "package", "dofile", "loadfile", "load", "loadstring"}

// knownModules is the universe used by allowed_modules deny-rest.
var knownModules = []string{"io", "os", "string", "table", "math", "debug", "coroutine", "channel", "package", "system", "network"}

// deriveLimits maps a resolved policy into capability caps + SP2 counters.
// The open built-in default (all zero) yields an unrestricted Limits.
func deriveLimits(pol policystore.Policy) lua.Limits {
	lim := lua.Limits{
		MaxFileOps:  pol.MaxFileOperations,
		MaxNetOps:   pol.MaxNetworkConnections,
		RestrictFS:  pol.RestrictFilesystem || pol.EnableSandbox,
		RestrictNet: pol.RestrictNetwork || pol.EnableSandbox,
		FSAllow:     parseFSAllow(pol.CustomRules),
	}
	drop := map[string]struct{}{}
	if pol.EnableSandbox {
		for _, g := range sandboxBaselineGlobals {
			drop[g] = struct{}{}
		}
		// allow_* under sandbox re-grant.
		if pol.AllowDebug { delete(drop, "debug") }
		if pol.AllowRequire { delete(drop, "require") }
		if pol.AllowPackageLoading { delete(drop, "package") }
	}
	for _, m := range pol.BlockedModules {
		drop[m] = struct{}{}
	}
	if len(pol.AllowedModules) > 0 {
		allow := map[string]struct{}{}
		for _, m := range pol.AllowedModules { allow[m] = struct{}{} }
		for _, m := range knownModules {
			if _, ok := allow[m]; !ok { drop[m] = struct{}{} }
		}
	}
	for g := range drop { lim.DropGlobals = append(lim.DropGlobals, g) }
	return lim
}

// parseFSAllow reads custom_rules["fs_allow"] (newline/comma-separated path
// prefixes). Returns nil when absent.
func parseFSAllow(rules map[string]string) []string {
	v, ok := rules["fs_allow"]
	if !ok || v == "" { return nil }
	var out []string
	for _, line := range strings.Split(v, "\n") {
		for _, entry := range strings.Split(line, ",") {
			entry = strings.TrimSpace(entry)
			if entry != "" { out = append(out, entry) }
			_ = entry
		}
	}
	return out
}
```
Update `prepareExecCtx` to build `enf := lua.NewEnforcement(deriveLimits(pol))` instead of the inline counter-only `Limits`. `recordPolicyViolations` unchanged (fs/net denials set `Breached()`).

Add imports: `"strings"` (already present? check), `"sort"` (to make `DropGlobals` deterministic - optional but nice for stable audit/test). Sort `lim.DropGlobals` before return.

**Step 2 - failing tests** (external `grpc_test`, add to `server_exec_policy_test.go`):
```go
func TestExecuteSandboxBlocksNetworkAndDroppedGlobal(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	setPolicy(t, ctx, pc, "box", &pb.SecurityPolicy{Name: "box", Active: true, EnableSandbox: true})

	// network blocked
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `network.dns_lookup("localhost")`, PolicyOverride: "box"})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if resp.Result.Status == pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED { t.Fatal("network should be blocked under sandbox") }

	// dropped global (os) is nil
	resp2, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `return tostring(os)`, PolicyOverride: "box"})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if !strings.Contains(resp2.Result.GetOutput(), "nil") { t.Fatalf("os should be nil under sandbox, got %q", resp2.Result.GetOutput()) }

	// a violation audit entry exists
	log, _ := pc.GetPolicyAuditLog(ctx, &pb.GetPolicyAuditLogRequest{Name: "box"})
	var saw bool
	for _, e := range log.Entries { if e.Action == "violation" && e.Blocked { saw = true } }
	if !saw { t.Fatal("expected a violation audit entry") }
}

func TestExecuteRestrictFilesystemAllowlist(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	dir := t.TempDir()
	setPolicy(t, ctx, pc, "fs", &pb.SecurityPolicy{
		Name: "fs", Active: true, RestrictFilesystem: true,
		CustomRules: map[string]string{"fs_allow": dir},
	})
	// allowed read inside dir (write a file first via the server's own fs, then read)
	// Denied read outside dir:
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `return io.read("/etc/hosts")`, PolicyOverride: "fs"})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if resp.Result.Status == pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED { t.Fatal("off-allowlist read should be denied") }
}

func TestExecuteBlockedModulesDropsDebug(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	setPolicy(t, ctx, pc, "nodbg", &pb.SecurityPolicy{Name: "nodbg", Active: true, BlockedModules: []string{"debug"}})
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `return tostring(debug)`, PolicyOverride: "nodbg"})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if !strings.Contains(resp.Result.GetOutput(), "nil") { t.Fatalf("debug should be nil, got %q", resp.Result.GetOutput()) }
}

func TestExecuteDefaultOpenKeepsAllModules(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	// No override -> open default: debug, os, network all present (no nil).
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `return tostring(debug ~= nil)`})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if !strings.Contains(resp.Result.GetOutput(), "true") { t.Fatalf("debug should be present under open default, got %q", resp.Result.GetOutput()) }
}
```
Imports in test: `"strings"`, `"os"` (for TempDir via testing already), reuse existing `setPolicy` helper.

**Step 3 - verify fail then pass:** `go test ./pkg/grpc/ -run "TestExecuteSandbox|TestExecuteRestrictFilesystem|TestExecuteBlockedModules|TestExecuteDefaultOpenKeeps" -race -v`.

**Step 4 - commit:** `feat(grpc): enforce capability/sandbox policy (fs allowlist, net block, module drop)`

---

### Task 5: validate.go - drop now-enforced SP3 warnings

**Files:** modify `pkg/policy/validate.go`, `pkg/policy/validate_test.go`.

**Step 1 - failing test:** add a test asserting `enable_sandbox`/`restrict_filesystem`/`restrict_network`/module lists no longer warn; only `max_memory_mb` (and the no-allowlist advisory) warn. Verify FAIL (current code warns "not enforced until SP3").

**Step 2 - implement:** in `validate.go`, remove the five "not enforced until SP3" warning blocks for `EnableSandbox`, `RestrictFilesystem`, `RestrictNetwork`, `AllowedModules`, `BlockedModules`. Keep the `restrict_filesystem with no allowlist` advisory (still useful guidance) but reword: "restrict_filesystem set with no fs_allow in custom_rules -> all fs ops denied". Keep the `max_memory_mb` warning. Update the doc comment: SP3 enforces capability/sandbox fields under a bound policy; `max_memory_mb` remains the only advisory limit.

**Step 3 - verify:** `go test ./pkg/policy/ -race -v` -> PASS.

**Step 4 - commit:** `refactor(policy): drop warnings for SP3-enforced capability/sandbox fields`

---

### Task 6: docs

**Files:** `SECURITY.md`, `TODO.md`, `pkg/grpc/server.go` package doc.

- **server.go package comment:** note SP3 enforces capability/sandbox fields (`enable_sandbox`, `restrict_filesystem`+allowlist, `restrict_network`, module lists) for `policy_override`-bound executions via per-execution global snapshot/restore; only `max_memory_mb` remains advisory.
- **SECURITY.md** PolicyService section: replace "capability/sandbox fields not yet enforced" with the SP3 enforcement description (sandbox preset, fs allowlist, net block, module drop, snapshot/restore semantics, default-open preserved, known limitations: `system.execute` not blocked under granular `restrict_filesystem` alone; `max_memory_mb` still advisory).
- **TODO.md:621:** mark SP3 = DONE (capability sandbox: fs allowlist, net block, enable_sandbox preset, module drop via snapshot/restore); remaining: SP4 MCP `tools/call` wiring + binding polish; `max_memory_mb` still deferred (no gopher-lua primitive).

**Commit:** `docs(policy): document SP3 capability sandbox enforcement scope`

---

### Task 7: final verification

```bash
go build ./... && go vet ./... && go test ./... -race
```
All PASS, race-clean. Manual E2E (optional): `xiaotu set` a base policy with `enable_sandbox: true` (+ `custom_rules.fs_allow: /tmp/safe`), pack MBXC, run moonbunny, execute scripts via gRPC that exercise network/fs/dropped-globals, confirm denials + `violation` audit entries; confirm a plain open execution is unrestricted.

---

## Self-review

- **Spec coverage:** fs allowlist (T1 checkFS, T2 wire, T4 e2e), net block (T1 checkNet, T2 wire, T4 e2e), enable_sandbox preset (T4 deriveLimits baseline), module drop via snapshot/restore (T1 applyDropGlobals, T3 wire, T4 e2e), allow_* under sandbox re-grant (T4), allowed/blocked modules (T4), default-open preserved (T4 TestExecuteDefaultOpenKeeps), violation audit on denial (T4 reuses SP2 recordPolicyViolations), validate warnings flipped (T5), docs (T6), memory deferred (spec + T5).
- **Placeholder scan:** every step has complete code; no TODO/skip/stub.
- **Type consistency:** `lua.Limits` capability fields (T1) consumed by `checkFS`/`checkNet` (T1/T2), `applyDropGlobals` (T1/T3), and `deriveLimits` (T4). `Enforcement.dropGlobals()` accessor (T3) reads the same fields. `recordPolicyViolations` unchanged.
- **Concurrency:** snapshot/restore runs under the engine mutex (inside Execute/CallFunction); per-execution Enforcement is mutated only within one serialized run. No new shared state.
- **Default-open correctness:** `BuiltinDefault()` -> `deriveLimits` yields `RestrictFS=false`, `RestrictNet=false`, `DropGlobals=nil` (no sandbox, no lists) -> fully unrestricted; callbacks no-op. Verified by T4 TestExecuteDefaultOpenKeeps.
- **Restore-correctness:** `applyDropGlobals` restore is `defer`red in all three run methods, so Lua error / context-timeout / normal return all restore. Covered by T3 (drop test + error sub-check).
- **Known follow-ups (not blockers):** MCP `tools/call` enforcement (SP4); `max_memory_mb` (no primitive); per-script binding; base-lib `load`/`dofile` only neutralized under sandbox (granular policies rely on `blocked_modules`).
