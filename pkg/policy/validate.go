package policy

import "strings"

// Validate checks a policy. Non-empty errs means the caller must reject the
// policy; warnings are advisory.
//
// Enforcement scope: SP2 enforces max_execution_time and the file/network
// operation counters; SP3 enforces the capability/sandbox fields
// (enable_sandbox, restrict_filesystem + fs_allow allowlist, restrict_network,
// and the module lists) for policy_override-bound executions. Only
// max_memory_mb remains advisory - gopher-lua v1.1.1 has no memory primitive.
func Validate(p Policy) (errs []string, warnings []string) {
	if p.Name == "" {
		errs = append(errs, "policy name is required")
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

	// restrict_filesystem (or enable_sandbox, which implies it) without an
	// fs_allow allowlist denies every fs op - surface that as guidance so the
	// author does not configure a policy that silently blocks all filesystem
	// access.
	if p.RestrictFilesystem || p.EnableSandbox {
		if v, ok := p.CustomRules["fs_allow"]; !ok || strings.TrimSpace(v) == "" {
			warnings = append(warnings, "restrict_filesystem/enable_sandbox set with no fs_allow in custom_rules -> all filesystem operations denied")
		}
	}
	if p.MaxMemoryMB > 0 {
		warnings = append(warnings, "max_memory_mb accepted but not enforced (no gopher-lua memory primitive; deferred)")
	}
	return errs, warnings
}
