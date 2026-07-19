# PolicyService SP2 - Execution-Limits Enforcement

- **Date:** 2026-07-19
- **Sub-project:** SP2 of the PolicyService "full sandbox model" (4-sub-project decomposition)
- **Status:** Design approved; ready for implementation plan
- **Depends on:** SP1 (done) - `pkg/policy` store + 5 RPCs + config/MBXC + audit (`server.go:63` holds `policystore.Store`)
- **Blocks:** SP3 (capability sandbox), SP4 (binding polish + MCP wiring)

## Context

SP1 shipped the **management plane**: policies can be created, stored (MBXC base + runtime overlay), listed, audited - but none of it is enforced. `ExecuteRequest.policy_override` exists in the proto (`proto/moonbunny.pb.go:1420`) and is consumed nowhere outside generated code. Today every Lua execution runs with full system access and no limits beyond an optional per-request `Options.Timeout`.

SP2 makes policies **do something**: it binds `policy_override` to an execution and enforces the three **execution-limit** fields against the Lua VM. The capability/sandbox fields (module allow/block, filesystem/network restrictions, `enable_sandbox`) remain SP3 by design - this milestone is about quantitative limits, not access control.

## Goals

- Resolve `ExecuteRequest.policy_override` to a stored policy at execution time; bind the derived limits to the VM.
- Enforce `max_execution_time` (wall-clock timeout, robust against CPU loops).
- Enforce `max_file_operations` and `max_network_connections` (per-execution operation counters).
- Record a **violation** audit entry when a bound policy is breached.
- Preserve the **default-open** posture: an unbound execution (no `policy_override`) runs unrestricted, exactly as before.
- Ship as a tested increment with a clear scope boundary (what is and isn't enforced).

## Non-goals (deferred to SP3/SP4)

- Enforcing `max_memory_mb` - gopher-lua v1.1.1 has no memory primitive; stays a validation warning.
- Enforcing the capability/sandbox fields: `allow_network_access`, `restrict_filesystem`, `restrict_network`, `enable_sandbox`, `allow_*` module flags, `allowed_modules`/`blocked_modules` - all SP3.
- Wiring enforcement into the MCP `tools/call` path (`CallRegisteredTool` uses `context.Background()`) - SP4.
- Per-script policy binding (only per-request via `policy_override` in v1).
- Persisting runtime `SetPolicy`/`DeletePolicy` changes (unchanged from SP1 - overlay only).

## Decisions

- **Default posture stays open (opt-in).** `policy_override` empty -> resolve to `BuiltinDefault()` (all limits zero = unlimited). A named policy *adds* restrictions; it never grants more than the open baseline.
- **Unknown policy name is a hard error.** `policy_override` naming a policy not in the store -> gRPC `codes.InvalidArgument` (fail closed on an explicit-but-unknown name; never silently fall back to open). Chosen over silent open-fallback to avoid masking misconfiguration.
- **Limits are quantitative only.** `MaxFileOperations` / `MaxNetworkConnections` count Lua API calls; `0` means unlimited. Boolean access-control fields are SP3.
- **Enforcement state rides on the `context`.** `pkg/lua/engine.go:22` uses a single shared `*lua.LState` (serialized by a mutex - no per-execution object). Per-execution counters therefore cannot live on the engine or LState; they are carried in the execution `context.Context` and read back inside the wrapped Go callbacks via `L.Context()` - the same channel `executeCommand` already uses (`engine.go:262`). This is opt-in per execution: when no enforcement is in the context (e.g. `CallRegisteredTool`, unit tests), the callbacks are no-ops and behavior is unchanged.
- **Timeout needs no custom hook.** gopher-lua v1.1.1 `LState.SetContext` swaps in `mainLoopWithContext`, which polls `L.ctx.Done()` on every interpreter instruction (`vm.go:37-57`) and raises an error on expiry. So `context.WithTimeout` + the existing `L.SetContext(ctx)` call (`engine.go:155`) already interrupts pure CPU loops (`while true do end`). No debug/instruction-count hook is required.
- **Effective timeout = min(request, policy).** `min(req.Options.Timeout, policy.MaxExecutionTime)`, considering only positive (non-zero) values. A request may always ask for *less* time than the policy allows; the policy caps.
- **Counter mapping (documented):** `max_file_operations` counts each `io.read`/`io.write`/`io.exists`/`io.list`/`system.remove`/`system.rename` call; `max_network_connections` counts each `network.get`/`network.post`/`network.dns_lookup` call. (The current network API shells out to `curl`/`nslookup` - one process per call - so "connection" maps to "call".) `system.execute` (the shell escape hatch) is not counted in SP2; it remains bounded only by the timeout via `exec.CommandContext`.

## Architecture overview

Two new pieces, no proto change:

1. **`pkg/lua/enforce.go`** - engine-local enforcement, no dependency on `pkg/policy`:
   - `Limits{ MaxFileOps, MaxNetOps int32 }` - the static caps (0 = unlimited).
   - `Enforcement` - per-execution runtime counters + breach flag/reason.
   - Context plumbing: `WithEnforcement(ctx, *Enforcement)`, `EnforcementFromContext(ctx)`.
   - `chargeFileOps(L)` / `chargeNetOps(L)` - read enforcement from `L.Context()`; if absent, no-op; if the relevant cap is `> 0`, increment and `L.RaiseError(...)` on breach (recording breach+reason on the `Enforcement`).
2. The existing io/system/network Go callbacks in `engine.go` call `chargeFileOps(L)` / `chargeNetOps(L)` as their first statement. Registration (`RegisterIOModule` etc.) is unchanged.

The gRPC layer (`pkg/grpc/server.go`) gains:
- `resolvePolicy(req) (policy.Policy, error)` - empty -> `BuiltinDefault()`; unknown -> `InvalidArgument`.
- `prepareExecCtx(gctx, req) (execCtx, cancel, *lua.Enforcement, policy.Policy, error)` - resolves the policy, derives `lua.Limits`, attaches an `*lua.Enforcement` to the context, and folds `policy.MaxExecutionTime` into the timeout via `min()`. Replaces the ad-hoc `context.WithTimeout` blocks in `Execute`/`ExecuteStream`/`ExecuteBatch`.
- `recordViolationIfBreached(gctx, enf, pol)` - after execution, if `enf.Breached()`, append `AuditEntry{Action:"violation", Name:pol.Name, Blocked:true, User:peerUser(gctx), Message:enf.Reason()}` via `s.policy.Audit(...)`. Reuses SP1's audit ring and `peerUser` helper verbatim.

`pkg/policy/validate.go` is updated: `max_execution_time` and the operation counters are now enforced, so their "not enforced until SP2" warnings are removed. `max_memory_mb` and all SP3 sandbox/module warnings remain.

## What gets enforced (summary)

| Policy field | SP2 behavior |
|---|---|
| `max_execution_time` | Enforced - effective timeout `min(req, policy)`; interrupts CPU loops via gopher-lua context polling. Breach -> `EXECUTION_STATUS_TIMEOUT`. |
| `max_file_operations` | Enforced - counts io/system fs calls; breach aborts + audit. |
| `max_network_connections` | Enforced - counts network.* calls; breach aborts + audit. |
| `max_memory_mb` | Not enforced (no primitive) - stays a warning. |
| `allow_network_access` / `restrict_*` / `enable_sandbox` / module lists | Not enforced - SP3 capability sandbox. |

## Testing strategy

- `pkg/lua/enforce_test.go`: counter increment + breach on file and network ops; no-op when no enforcement in context; timeout (via `context.WithTimeout`) interrupts a tight CPU loop and returns an error; counter state is per-execution (isolated via context).
- `pkg/grpc/server_policy_enforce_test.go` (external `grpc_test`): bound policy with `max_file_operations` aborts a script that exceeds it and produces a `violation` entry in `GetPolicyAuditLog`; `max_execution_time` aborts a CPU loop; unknown `policy_override` -> `codes.InvalidArgument`; empty `policy_override` (default) leaves a heavy script unrestricted; `min(req, policy)` timeout precedence.
- `pkg/policy/validate_test.go`: updated to reflect that timeout/counter warnings are gone; memory + sandbox warnings remain.
- All tests run under `go test ./... -race`.

## Open items (resolved in the plan)

1. Exact error message text for breaches and the `EXECUTION_STATUS` mapping (counter breach -> `FAILED` with a descriptive `Error`, since proto has no `VIOLATION` status; the audit log is the authoritative violation record).
2. Whether to record a violation on *timeout* as well as on counter breach (yes - a timeout under a bound policy is also a violation; an unbound/default timeout is not).

## Acceptance criteria

- `policy_override` resolves: empty -> open default; unknown -> `InvalidArgument`; known -> enforced.
- `max_execution_time`, `max_file_operations`, `max_network_connections` are enforced against real Lua executions, including CPU loops.
- Breaches append a `violation` audit entry retrievable via `GetPolicyAuditLog`.
- Default-open behavior is preserved (unbound executions unrestricted).
- `validate.go` no longer warns for the now-enforced fields.
- `go build ./...`, `go vet ./...`, and `go test ./... -race` pass.
- `SECURITY.md` / `TODO.md` reflect the new enforcement scope.
