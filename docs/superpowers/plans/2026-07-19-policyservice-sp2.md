# PolicyService SP2 (Execution-Limits Enforcement) Implementation Plan

> **For execution:** follow superpowers TDD per task. Each task ends green:
> `go build ./... && go vet ./... && go test ./... -race` (scoped subset noted where relevant).
> Commit per task using existing `type(scope): subject` style. **No `Co-authored-by` trailer** (user convention).

**Goal:** Bind `ExecuteRequest.policy_override` to an execution and enforce `max_execution_time`, `max_file_operations`, `max_network_connections` against the Lua VM, recording `violation` audit entries on breach. Default-open posture preserved; memory caps and SP3 sandbox fields remain documented-only.

**Spec:** `docs/superpowers/specs/2026-07-19-policyservice-sp2-design.md`.

**Architecture:** Two new pieces, no proto change.
- `pkg/lua/enforce.go`: engine-local `Limits`, `Enforcement` (per-execution counters + breach state), context plumbing (`WithEnforcement` / `EnforcementFromContext`), and `chargeFileOps(L)` / `chargeNetOps(L)` that read enforcement from `L.Context()` (no-op when absent) and `L.RaiseError` on breach. `pkg/lua` stays decoupled from `pkg/policy`.
- `pkg/grpc/server_exec_policy.go`: `resolvePolicy`, `execTimeout`, `prepareExecCtx`, `recordPolicyViolations` helpers. Wired into `Execute` / `ExecuteStream` / `ExecuteBatch` (which today ignore `policy_override` and build the ctx ad-hoc).
- Existing io/system/network Go callbacks in `engine.go` call `chargeFileOps(L)` / `chargeNetOps(L)` as their first statement.

**Key verified facts (do not re-litigate):**
- gopher-lua v1.1.1 `LState.SetContext` swaps in `mainLoopWithContext`, which polls `L.ctx.Done()` every instruction and raises on expiry (`vendor .../gopher-lua@v1.1.1/vm.go:37-57`, `state.go:2261`). So `context.WithTimeout` + the existing `e.L.SetContext(ctx)` (`engine.go:155`) already interrupts CPU loops. **No hook code.**
- Engine uses one shared `*lua.LState` serialized by a mutex (`engine.go:22`) — per-execution state must ride the context.
- `Server.policy` is `policystore.Store` (`server.go:63`); `peerUser(ctx)` exists (`server_policy.go:44`); audit pattern `s.policy.Audit(policystore.AuditEntry{...})` (`server_policy.go:100`).
- `Execute`/`ExecuteStream`/`ExecuteBatch` already import `lua`, `policystore`, `codes`, `status`, `context`, `time` (`server.go:8-37`).

---

### Task 1: `pkg/lua/enforce.go` + tests

**Files:** create `pkg/lua/enforce.go`, `pkg/lua/enforce_test.go`.

**Step 1 — failing test** (`pkg/lua/enforce_test.go`):
```go
package lua

import (
	"context"
	"strings"
	"testing"
	"time"

	lua "github.com/yuin/gopher-lua"
)

func TestEnforcementNoOpWhenAbsent(t *testing.T) {
	e := NewEngine()
	defer e.Close()
	e.RegisterIOModule()
	// No enforcement in ctx -> unrestricted.
	if _, err := e.Execute(context.Background(), `for i=1,5 do io.exists("/") end`); err != nil {
		t.Fatalf("unexpected error without enforcement: %v", err)
	}
}

func TestFileOpCounterBreaches(t *testing.T) {
	e := NewEngine()
	defer e.Close()
	e.RegisterIOModule()
	enf := NewEnforcement(Limits{MaxFileOps: 3})
	ctx := WithEnforcement(context.Background(), enf)
	_, err := e.Execute(ctx, `for i=1,10 do io.exists("/") end`)
	if err == nil {
		t.Fatal("expected breach error, got nil")
	}
	if !enf.Breached() || !strings.Contains(enf.Reason(), "max_file_operations") {
		t.Fatalf("breach not recorded: breached=%v reason=%q", enf.Breached(), enf.Reason())
	}
}

func TestNetOpChargeUnderPCall(t *testing.T) {
	// Exercise the net counter in isolation (no real curl).
	L := lua.NewState()
	defer L.Close()
	enf := NewEnforcement(Limits{MaxNetOps: 1})
	L.SetContext(WithEnforcement(context.Background(), enf))
	fn := func(L *lua.LState) int { chargeNetOps(L); return 0 }
	if err := L.PCall0(L.NewFunction(fn)); err != nil { // netOps=1, ok
		t.Fatalf("first charge should pass: %v", err)
	}
	if err := L.PCall0(L.NewFunction(fn)); err == nil || !enf.Breached() ||
		!strings.Contains(enf.Reason(), "max_network_connections") {
		t.Fatalf("expected net breach: err=%v breached=%v reason=%q", err, enf.Breached(), enf.Reason())
	}
}

func TestTimeoutInterruptsCPULoop(t *testing.T) {
	e := NewEngine()
	defer e.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := e.Execute(ctx, `while true do end`); err == nil {
		t.Fatal("expected timeout error for CPU loop")
	}
}

func TestCounterIsolationPerExecution(t *testing.T) {
	e := NewEngine()
	defer e.Close()
	e.RegisterIOModule()
	enf1 := NewEnforcement(Limits{MaxFileOps: 1})
	_, _ = e.Execute(WithEnforcement(context.Background(), enf1), `io.exists("/"); io.exists("/")`)
	if !enf1.Breached() {
		t.Fatal("first execution should breach")
	}
	enf2 := NewEnforcement(Limits{MaxFileOps: 100})
	if _, err := e.Execute(WithEnforcement(context.Background(), enf2), `io.exists("/")`); err != nil || enf2.Breached() {
		t.Fatalf("second execution should be clean: err=%v breached=%v", err, enf2.Breached())
	}
}
```

**Step 2 — verify fail:** `go test ./pkg/lua/ -run TestEnforcement -v` → FAIL `undefined: NewEnforcement` etc.

**Step 3 — implement** `pkg/lua/enforce.go`:
```go
package lua

import (
	"context"
	"fmt"

	lua "github.com/yuin/gopher-lua"
)

// Limits are the static per-execution caps derived from a security policy. A
// zero value means unlimited. pkg/lua owns this type to keep the engine
// decoupled from pkg/policy; the gRPC layer maps policy.Policy -> Limits.
type Limits struct {
	MaxFileOps int32
	MaxNetOps  int32
}

// Enforcement carries the live per-execution counters and breach state. It is
// attached to the execution context and read inside the wrapped Lua callbacks
// via L.Context(). The engine uses a single shared LState (no per-execution
// object), so this struct is the per-execution channel.
type Enforcement struct {
	limits   Limits
	fileOps  int32
	netOps   int32
	breached bool
	reason   string
}

func NewEnforcement(l Limits) *Enforcement { return &Enforcement{limits: l} }

type enforcementCtxKey struct{}

// WithEnforcement attaches an Enforcement to ctx. A nil Enforcement is a no-op
// (returns ctx unchanged).
func WithEnforcement(ctx context.Context, e *Enforcement) context.Context {
	if e == nil {
		return ctx
	}
	return context.WithValue(ctx, enforcementCtxKey{}, e)
}

// EnforcementFromContext returns the attached Enforcement, or nil if absent
// (MCP tools/call path, unit tests) - in which case charging is a no-op.
func EnforcementFromContext(ctx context.Context) *Enforcement {
	if e, ok := ctx.Value(enforcementCtxKey{}).(*Enforcement); ok {
		return e
	}
	return nil
}

func (e *Enforcement) Breached() bool { return e != nil && e.breached }
func (e *Enforcement) Reason() string {
	if e == nil {
		return ""
	}
	return e.reason
}

// chargeFileOps increments the file-op counter and raises a Lua error when the
// cap is exceeded. No-op when no Enforcement is attached or MaxFileOps == 0.
func chargeFileOps(L *lua.LState) {
	ctx := L.Context()
	if ctx == nil {
		return
	}
	e := EnforcementFromContext(ctx)
	if e == nil || e.limits.MaxFileOps <= 0 {
		return
	}
	e.fileOps++
	if e.fileOps > e.limits.MaxFileOps {
		e.breached = true
		e.reason = fmt.Sprintf("policy violation: max_file_operations (%d) exceeded", e.limits.MaxFileOps)
		L.RaiseError("%s", e.reason)
	}
}

// chargeNetOps increments the network-op counter and raises a Lua error when
// the cap is exceeded.
func chargeNetOps(L *lua.LState) {
	ctx := L.Context()
	if ctx == nil {
		return
	}
	e := EnforcementFromContext(ctx)
	if e == nil || e.limits.MaxNetOps <= 0 {
		return
	}
	e.netOps++
	if e.netOps > e.limits.MaxNetOps {
		e.breached = true
		e.reason = fmt.Sprintf("policy violation: max_network_connections (%d) exceeded", e.limits.MaxNetOps)
		L.RaiseError("%s", e.reason)
	}
}
```

**Step 4 — verify pass:** `go test ./pkg/lua/ -race -v` → PASS (note: Task 2 wires the callbacks; `TestFileOpCounterBreaches` won't pass until Task 2. To keep Task 1 self-contained, gate that one test behind Task 2 or move it — simplest: leave it; it fails now, passes after Task 2. Acceptable since Task 2 immediately follows. Alternatively run only `TestEnforcementNoOpWhenAbsent TestNetOpChargeUnderPCall TestTimeoutInterruptsCPULoop TestCounterIsolationPerExecution` green here and let `TestFileOpCounterBreaches` go green at Task 2.)

**Decision:** move `TestFileOpCounterBreaches` and `TestCounterIsolationPerExecution` into Task 2 (they need the wired callbacks). Task 1 ships enforce.go + `TestNetOpChargeUnderPCall` + `TestTimeoutInterruptsCPULoop`. Reorder accordingly.

**Step 5 — commit:** `feat(lua): add per-execution enforcement (limits + context-carried counters)`

---

### Task 2: wire charge into engine.go callbacks

**Files:** modify `pkg/lua/engine.go`; tests move here.

**Step 1 — add the two end-to-end tests** to `pkg/lua/enforce_test.go` (from Task 1's Step 1 list): `TestFileOpCounterBreaches`, `TestCounterIsolationPerExecution`. Verify they FAIL first (callbacks not yet charging).

**Step 2 — implement:** add `chargeFileOps(L)` as the first statement of `readFile`, `writeFile`, `fileExists`, `listFiles`, `removeFile`, `renameFile`; add `chargeNetOps(L)` as the first statement of `httpGet`, `httpPost`, `dnsLookup`. Example:
```go
func readFile(L *lua.LState) int {
	path := L.CheckString(1)
	chargeFileOps(L)
	data, err := os.ReadFile(path)
	// ... unchanged ...
}
```
Wait — `L.CheckString(1)` before charge: if the arg is bad, CheckString raises first. Fine. But charge should run regardless of args; put `chargeFileOps(L)` first, then `path := L.CheckString(1)`. Do that for all.
```go
func readFile(L *lua.LState) int {
	chargeFileOps(L)
	path := L.CheckString(1)
	data, err := os.ReadFile(path)
	// ...
}
```
Apply the same first-line pattern to all 9 callbacks. Registration functions are unchanged.

**Step 3 — verify pass:** `go test ./pkg/lua/ -race -v` → all PASS, race-clean.

**Step 4 — commit:** `feat(lua): charge file/network operation counters from io/system/network callbacks`

---

### Task 3: gRPC policy resolution + enforcement wiring + Execute + tests

**Files:** create `pkg/grpc/server_exec_policy.go`, `pkg/grpc/server_exec_policy_test.go`; modify `pkg/grpc/server.go` (`Execute`, `ExecuteStream`, `ExecuteBatch`).

**Step 1 — failing test** (`pkg/grpc/server_exec_policy_test.go`, external `grpc_test`):
```go
package grpc_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"shodow/moonbunny/pkg/config"
	pb "shodow/moonbunny/proto"
)

func setPolicy(t *testing.T, ctx context.Context, pc pb.PolicyServiceClient, name string, p *pb.SecurityPolicy) {
	t.Helper()
	if _, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{Name: name, Policy: p}); err != nil {
		t.Fatalf("SetPolicy(%s): %v", name, err)
	}
}

func TestExecuteUnknownPolicyOverrideRejected(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	_, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source:          "print('hi')",
		PolicyOverride:  "nope",
	})
	if st, ok := status.FromError(err); !ok || st.Code() != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
}

func TestExecuteFileOpsPolicyBreachesAndAudits(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	setPolicy(t, ctx, pc, "tight", &pb.SecurityPolicy{Name: "tight", Active: true, MaxFileOperations: 2})

	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source:         `for i=1,10 do io.exists("/") end`,
		PolicyOverride: "tight",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Result.Status == pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatal("expected non-completed status under breached policy")
	}

	log, err := pc.GetPolicyAuditLog(ctx, &pb.GetPolicyAuditLogRequest{Name: "tight"})
	if err != nil {
		t.Fatalf("audit log: %v", err)
	}
	var sawViolation int
	for _, e := range log.Entries {
		if e.Action == "violation" && e.Blocked {
			sawViolations++
		}
	}
	if sawViolations == 0 {
		t.Fatal("expected a violation audit entry")
	}
}

func TestExecuteTimeoutPolicyInterruptsCPULoop(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	d := (200 * time.Millisecond).String()
	setPolicy(t, ctx, pc, "quick", &pb.SecurityPolicy{Name: "quick", Active: true, MaxExecutionTime: durationpb(d)})

	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source:         `while true do end`,
		PolicyOverride: "quick",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Result.Status != pb.ExecutionStatus_EXECUTION_STATUS_TIMEOUT {
		t.Fatalf("expected TIMEOUT, got %s", resp.Result.Status)
	}
}

func TestExecuteDefaultOpenUnrestricted(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	// No policy_override -> open default. A heavy-ish script completes.
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `for i=1,1000 do io.exists("/") end`})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Result.Status != pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatalf("expected completed under open default, got %s: %s", resp.Result.Status, resp.Result.Error)
	}
}
```
Imports needed in test: `durationpb "google.golang.org/protobuf/types/known/durationpb"`. Note: `MaxExecutionTime` is `*durationpb.Duration` on the wire; build it via `durationpb.New(200*time.Millisecond)` rather than the string helper above — correct that in the test:
```go
	"google.golang.org/protobuf/types/known/durationpb"
	...
	setPolicy(t, ctx, pc, "quick", &pb.SecurityPolicy{Name: "quick", Active: true, MaxExecutionTime: durationpb.New(200 * time.Millisecond)})
```

**Step 2 — verify fail:** `go test ./pkg/grpc/ -run TestExecute -v` → unknown policy not rejected; no enforcement.

**Step 3 — implement** `pkg/grpc/server_exec_policy.go`:
```go
package grpc

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"shodow/moonbunny/pkg/lua"
	policystore "shodow/moonbunny/pkg/policy"
	pb "shodow/moonbunny/proto"
)

// resolvePolicy maps policy_override to an effective policy. Empty -> open
// built-in default. A non-empty name absent from the store is a hard error:
// moonbunny never silently falls back to open for an explicitly named policy.
func (s *Server) resolvePolicy(req *pb.ExecuteRequest) (policystore.Policy, error) {
	if name := req.GetPolicyOverride(); name != "" {
		p, ok := s.policy.Get(name)
		if !ok {
			return policystore.Policy{}, status.Errorf(codes.InvalidArgument, "policy_override %q not found", name)
		}
		return p, nil
	}
	return policystore.BuiltinDefault(), nil
}

// execTimeout returns the effective execution timeout: min(request, policy),
// ignoring zero (unlimited) values. Zero means no timeout.
func execTimeout(req *pb.ExecuteRequest, pol policystore.Policy) time.Duration {
	var t time.Duration
	if ot := req.GetOptions().GetTimeout(); ot != nil {
		t = ot.AsDuration()
	}
	if pol.MaxExecutionTime > 0 && (t == 0 || pol.MaxExecutionTime < t) {
		t = pol.MaxExecutionTime
	}
	return t
}

// prepareExecCtx resolves the bound policy and returns an execution context
// carrying the enforcement counters and the effective timeout, plus the
// enforcement (for post-run breach checks) and policy (for audit attribution).
func (s *Server) prepareExecCtx(req *pb.ExecuteRequest) (context.Context, context.CancelFunc, *lua.Enforcement, policystore.Policy, error) {
	pol, err := s.resolvePolicy(req)
	if err != nil {
		return nil, nil, nil, policystore.Policy{}, err
	}
	enf := lua.NewEnforcement(lua.Limits{
		MaxFileOps: pol.MaxFileOperations,
		MaxNetOps:  pol.MaxNetworkConnections,
	})
	ctx, cancel := context.WithCancel(context.Background())
	if t := execTimeout(req, pol); t > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), t)
	}
	ctx = lua.WithEnforcement(ctx, enf)
	return ctx, cancel, enf, pol, nil
}

// recordPolicyViolations appends a violation audit entry when a bound policy
// was breached (counter exceeded) or when a policy-bound execution timed out.
// No-op for the open default (it has zero caps and no timeout).
func (s *Server) recordPolicyViolations(gctx context.Context, enf *lua.Enforcement, pol policystore.Policy, execCtx context.Context, req *pb.ExecuteRequest) {
	switch {
	case enf != nil && enf.Breached():
		s.auditViolation(gctx, pol, enf.Reason())
	case pol.MaxExecutionTime > 0 && execTimeout(req, pol) == pol.MaxExecutionTime &&
		execCtx.Err() == context.DeadlineExceeded:
		s.auditViolation(gctx, pol, "policy violation: max_execution_time exceeded")
	}
}

func (s *Server) auditViolation(gctx context.Context, pol policystore.Policy, msg string) {
	s.policy.Audit(policystore.AuditEntry{
		Timestamp: time.Now(),
		Action:    "violation",
		Name:      pol.Name,
		User:      peerUser(gctx),
		Message:   msg,
		Blocked:   true,
	})
}
```

**Step 4 — wire `Execute`** (`server.go:820`). Replace the `_ context.Context` param with `gctx context.Context` and the ctx-building block (lines 834-838) with `prepareExecCtx`; after `executeOne` returns, call `recordPolicyViolations`:
```go
func (s *Server) Execute(gctx context.Context, req *pb.ExecuteRequest) (*pb.ExecuteResponse, error) {
	source, err := s.resolveSource(req.ScriptName, req.Source, "")
	if err != nil {
		// ... existing FAILED-result block unchanged ...
	}

	ctx, cancel, enf, pol, perr := s.prepareExecCtx(req)
	if perr != nil {
		cancel() // return nil, nil cleanup not needed; prepareExecCtx returns nil cancel on err, but be safe
		return nil, perr
	}

	execID := fmt.Sprintf("exec-%d", time.Now().UnixNano())
	ae := &activeExecution{ /* unchanged fields */ cancel: cancel, /* ... */}
	s.activeMu.Lock()
	s.activeExecutions[execID] = ae
	s.activeMu.Unlock()

	go func() {
		defer close(ae.done)
		resp := s.executeOne(ctx, source, req)
		ae.result = resp.Result
		s.recordPolicyViolations(gctx, enf, pol, ctx, req)
		s.record(execID, req, resp.Result, ae.startedAt)
		s.activeMu.Lock()
		delete(s.activeExecutions, execID)
		s.activeMu.Unlock()
	}()

	<-ae.done
	return &pb.ExecuteResponse{ExecutionId: execID, Result: ae.result}, nil
}
```
Guard: `prepareExecCtx` returns `nil` cancel on the error path; the `if perr != nil` branch must not call nil cancel. Write `if perr != nil { return nil, perr }` (cancel is nil there — safe to skip).

**Step 5 — wire `ExecuteStream`** (`server.go:871`): `gctx := stream.Context()`; replace lines 899-902 ctx-building with `ctx, cancel, enf, pol, perr := s.prepareExecCtx(req); if perr != nil { return perr }`; in the goroutine after the run, set `ae.result` and after `res := <-resCh`, before `s.record`, call `s.recordPolicyViolations(gctx, enf, pol, ctx, req)`. (The stream runs `s.engine.Execute(ctx, source)` directly; the enforcement in `ctx` is honored by the wrapped callbacks and the timeout via `L.SetContext`.)

**Step 6 — wire `ExecuteBatch`** (`server.go:988`): name the handler ctx `gctx`. Per request `r`, after `resolveSource` succeeds, replace `resp := s.executeOne(context.Background(), source, r)` (line 1009) with:
```go
ctx, cancel, enf, pol, perr := s.prepareExecCtx(r)
if perr != nil {
	execID := fmt.Sprintf("exec-%d", time.Now().UnixNano())
	resp := &pb.ExecuteResponse{
		ExecutionId: execID,
		Result: &pb.ExecutionResult{
			Status: pb.ExecutionStatus_EXECUTION_STATUS_FAILED,
			Error:  status.Convert(perr).Message(),
			StartedAt: timestamppb.Now(), CompletedAt: timestamppb.Now(),
		},
	}
	responses = append(responses, resp)
	failed++
	cancel() // nil on err path; guard or skip
	continue
}
resp := s.executeOne(ctx, source, r)
s.recordPolicyViolations(gctx, enf, pol, ctx, r)
cancel()
resp.ExecutionId = fmt.Sprintf("exec-%d", time.Now().UnixNano())
```
Drop the nil-cancel call on the err branch.

**Step 7 — verify pass:** `go build ./... && go test ./pkg/grpc/ -run "TestExecute" -race -v` → PASS.

**Step 8 — commit:** `feat(grpc): enforce policy_override limits (timeout + op counters) with violation audit`

---

### Task 4: validate.go — drop now-enforced warnings

**Files:** modify `pkg/policy/validate.go`, `pkg/policy/validate_test.go`.

**Step 1 — failing test:** add to `validate_test.go`:
```go
func TestValidateEnforcedLimitsNoWarning(t *testing.T) {
	p := Policy{Name: "lim", MaxExecutionTime: 5e9, MaxFileOperations: 3, MaxNetworkConnections: 2}
	errs, warns := Validate(p)
	if len(errs) != 0 { t.Fatalf("unexpected errs: %v", errs) }
	for _, w := range warns {
		if strings.Contains(w, "max_execution_time") || strings.Contains(w, "operation counters") ||
			strings.Contains(w, "max_file_operations") || strings.Contains(w, "max_network_connections") {
			t.Fatalf("enforced limit should not warn: %q", w)
		}
	}
}
```
Add `"strings"` import. Verify FAIL (current code warns).

**Step 2 — implement:** in `validate.go`, delete the three warning blocks for `MaxExecutionTime`, `MaxMemoryMB`'s sibling is memory (keep memory warning), and the combined `MaxFileOperations || MaxNetworkConnections` counters. Specifically remove:
```go
if p.MaxExecutionTime > 0 { warnings = append(warnings, "max_execution_time accepted but not enforced until SP2") }
if p.MaxFileOperations > 0 || p.MaxNetworkConnections > 0 { warnings = append(warnings, "operation counters accepted but not enforced until SP2") }
```
Keep the `MaxMemoryMB > 0` warning (relabel "until SP2" → "no gopher-lua memory primitive; deferred"). Keep all SP3 sandbox/module warnings. Update the doc comment: "SP2 enforces execution time and operation counters; memory and capability/sandbox fields remain advisory."

**Step 3 — verify pass:** `go test ./pkg/policy/ -race -v` → PASS (existing `TestValidateWarningsForUnenforcedFields` uses only SP3 fields, still warns; `TestValidateAcceptsOpen` unaffected).

**Step 4 — commit:** `refactor(policy): drop warnings for SP2-enforced limits (time + op counters)`

---

### Task 5: docs

**Files:** `SECURITY.md`, `TODO.md`, `pkg/grpc/server.go` package doc.

- **server.go:1-6** package comment: change "not yet enforced against execution" → note SP2 enforces `max_execution_time` + operation counters; memory + capability sandbox fields still advisory (SP3).
- **SECURITY.md** PolicyService section: replace "managed and audited but NOT yet enforced" with: enforcement is live for `policy_override`-bound executions covering `max_execution_time`, `max_file_operations`, `max_network_connections` (default posture remains open); `max_memory_mb` and the capability/sandbox fields are not yet enforced (SP3).
- **TODO.md:621**: append SP2 = DONE (execution-time + op-counter enforcement + violation audit); remaining: SP3 capability sandbox, SP4 MCP tools/call wiring + binding polish.

**Commit:** `docs(policy): document SP2 enforcement scope (time + op counters; memory/sandbox deferred)`

---

### Task 6: final verification

```bash
go build ./... && go vet ./... && go test ./... -race
```
All PASS, race-clean. Manual E2E (optional): `xiaotu set` a base policy with `max_file_operations: 2`, pack MBXC, run moonbunny, execute a script via gRPC that loops `io.exists`, confirm FAILED result + a `violation` entry via `GetPolicyAuditLog`.

---

## Self-review

- **Spec coverage:** binding+unknown-reject (T3), timeout incl. CPU loop (T1 TestTimeoutInterruptsCPULoop, T3 TestExecuteTimeoutPolicyInterruptsCPULoop), file counter (T2/T3), net counter (T1 TestNetOpChargeUnderPCall), violation audit incl. timeout (T3 recordPolicyViolations), default-open preserved (T3 TestExecuteDefaultOpenUnrestricted), validate warnings flipped (T4), docs (T5), memory deferred (spec + validate).
- **Placeholder scan:** every step has complete code; no TODO/skip/stub.
- **Type consistency:** `lua.Limits`/`Enforcement`/`WithEnforcement`/`EnforcementFromContext` (T1) consumed by engine callbacks (T2) and `prepareExecCtx` (T3). `recordPolicyViolations` uses `enf.Breached()`/`Reason()` (T1) and `s.policy.Audit`/`peerUser` (existing). `execTimeout` reused in both `prepareExecCtx` and `recordPolicyViolations`.
- **Concurrency:** `Enforcement` is mutated only within one serialized execution (engine mutex) and read after completion (happens-before via `ae.done`/batch sync loop). No new shared state.
- **Known follow-ups (not blockers):** MCP `tools/call` enforcement (SP4); capability sandbox (SP3); per-script binding.
