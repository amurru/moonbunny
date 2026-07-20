# PolicyService SP3 - Capability Sandbox

- **Date:** 2026-07-20
- **Sub-project:** SP3 of the PolicyService "full sandbox model" (4-sub-project decomposition)
- **Status:** Design approved (scope decision: snapshot/restore globals); ready for implementation plan
- **Depends on:** SP2 (done) - `pkg/lua/enforce.go` (`Limits`/`Enforcement`/context plumbing), `pkg/grpc/server_exec_policy.go` (`resolvePolicy`/`prepareExecCtx`/`recordPolicyViolations`)
- **Blocks:** SP4 (MCP `tools/call` wiring + binding polish)

## Context

SP1 shipped the management plane; SP2 bound `policy_override` to an execution and enforced the **quantitative** limits (`max_execution_time`, `max_file_operations`, `max_network_connections`) via a context-carried `Enforcement`. The **capability/sandbox** fields - module allow/block, filesystem/network access control, `enable_sandbox` - are still accepted-but-ignored (validation warnings only).

SP3 makes those fields **do something**: it enforces access control against the Lua VM. Unlike SP2's counters, capability gating is qualitative - "may this script touch the network at all", "may it read this path", "may it see the `debug` library".

The architectural constraint that shapes this design (carried verbatim from SP2): `pkg/lua/engine.go:22` uses **one shared `*lua.LState`** serialized by a mutex. There is no per-execution VM object. gopher-lua v1.1.1 opens all standard libraries as **globals** via `OpenLibs()` (`linit.go:46`), and `loadlib` (C-module loading) already raises "not supported" (`loadlib.go:111`). Moonbunny's custom `io`/`system`/`network` modules (`engine.go:90-124`) override/add globals on top.

Two distinct gating surfaces follow from that:

1. **Moonbunny-owned callbacks** (`io.*`, `system.remove`/`rename`, `network.*`) - these are Go functions we control, so access control is a call-time check reading the context-carried `Enforcement`, exactly like SP2's `chargeFileOps`/`chargeNetOps`. Clean, no global mutation.
2. **gopher-lua-owned globals** (`os`, `debug`, `require`, `package`, base-lib `dofile`/`loadfile`/`load`/`loadstring`) - these are not our callbacks. The only way to gate them per-execution on a shared LState is to **nil them out for the duration of one run and restore them after**.

## Scope decision (resolved)

Module/capability restriction approach: **snapshot/restore globals per execution** (Option A). Before each bound execution whose policy drops globals, snapshot each named global's current value, set it to `nil`, run, then restore in a `defer`. Race-safe because `Execute` already holds the engine mutex; restore runs on every exit path (Lua error, timeout via context polling, normal return). This delivers the full SP3 scope in one milestone without the per-execution-LState refactor.

Rejected alternatives:
- **Defer module flags to SP3b** (Option B) - lower risk but leaves the documented "modules allow+deny" scope unmet this milestone.
- **Per-execution LState** (Option C) - the "real" sandbox, but a large VM-architecture refactor that breaks current shared-LState semantics (preloaded scripts, `SetGlobal` continuity). Out of scope.

## Goals

- Enforce `restrict_filesystem` + path allowlist (from `custom_rules`) against `io.*` and `system.remove`/`rename`.
- Enforce `restrict_network` against `network.*`.
- Enforce `enable_sandbox` as a locked-down preset composing fs+net restriction plus a baseline set of dropped globals.
- Enforce `allowed_modules` / `blocked_modules` and the `allow_*` capability flags against the Lua globals via snapshot/restore.
- Record a **violation** audit entry when a bound policy denies an fs/net operation at runtime (reusing SP2's `Enforcement.Breached()` + `recordPolicyViolations`).
- Preserve **default-open**: an unbound execution, and the open built-in default, run fully unrestricted; a bound policy only *adds* restrictions.

## Non-goals (deferred)

- **`max_memory_mb`** - gopher-lua v1.1.1 exposes no per-VM memory accounting/allocation hook (the Go runtime owns allocation; gopher-lua has no `Allocf`/quota primitive). Stays a validation warning. Confirmed deferred from SP2.
- **Wiring enforcement into the MCP `tools/call` path** (`CallRegisteredTool` uses `context.Background()` at `server.go:759`/`814`) - SP4.
- **Per-script policy binding** (only per-request via `policy_override` in v1).
- **Persisting runtime `SetPolicy`/`DeletePolicy`** (unchanged - overlay only).
- **Closing every base-lib escape hatch.** The sandbox baseline drops the known dangerous globals, but a sufficiently adversarial script may still reach runtime facilities we have not enumerated. SP3 raises the bar substantially; it is not a formal containment proof.

## Decisions

- **Capability caps ride the same context-carried `Enforcement` as SP2's counters.** `lua.Limits` (the static per-execution cap struct) gains capability fields. `io.*`/`network.*` callbacks read them from `L.Context()` exactly as `chargeFileOps` does. `pkg/lua` stays decoupled from `pkg/policy`; the gRPC layer maps `policy.Policy -> lua.Limits`.
- **Default-open is preserved by *derivation*, not by proto defaults.** Proto bools cannot distinguish "unset" from "false", and the open built-in default has every bool at zero. So the `allow_*` booleans are interpreted **only inside `enable_sandbox`** (where they *re-grant* a capability the sandbox baseline otherwise drops). Outside the sandbox, module restriction is expressed solely through the explicit `allowed_modules` / `blocked_modules` lists. This guarantees a stored policy that sets only, say, `max_file_operations` does not silently lose `debug` or `require`.
- **`enable_sandbox` is a preset, granular flags compose restrictively.** `enable_sandbox=true` is equivalent to `restrict_filesystem=true` + `restrict_network=true` + a baseline global-drop set. Granular flags (`restrict_filesystem`, `restrict_network`, module lists) combine with OR-restrictive semantics: the most restrictive applicable decision wins. `allow_*` under sandbox re-grant (`allow_debug=true` keeps `debug`).
- **Filesystem allowlist format:** `custom_rules["fs_allow"]` holds newline- and/or comma-separated path prefixes (globs via `filepath.Match` are not used in v1 - entries are directory/file prefixes). Paths are cleaned and made absolute (`filepath.Abs` + `filepath.Clean`); a target path is allowed iff it equals or is under (`filepath` prefix on cleaned absolute paths) some entry. Empty allowlist + `restrict_filesystem` = deny all fs operations.
- **Sandbox baseline drop set** (named constant, reviewable): `os`, `system`, `debug`, `require`, `package`, `dofile`, `loadfile`, `load`, `loadstring`. Rationale: `os`/`system` are shell/process escape hatches; `require`/`package`/`dofile`/`loadfile`/`load`/`loadstring` load arbitrary code; `debug` is an introspection hatch. Under sandbox, `allow_debug` / `allow_require` / `allow_package_loading` re-grant `debug` / `require` / `package` respectively.
- **Network gating source.** Effective network restriction = `restrict_network || enable_sandbox`. (`allow_network_access` is not used as a deny trigger outside the sandbox, for the same proto-zero / default-open reason; `restrict_network` is the gate. `allow_network_access` remains accepted and documented as advisory / reserved.)
- **Denials reuse the breach path.** An fs/net denial inside a callback sets `Enforcement.breached=true` with a descriptive reason, then `L.RaiseError(...)`. SP2's `recordPolicyViolations` audits it unchanged. Module drops are preventive and silent (a dropped global is simply absent; referencing it yields an ordinary Lua "nil" error, not a policy violation).
- **Snapshot/restore lives in the engine.** `Execute` / `CallFunction` / `CallFunctionTable` read the context-carried `Enforcement`; if its `Limits.DropGlobals` is non-empty, they snapshot (`L.GetGlobal`) + nil (`L.SetGlobal(name, LNil)`) before the run and restore in a `defer`. Keeps capability knowledge in `pkg/lua`; no new gRPC/engine coupling.

## Architecture overview

No proto change. Three edits, all extending SP2 machinery:

1. **`pkg/lua/enforce.go`** - extend `Limits` with capability fields and add check helpers:
   - `Limits` gains: `RestrictFS bool`; `FSAllow []string`; `RestrictNet bool`; `DropGlobals []string`.
   - `checkFS(L, path)` - read `Enforcement` from `L.Context()`; if `RestrictFS` and `path` is not under any `FSAllow` prefix (cleaned absolute), set breach+reason and `L.RaiseError`. No-op when no `Enforcement` or `RestrictFS` false (default-open).
   - `checkNet(L)` - read `Enforcement`; if `RestrictNet`, set breach+reason and `L.RaiseError`. Same no-op rules.
   - `applyDropGlobals(L, names) restore func` - snapshot each named global, nil it, return a restore closure. Called by the engine run methods.
2. **`pkg/lua/engine.go`** - the io/system fs callbacks call `checkFS(L, path)` after reading the path arg (and after `chargeFileOps`); the network callbacks call `checkNet(L)` after `chargeNetOps`. `Execute` / `CallFunction` / `CallFunctionTable` call `applyDropGlobals` around the run when the context-carried `Enforcement` has `DropGlobals`.
3. **`pkg/grpc/server_exec_policy.go`** - `deriveLimits(pol) lua.Limits` maps a resolved policy into capability caps (sandbox composition, module-drop derivation, fs-allowlist parse). `prepareExecCtx` calls it instead of building a counter-only `Limits`. `recordPolicyViolations` is unchanged (denials set `Breached()`). FS-allowlist parse is a small helper reading `pol.CustomRules["fs_allow"]`.

`pkg/policy/validate.go` is updated: the SP3 capability fields are now enforced (under a bound policy / sandbox), so their "not enforced until SP3" warnings are removed. The `max_memory_mb` warning and the `restrict_filesystem with no allowlist` advisory remain.

## What gets enforced (summary)

| Policy field | SP3 behavior |
|---|---|
| `enable_sandbox` | Enforced - preset: restrict fs + net + drop baseline globals (os/system/debug/require/package/dofile/loadfile/load/loadstring). |
| `restrict_filesystem` | Enforced - `io.*` and `system.remove`/`rename` denied unless target under `custom_rules["fs_allow"]` prefix. |
| `restrict_network` | Enforced - `network.*` denied. |
| `allowed_modules` / `blocked_modules` | Enforced - globals dropped per-execution via snapshot/restore. |
| `allow_debug` / `allow_require` / `allow_package_loading` | Enforced under `enable_sandbox` (re-grant). Outside sandbox: not interpreted (use `blocked_modules`). |
| `allow_network_access` | Advisory / reserved (see Decisions). Not a deny trigger outside sandbox. |
| `max_memory_mb` | Not enforced (no gopher-lua primitive) - stays a warning. |
| `max_execution_time` / `max_file_operations` / `max_network_connections` | Unchanged from SP2. |

## Testing strategy

- `pkg/lua/enforce_test.go` (extend): `checkFS` denies a path outside the allowlist and allows one inside; `checkNet` denies under `RestrictNet`; both are no-ops without an `Enforcement`; denials set `Breached()`+reason. `applyDropGlobals` nils a named global during a run and restores it after, including after a Lua error.
- `pkg/lua/engine_test.go` (extend): end-to-end - a `RestrictFS` enforcement makes `io.read` of a disallowed path error; a `RestrictNet` enforcement makes `network.dns_lookup` error; a `DropGlobals={"debug"}` enforcement makes `debug` nil during the run and present again afterward.
- `pkg/grpc/server_exec_policy_test.go` (extend, external `grpc_test`): `enable_sandbox` policy blocks `os.execute`-equivalent access (a dropped global is nil), blocks `network.*`, and blocks off-allowlist fs; `restrict_filesystem` with `custom_rules["fs_allow"]` allows the allowlisted path and denies others; `blocked_modules=["debug"]` drops `debug`; a denial produces a `violation` audit entry; default-open (no override) is unaffected (debug/network/fs all work); unknown `policy_override` still `InvalidArgument`.
- `pkg/policy/validate_test.go`: updated to reflect that capability/sandbox fields no longer warn; memory warning remains.
- All tests under `go test ./... -race`.

## Open items (resolved in the plan)

1. Exact module-name set for `allowed_modules` deny-rest (the "known modules" universe): `io`, `os`, `string`, `table`, `math`, `debug`, `coroutine`, `channel`, `package`, `system`, `network` (plus base-lib function names `require`/`dofile`/`loadfile`/`load`/`loadstring` handled via the sandbox baseline / `blocked_modules`).
2. Whether `restrict_filesystem` should also restrict reads (yes - the allowlist defines the accessible subtree; reads and writes both gated).
3. Whether `system.execute` (the shell hatch) is blocked under sandbox (yes - `system` is in the baseline drop set; `restrict_filesystem` alone does not block `system.execute`, documented as a known limitation since granular fs restriction is not a full sandbox).

## Acceptance criteria

- A policy with `enable_sandbox=true` drops the baseline globals (a script referencing `os`/`debug`/`require` sees nil), blocks `network.*`, and blocks off-allowlist fs - each denial audited as a `violation`.
- `restrict_filesystem` + `custom_rules["fs_allow"]` allows in-allowlist fs ops and denies off-allowlist ones.
- `blocked_modules` / `allowed_modules` drop the named globals for the bound execution only; subsequent unbound executions see them restored.
- Default-open behavior is preserved (unbound executions fully unrestricted).
- `validate.go` no longer warns for the now-enforced capability fields; `max_memory_mb` warning remains.
- `go build ./...`, `go vet ./...`, and `go test ./... -race` pass.
- `SECURITY.md` / `TODO.md` reflect the new enforcement scope.
