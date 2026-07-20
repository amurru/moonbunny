package grpc

import (
	"context"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"shodow/moonbunny/pkg/lua"
	policystore "shodow/moonbunny/pkg/policy"
	pb "shodow/moonbunny/proto"
)

// escapeHatchGlobals are dropped whenever ANY capability restriction is active
// (restrict_filesystem, restrict_network, or enable_sandbox). They are the
// stdlib surfaces that bypass Moonbunny's gated io/system/network callbacks:
// os (os.execute/os.remove), system (system.execute), package+require and the
// load*/dofile code-loaders (load code that reaches anything), debug
// (debug.getregistry recovers dropped modules), and package.loaded.io (the
// ungated stdlib io). Dropping them is what makes restrict_filesystem and
// restrict_network real boundaries rather than theatre. Under enable_sandbox,
// allow_debug / allow_require / allow_package_loading re-grant those three.
var escapeHatchGlobals = []string{
	"os", "system", "debug", "require", "package",
	"dofile", "loadfile", "load", "loadstring",
}

// knownModules is the universe used by allowed_modules deny-rest. When a
// policy sets a non-empty allowed_modules, every known module not in the set is
// dropped for the execution.
var knownModules = []string{
	"io", "os", "string", "table", "math", "debug",
	"coroutine", "channel", "package", "system", "network",
}

// deriveLimits maps a resolved policy into SP2 counters + SP3 capability caps.
// The open built-in default (all-zero) yields an unrestricted Limits - that is
// how default-open is preserved: capability fields are only interpreted on a
// bound policy, and the allow_* booleans only inside enable_sandbox.
func deriveLimits(pol policystore.Policy) lua.Limits {
	lim := lua.Limits{
		MaxFileOps:  pol.MaxFileOperations,
		MaxNetOps:   pol.MaxNetworkConnections,
		RestrictFS:  pol.RestrictFilesystem || pol.EnableSandbox,
		RestrictNet: pol.RestrictNetwork || pol.EnableSandbox,
		FSAllow:     parseFSAllow(pol.CustomRules),
	}

	drop := map[string]struct{}{}
	// Any capability restriction drops the stdlib escape hatches so filesystem
	// and network access is reachable only through Moonbunny's gated callbacks.
	// Without this, restrict_filesystem is bypassable via package.loaded.io /
	// os.execute / load*, and restrict_network via os.execute/system.execute.
	if lim.RestrictFS || lim.RestrictNet {
		for _, g := range escapeHatchGlobals {
			drop[g] = struct{}{}
		}
		// allow_* re-grant a capability only inside the sandbox preset (not for
		// granular restrict_filesystem/restrict_network, which must stay tight).
		if pol.EnableSandbox {
			if pol.AllowDebug {
				delete(drop, "debug")
			}
			if pol.AllowRequire {
				delete(drop, "require")
			}
			if pol.AllowPackageLoading {
				delete(drop, "package")
			}
		}
	}
	for _, m := range pol.BlockedModules {
		drop[m] = struct{}{}
	}
	if len(pol.AllowedModules) > 0 {
		allow := make(map[string]struct{}, len(pol.AllowedModules))
		for _, m := range pol.AllowedModules {
			allow[m] = struct{}{}
		}
		for _, m := range knownModules {
			if _, ok := allow[m]; !ok {
				drop[m] = struct{}{}
			}
		}
	}
	for g := range drop {
		lim.DropGlobals = append(lim.DropGlobals, g)
	}
	sort.Strings(lim.DropGlobals) // deterministic for stable audit/test output
	return lim
}

// parseFSAllow reads custom_rules["fs_allow"]: newline- and/or comma-separated
// path prefixes. Returns nil when absent or empty (deny-all when RestrictFS).
func parseFSAllow(rules map[string]string) []string {
	v, ok := rules["fs_allow"]
	if !ok || v == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(v, "\n") {
		for _, entry := range strings.Split(line, ",") {
			entry = strings.TrimSpace(entry)
			if entry != "" {
				out = append(out, entry)
			}
		}
	}
	return out
}

// resolvePolicy maps an ExecuteRequest's policy_override to an effective policy.
// An empty override resolves to the open built-in default. A non-empty name that
// is absent from the store is a hard error: moonbunny never silently falls back
// to open when a caller explicitly names an unknown policy.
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

// execTimeout returns the effective execution timeout: the min of the request's
// Options.Timeout and the policy's MaxExecutionTime, ignoring zero (unlimited)
// values. Zero means no timeout.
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
// enforcement (for post-run breach checks) and the policy (for audit
// attribution). Returns InvalidArgument if policy_override names an unknown
// policy; the returned cancel func is nil in that case.
func (s *Server) prepareExecCtx(req *pb.ExecuteRequest) (context.Context, context.CancelFunc, *lua.Enforcement, policystore.Policy, error) {
	pol, err := s.resolvePolicy(req)
	if err != nil {
		return nil, nil, nil, policystore.Policy{}, err
	}
	enf := lua.NewEnforcement(deriveLimits(pol))
	ctx, cancel := context.WithCancel(context.Background())
	if t := execTimeout(req, pol); t > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), t)
	}
	ctx = lua.WithEnforcement(ctx, enf)
	return ctx, cancel, enf, pol, nil
}

// recordPolicyViolations appends a violation audit entry when a bound policy
// was breached - either an operation counter was exceeded, or a policy-bound
// execution timed out. No-op for the open default (it has zero caps and no
// timeout).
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
