package grpc

import (
	"fmt"
	"time"

	"shodow/moonbunny/pkg/config"
	policystore "shodow/moonbunny/pkg/policy"
)

// configToPolicy converts a build-time config PolicyDef into a store Policy.
// An unparseable duration is an error (the caller skips the entry non-fatally).
func configToPolicy(d config.PolicyDef) (policystore.Policy, error) {
	p := policystore.Policy{
		Name: d.Name, Description: d.Description, Active: d.Active,
		MaxMemoryMB: d.MaxMemoryMB,
		AllowedModules: append([]string(nil), d.AllowedModules...),
		BlockedModules: append([]string(nil), d.BlockedModules...),
		MaxFileOperations: d.MaxFileOperations, MaxNetworkConnections: d.MaxNetworkConnections,
		AllowNetworkAccess: d.AllowNetworkAccess, AllowDebug: d.AllowDebug,
		AllowPackageLoading: d.AllowPackageLoading, AllowRequire: d.AllowRequire,
		EnableSandbox: d.EnableSandbox, RestrictFilesystem: d.RestrictFilesystem,
		RestrictNetwork: d.RestrictNetwork, CustomRules: d.CustomRules,
	}
	if d.MaxExecutionTime != "" {
		dur, err := time.ParseDuration(d.MaxExecutionTime)
		if err != nil {
			return p, fmt.Errorf("policy %q: invalid max_execution_time %q: %w", d.Name, d.MaxExecutionTime, err)
		}
		p.MaxExecutionTime = dur
	}
	return p, nil
}
