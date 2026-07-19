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
