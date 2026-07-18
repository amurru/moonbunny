// Package policy owns moonbunny's security-policy data model and store.
// The store is consumed by the gRPC PolicyService; it holds build-time base
// policies (loaded read-only from MBXC) plus a non-persistent runtime overlay.
// SP1 implements management only: no field is enforced against execution yet.
package policy

import (
	"time"

	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "shodow/moonbunny/proto"
)

// Policy is the Go-native mirror of proto SecurityPolicy.
type Policy struct {
	Name        string
	Description string
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time

	// Execution limits.
	MaxExecutionTime time.Duration
	MaxMemoryMB      int64

	// Module restrictions.
	AllowedModules []string
	BlockedModules []string

	// Resource limits.
	MaxFileOperations     int32
	MaxNetworkConnections int32
	AllowNetworkAccess    bool

	// Security settings.
	AllowDebug          bool
	AllowPackageLoading bool
	AllowRequire        bool

	// Sandbox settings.
	EnableSandbox      bool
	RestrictFilesystem bool
	RestrictNetwork    bool

	// Custom rules.
	CustomRules map[string]string
}

// BuiltinDefault returns the always-present open/full-access policy.
func BuiltinDefault() Policy {
	now := time.Now()
	return Policy{Name: "default", Description: "built-in open policy (full access)", Active: true, CreatedAt: now, UpdatedAt: now}
}

func (p Policy) ToProto() *pb.SecurityPolicy {
	out := &pb.SecurityPolicy{
		Name: p.Name, Description: p.Description, Active: p.Active,
		MaxMemoryMb: p.MaxMemoryMB,
		AllowedModules: append([]string(nil), p.AllowedModules...),
		BlockedModules: append([]string(nil), p.BlockedModules...),
		MaxFileOperations: p.MaxFileOperations, MaxNetworkConnections: p.MaxNetworkConnections,
		AllowNetworkAccess: p.AllowNetworkAccess, AllowDebug: p.AllowDebug,
		AllowPackageLoading: p.AllowPackageLoading, AllowRequire: p.AllowRequire,
		EnableSandbox: p.EnableSandbox, RestrictFilesystem: p.RestrictFilesystem,
		RestrictNetwork: p.RestrictNetwork,
	}
	if !p.CreatedAt.IsZero() {
		out.CreatedAt = timestamppb.New(p.CreatedAt)
	}
	if !p.UpdatedAt.IsZero() {
		out.UpdatedAt = timestamppb.New(p.UpdatedAt)
	}
	if p.MaxExecutionTime > 0 {
		out.MaxExecutionTime = durationpb.New(p.MaxExecutionTime)
	}
	if len(p.CustomRules) > 0 {
		out.CustomRules = make(map[string]string, len(p.CustomRules))
		for k, v := range p.CustomRules {
			out.CustomRules[k] = v
		}
	}
	return out
}

// SummaryProto returns the list-view summary of this policy.
func (p Policy) SummaryProto() *pb.PolicySummary {
	s := &pb.PolicySummary{Name: p.Name, Description: p.Description, Active: p.Active}
	if !p.UpdatedAt.IsZero() {
		s.UpdatedAt = timestamppb.New(p.UpdatedAt)
	}
	return s
}

// PolicyFromProto converts a wire SecurityPolicy into the Go-native type.
func PolicyFromProto(in *pb.SecurityPolicy) Policy {
	if in == nil {
		return Policy{}
	}
	p := Policy{
		Name: in.GetName(), Description: in.GetDescription(), Active: in.GetActive(),
		MaxMemoryMB: in.GetMaxMemoryMb(),
		AllowedModules: append([]string(nil), in.GetAllowedModules()...),
		BlockedModules: append([]string(nil), in.GetBlockedModules()...),
		MaxFileOperations: in.GetMaxFileOperations(), MaxNetworkConnections: in.GetMaxNetworkConnections(),
		AllowNetworkAccess: in.GetAllowNetworkAccess(), AllowDebug: in.GetAllowDebug(),
		AllowPackageLoading: in.GetAllowPackageLoading(), AllowRequire: in.GetAllowRequire(),
		EnableSandbox: in.GetEnableSandbox(), RestrictFilesystem: in.GetRestrictFilesystem(),
		RestrictNetwork: in.GetRestrictNetwork(),
	}
	if in.CreatedAt != nil {
		p.CreatedAt = in.CreatedAt.AsTime()
	}
	if in.UpdatedAt != nil {
		p.UpdatedAt = in.UpdatedAt.AsTime()
	}
	if in.MaxExecutionTime != nil {
		p.MaxExecutionTime = in.MaxExecutionTime.AsDuration()
	}
	if len(in.CustomRules) > 0 {
		p.CustomRules = make(map[string]string, len(in.CustomRules))
		for k, v := range in.CustomRules {
			p.CustomRules[k] = v
		}
	}
	return p
}

// AuditEntry is the Go-native mirror of proto PolicyAuditEntry.
type AuditEntry struct {
	Timestamp time.Time
	Action    string // "set" | "delete"
	Name      string // policy name the action targeted
	User      string
	Message   string
	Blocked   bool
}

func (a AuditEntry) ToProto() *pb.PolicyAuditEntry {
	out := &pb.PolicyAuditEntry{
		Timestamp: timestamppb.New(a.Timestamp), Action: a.Action,
		Message: a.Message, Blocked: a.Blocked, User: a.User,
	}
	// proto PolicyAuditEntry has no dedicated policy-name field; carry the
	// targeted name in Message so the entry is self-describing (see spec open
	// item #2). script_name is left empty.
	return out
}
