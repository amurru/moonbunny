package lua

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	lua "github.com/yuin/gopher-lua"
)

// Limits are the static per-execution caps derived from a security policy. A
// zero value means unlimited/unrestricted (default-open). pkg/lua owns this
// type to keep the engine decoupled from pkg/policy; the gRPC layer maps
// policy.Policy -> Limits.
type Limits struct {
	// SP2 quantitative counters (0 = unlimited).
	MaxFileOps int32
	MaxNetOps  int32

	// SP3 capability caps. Zero values = unrestricted (default-open).
	// RestrictFS gates io.* and system fs callbacks; when set, a target path
	// (cleaned + absolutized) must equal or sit under an FSAllow prefix, else
	// the op is denied. Empty FSAllow + RestrictFS = deny all fs ops.
	RestrictFS  bool
	FSAllow     []string
	RestrictNet bool
	// DropGlobals are global names nil'd for the duration of one execution via
	// snapshot/restore (module tables and base-lib function names alike).
	DropGlobals []string
}

// Enforcement carries the live per-execution counters and breach state. It is
// attached to the execution context and read inside the wrapped Lua callbacks
// via L.Context(). The engine uses a single shared LState (no per-execution
// object), so this struct is the per-execution channel: state is mutated only
// within one serialized run (under the engine mutex) and read by the caller
// after that run completes.
type Enforcement struct {
	limits   Limits
	fileOps  int32
	netOps   int32
	breached bool
	reason   string
}

// NewEnforcement returns an Enforcement tracking the given limits.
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

// EnforcementFromContext returns the attached Enforcement, or nil when absent
// (e.g. the MCP tools/call path or unit tests). Charging is a no-op in that
// case, so behavior stays unrestricted.
func EnforcementFromContext(ctx context.Context) *Enforcement {
	if e, ok := ctx.Value(enforcementCtxKey{}).(*Enforcement); ok {
		return e
	}
	return nil
}

// Breached reports whether a limit was exceeded during this execution.
func (e *Enforcement) Breached() bool { return e != nil && e.breached }

// Reason returns the breach description (empty if not breached).
func (e *Enforcement) Reason() string {
	if e == nil {
		return ""
	}
	return e.reason
}

// chargeFileOps increments the file-operation counter and raises a Lua error
// when the cap is exceeded. It is a no-op when no Enforcement is attached to
// the context or when MaxFileOps is zero (unlimited).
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

// chargeNetOps increments the network-operation counter and raises a Lua error
// when the cap is exceeded. Same no-op rules as chargeFileOps.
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

// dropGlobals returns the per-execution global-drop list, or nil. Used by the
// engine run methods to apply snapshot/restore. Keeps Enforcement.limits
// encapsulated within pkg/lua.
func (e *Enforcement) dropGlobals() []string {
	if e == nil {
		return nil
	}
	return e.limits.DropGlobals
}

// checkFS enforces the filesystem allowlist. No-op when no Enforcement is
// attached to the context or RestrictFS is false (default-open). When
// RestrictFS, path (cleaned, absolutized, and symlink-resolved) must equal or
// sit under an FSAllow prefix (also resolved); otherwise the execution is
// marked breached and a Lua error is raised (which recordPolicyViolations
// audits as a violation). Symlink resolution on both sides closes the
// planted-slink-inside-the-allowlist bypass.
func checkFS(L *lua.LState, path string) {
	ctx := L.Context()
	if ctx == nil {
		return
	}
	e := EnforcementFromContext(ctx)
	if e == nil || !e.limits.RestrictFS {
		return
	}
	abs := resolveFSPath(path)
	for _, prefix := range e.limits.FSAllow {
		p := resolveFSPath(prefix)
		if abs == p || strings.HasPrefix(abs, p+string(filepath.Separator)) {
			return
		}
	}
	e.breached = true
	e.reason = fmt.Sprintf("policy violation: filesystem access denied: %s", path)
	L.RaiseError("%s", e.reason)
}

// resolveFSPath returns the cleaned, absolute, symlink-resolved form of p. If
// the path does not yet exist (EvalSymlinks fails), it falls back to the
// cleaned absolute form: a non-existent path cannot currently be a symlink
// target, and the prefix compare still constrains it lexically. Both sides of
// the allowlist compare are resolved so a symlink planted inside an allowed
// directory cannot redirect access outside it.
func resolveFSPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	abs = filepath.Clean(abs)
	if real, rerr := filepath.EvalSymlinks(abs); rerr == nil {
		return filepath.Clean(real)
	}
	return abs
}

// checkNet enforces the network block. No-op when no Enforcement is attached
// or RestrictNet is false. When RestrictNet, breach + RaiseError.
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
// restore closure the caller MUST defer. Empty names yields a no-op closure.
// Must be called under the engine lock (the shared LState is serialized by it).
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
