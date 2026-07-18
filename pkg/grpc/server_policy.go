package grpc

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"shodow/moonbunny/pkg/config"
	policystore "shodow/moonbunny/pkg/policy"
	pb "shodow/moonbunny/proto"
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

// peerUser returns the caller's identity from the mTLS client certificate when
// present, otherwise "unknown". Used to attribute audit entries.
func peerUser(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok || p.AuthInfo == nil {
		return "unknown"
	}
	ti, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(ti.State.PeerCertificates) == 0 {
		return "unknown"
	}
	return ti.State.PeerCertificates[0].Subject.String()
}

// GetPolicy returns the effective policy (overlay, then base), or NotFound.
func (s *Server) GetPolicy(ctx context.Context, req *pb.GetPolicyRequest) (*pb.GetPolicyResponse, error) {
	p, ok := s.policy.Get(req.GetName())
	if !ok {
		return nil, status.Errorf(codes.NotFound, "policy %q not found", req.GetName())
	}
	return &pb.GetPolicyResponse{Policy: p.ToProto()}, nil
}

// ListPolicies returns effective policies matching the (name substring) filter,
// optionally restricted to active policies.
func (s *Server) ListPolicies(ctx context.Context, req *pb.ListPoliciesRequest) (*pb.ListPoliciesResponse, error) {
	pols, total := s.policy.List(req.GetFilter(), req.GetActiveOnly())
	out := make([]*pb.PolicySummary, 0, len(pols))
	for _, p := range pols {
		out = append(out, p.SummaryProto())
	}
	return &pb.ListPoliciesResponse{Policies: out, TotalCount: int32(total)}, nil
}
