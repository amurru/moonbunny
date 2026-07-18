package policy

// Validate checks a policy. Non-empty errs means the caller must reject the
// policy; warnings are advisory. Because SP1 does not enforce any field,
// restriction/sandbox fields are accepted but produce a warning noting they
// are not yet enforced (SP2/SP3).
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
