# PolicyService SP1 - Policy Management Plane

- **Date:** 2026-07-18
- **Sub-project:** SP1 of the PolicyService "full sandbox model" (4-sub-project decomposition)
- **Status:** Design approved; ready for implementation plan
- **Depends on:** existing gRPC server (`pkg/grpc`), config/MBXC (`pkg/config`), generated `PolicyService` proto stubs
- **Blocks:** SP2 (execution-limits enforcement), SP3 (capability sandbox), SP4 (binding/MCP/docs)

## Context

`PolicyService` is defined in `proto/moonbunny.proto` (5 RPCs, `SecurityPolicy`/`PolicySummary`/`PolicyAuditEntry` messages) and the Go stubs are generated, but the service is **intentionally not registered** (`pkg/grpc/server.go:4`). Today every Lua execution runs with full system access; moonbunny deliberately removed the Lua sandbox (TODO.md Phase 1b).

This spec covers the **first** of four sub-projects that together implement a full, opt-in sandbox model:

1. **SP1 (this spec)** - policy management plane: store + CRUD RPCs + MBXC config + audit skeleton. No enforcement.
2. SP2 - execution-limits enforcement (timeout, memory, counters, violation audit).
3. SP3 - capability sandbox (module allow/block, filesystem + network restrictions).
4. SP4 - binding (`policy_override`), MCP `tools/call`, SECURITY.md.

## Goals

- Register `PolicyService` and implement its 5 RPCs as working management endpoints.
- Provide a `PolicyStore` with MBXC-loaded read-only base policies and a non-persistent runtime overlay.
- Wire build-time base policies through the existing config/MBXC/xiaotu layer.
- Record management actions in an in-memory audit log.
- Ship as a coherent, tested increment with **no behavioral change to execution** (enforcement is deferred and documented).

## Non-goals (deferred to SP2+)

- Enforcing any policy field against a Lua execution.
- Touching `pkg/lua` (the engine) or `Execute`.
- Acting on `ExecuteRequest.policy_override`.
- Timeout, memory caps, operation counters.
- Module/filesystem/network restrictions.
- MCP `tools/call` policy application.
- Persisting runtime `SetPolicy`/`DeletePolicy` changes (by design - overlay only).

A policy created via SP1 is **managed and audited but not yet enforced**. This is documented in `SECURITY.md` and surfaced as a warning in `SetPolicy` responses.

## Decisions (from brainstorming)

- **Default posture: open (opt-in).** An execution with no policy bound stays full-access. A named policy, once enforcement lands, *adds* restrictions. SP1 does not enforce, but the data model and default policy reflect this.
- **Binding:** per-request via the existing `ExecuteRequest.policy_override` (a policy name). Per-script binding is a possible later addition, not v1. Binding resolution is SP2+; SP1 only stores/retrieves policies by name.
- **Persistence: MBXC defaults + overlay.** Base policies are defined at build time in the packed MBXC config (via xiaotu), loaded read-only at startup. Runtime `SetPolicy`/`DeletePolicy` mutate an in-memory overlay that does not persist across restarts.

## Architecture overview

New package `pkg/policy` owns policy state and resolution. The gRPC server in `pkg/grpc` holds a `*policy.Store`, implements the 5 `PolicyService` methods on `*Server` (mirroring how `ScriptService`/`ToolRegistryService` are methods on the same struct), and registers the service alongside the existing four. Config gains a `Policy` section; `NewServer` seeds the store from MBXC at startup. The engine is **untouched** in SP1.

Go-native types carry the logic; conversion to/from proto happens at the gRPC boundary via `ToProto()` methods, mirroring `storedTool.toProto()` (`pkg/grpc/server.go:119`).

## Package layout: `pkg/policy`

- `policy.go`
  - Go types `Policy`, `Summary`, `AuditEntry` mirroring `SecurityPolicy`, `PolicySummary`, `PolicyAuditEntry`.
  - `ToProto()` converters on `Policy`, `Summary`, `AuditEntry`.
  - Conversion helper `protoToPolicy(*pb.SecurityPolicy) Policy` for `SetPolicy` input.
- `store.go`
  - `Store` interface: `Get(name)`, `List(filter, activeOnly)`, `Set(p)`, `Delete(name)`, `Audit(entry)`, `AuditLog(name, since, limit)`, `SeedBase([]Policy)`.
  - `MemoryStore` implementation.
- `validate.go`
  - `Validate(p Policy) []string` returning warnings (non-blocking) plus a hard-error set for invalid input.
- `store_test.go`, `validate_test.go`

## Store semantics

Two tiers, both keyed by policy name:

- `base map[string]Policy` - loaded **read-only** from MBXC config at startup. Immutable after load. At seed time the store guarantees a built-in `"default"` policy exists: open / full-access (all limits zero, all booleans false meaning unrestricted). If config supplies a `"default"`, it overrides the built-in.
- `overlay map[string]Policy` - runtime mutations. Non-persistent.
- `tombstones map[string]struct{}` - runtime deletions. Non-persistent.

**Effective resolution** (`base` union `overlay`, overlay wins, tombstones remove):

- `Get(name)`:
  1. if `name` in `overlay` and not tombstoned -> overlay entry.
  2. else if `name` in `base` and not tombstoned -> base entry.
  3. else -> `NotFound`.
- `Set(p)`: validate; upsert `overlay[p.Name] = p`; clear any tombstone for `p.Name`; append audit entry (`action=set`).
- `Delete(name)`:
  1. if name not effective -> `NotFound`.
  2. if name present in `overlay` -> delete from `overlay`.
  3. add `tombstones[name]` (hides any base entry until restart; base is read-only and cannot be truly deleted at runtime).
  4. append audit entry (`action=delete`).
- `List(filter, activeOnly)`: merge base + overlay minus tombstones; `filter` = case-insensitive name substring (empty filter = all); `activeOnly` drops `active=false`. Returns `[]Summary` + `total_count`.

**Concurrency:** `sync.RWMutex` - `Get`/`List`/`AuditLog` read-lock; `Set`/`Delete`/`SeedBase` write-lock. Audit log has its own `sync.Mutex` so audit appends do not block policy reads.

## Config / MBXC integration

New config section in `pkg/config`, following the `Auth` / `MCP.MTLS` pattern:

```go
type Config struct {
    // ...existing fields...
    Policy *PolicyConfig `json:"policy,omitempty"`
}

type PolicyConfig struct {
    Policies []PolicyDef `json:"policies,omitempty"`
}

// PolicyDef mirrors the proto SecurityPolicy fields relevant at config time.
type PolicyDef struct {
    Name        string            `json:"name"`
    Description string            `json:"description,omitempty"`
    Active      bool              `json:"active,omitempty"`
    // Execution limits
    MaxExecutionTime string `json:"max_execution_time,omitempty"` // Go duration string, e.g. "30s"
    MaxMemoryMB      int64  `json:"max_memory_mb,omitempty"`
    // Module / resource / sandbox fields mirror proto SecurityPolicy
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

**Startup load** (`NewServer`, after config read): convert `cfg.Policy.Policies` to `[]policy.Policy`, call `store.SeedBase(...)`. Malformed entries (bad name, unparseable duration, etc.) are **skipped with a warning log**, not fatal - bad policy config must not stop the server. The store then ensures the built-in `"default"` exists.

**xiaotu support:** scalar dotted keys reuse the existing `config.SetKey`/`GetKey` path, so `xiaotu set policy.default.max_memory_mb 256` and `xiaotu get policy` work with no new code. **Open item (resolve in plan):** array fields (`allowed_modules`, `blocked_modules`) - `xiaotu set` takes a single string value and `SetKey` handles scalars. Options: (a) accept a JSON-array string for array fields in `SetKey`, or (b) document that arrays are set via `xiaotu configure` / direct JSON. Pick one in the implementation plan.

**MBXC packing** is unchanged in mechanism - `Policy` is just another config section serialized into the packed blob by the existing `WriteEmbeddedConfig` path.

## The 5 RPCs

Implemented as methods on `*Server` in `pkg/grpc/server.go`; service registered with `pb.RegisterPolicyServiceServer(g, s)` next to the existing four registrations (~line 303).

| RPC | Behavior |
|---|---|
| `GetPolicy(name)` | Resolve effective policy; `codes.NotFound` if absent/tombstoned. Return `SecurityPolicy`. |
| `ListPolicies(filter, active_only)` | Effective list (substring filter, active-only), with `total_count`; returns `[]PolicySummary`. |
| `SetPolicy(name, policy, dry_run)` | Validate. On `dry_run`: return warnings, do **not** store. Else upsert overlay + audit. Return `success`, `message`, `warnings`. |
| `DeletePolicy(name)` | `NotFound` if not effective; else tombstone/remove + audit. Return `success`, `message`. |
| `GetPolicyAuditLog(name, since, limit)` | Filter ring buffer by `name`, `since`, `limit` (default 100, hard cap 1000). Returns `[]PolicyAuditEntry`. |

`name` on the request is authoritative for `GetPolicy`/`SetPolicy`/`DeletePolicy`; the `policy.name` field inside `SetPolicyRequest.policy` must match it or be empty (mismatch -> validation error).

## Validation rules

`validate.go` returns hard errors (reject) and warnings (accept, surface to caller):

- **Hard errors:** empty `name`; `name` matches reserved `"default"` while request wants to create a *different* default (disallow shadowing the built-in unless explicitly renaming via overlay); `max_memory_mb < 0`; unparseable `max_execution_time`.
- **Warnings (non-blocking, because enforcement is deferred):** any sandbox/restriction field set true (`enable_sandbox`, `restrict_filesystem`, `restrict_network`, non-empty allow/block lists) -> warning "field accepted but not enforced until SP2/SP3"; `restrict_filesystem` with no path allowlist in `custom_rules` -> additional warning.

`dry_run` runs full validation and returns the warnings without storing.

## Audit log

In-memory ring buffer (bounded, ~1024 entries, oldest evicted). `AuditEntry` mirrors `PolicyAuditEntry`: `timestamp`, `action` (`set` | `delete`), `name` (stored in the proto's `script_name`-adjacent field - see open item), `user`, `message`, `blocked=false`.

`user` is pulled from the gRPC peer's mTLS certificate subject when available, else `"unknown"`. A small helper extracts the peer identity (reused later by SP2 violation entries).

**SP1 records management actions only** (Set/Delete). Violation entries are SP2.

## Testing strategy

- `pkg/policy/store_test.go`: effective resolution across base/overlay/tombstone; tombstone hides base until restart semantics (simulated by re-seeding base); built-in `default` seeding; `filter`/`activeOnly`; `NotFound` paths; `SeedBase` skips malformed; concurrent access under `-race`.
- `pkg/policy/validate_test.go`: hard-error vs warning classification; `dry_run` path.
- `pkg/grpc/server_policy_test.go`: each RPC happy path + error codes; `dry_run` does not persist; audit append on Set/Delete; audit retrieval with `name`/`since`/`limit`; assert `PolicyService` is registered.
- `pkg/config/*_test.go`: `Policy` section JSON round-trip; malformed entry skipped non-fatally.

All tests run under `go test ./... -race`.

## Open items to resolve in the implementation plan

1. xiaotu array-field input (JSON-array string in `SetKey` vs. document JSON-only) - see Config section.
2. `PolicyAuditEntry` field mapping: the proto has `script_name` but no generic `policy_name`/`name` field. Decision: populate `script_name` with the policy name for now (semantically odd) **or** carry the policy name in `message`. Recommend `message` (e.g. `"policy <name> set"`) and leave `script_name` empty, to avoid misusing the field - confirm in plan.
3. Whether `NewServer` constructs the store or receives it injected (prefer constructor injection for testability, with `NewServer` wiring the concrete `MemoryStore`).

## Acceptance criteria

- `pb.RegisterPolicyServiceServer` is called; all 5 RPCs return correct results and error codes.
- Base policies load from MBXC at startup; built-in `default` always exists.
- Runtime `Set`/`Delete` mutate the overlay only and do not persist across restarts.
- `dry_run` validates without storing.
- Management actions appear in `GetPolicyAuditLog`.
- `go build ./...`, `go vet ./pkg/...`, and `go test ./... -race` pass.
- No changes to `pkg/lua` or `Execute` behavior; `SECURITY.md` notes the not-yet-enforced status.
