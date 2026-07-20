package grpc_test

import (
	"testing"

	"shodow/moonbunny/pkg/config"
	pb "shodow/moonbunny/proto"
)

func TestPolicyServiceRegisteredAndDefaultSeeded(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)

	// built-in default must exist with no config supplied
	got, err := pc.GetPolicy(ctx, &pb.GetPolicyRequest{Name: "default"})
	if err != nil {
		t.Fatalf("GetPolicy(default): %v", err)
	}
	if got.Policy.GetName() != "default" {
		t.Fatalf("expected default, got %v", got.Policy)
	}

	list, err := pc.ListPolicies(ctx, &pb.ListPoliciesRequest{})
	if err != nil {
		t.Fatalf("ListPolicies: %v", err)
	}
	if list.TotalCount < 1 {
		t.Fatalf("expected at least default in list: %+v", list)
	}
}

func TestGetPolicyNotFound(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	if _, err := pc.GetPolicy(ctx, &pb.GetPolicyRequest{Name: "nope"}); err == nil {
		t.Fatal("expected NotFound error")
	}
}

func TestListPoliciesFilterAndActiveOnly(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	if _, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{Name: "alpha", Policy: &pb.SecurityPolicy{Name: "alpha", Active: true}}); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	list, err := pc.ListPolicies(ctx, &pb.ListPoliciesRequest{Filter: "alp"})
	if err != nil {
		t.Fatalf("ListPolicies: %v", err)
	}
	if list.TotalCount != 1 || list.Policies[0].GetName() != "alpha" {
		t.Fatalf("filter wrong: %+v", list)
	}
}

func TestSetPolicyDryRunDoesNotPersist(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	res, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{
		Name:   "dry",
		DryRun: true,
		// max_memory_mb is the one field still advisory in SP3, so dry_run
		// surfaces a warning (capability/sandbox fields no longer warn).
		Policy: &pb.SecurityPolicy{Name: "dry", MaxMemoryMb: 8},
	})
	if err != nil {
		t.Fatalf("SetPolicy dry_run: %v", err)
	}
	if !res.Success || len(res.Warnings) == 0 {
		t.Fatalf("expected success + warnings, got %+v", res)
	}
	if _, err := pc.GetPolicy(ctx, &pb.GetPolicyRequest{Name: "dry"}); err == nil {
		t.Fatal("dry_run must not persist")
	}
}

func TestSetPolicyRejectsInvalid(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	if _, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{Name: "", Policy: &pb.SecurityPolicy{}}); err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestSetPolicyRejectsShadowingDefault(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	if _, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{Name: "default", Policy: &pb.SecurityPolicy{Name: "default"}}); err == nil {
		t.Fatal("expected error shadowing built-in default name")
	}
}

func TestDeletePolicyBaseTombstonesUntilRestart(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Policy = &config.PolicyConfig{Policies: []config.PolicyDef{{Name: "basep", Active: true}}}
	ctx, conn := newTestClientWithConfig(t, cfg)
	pc := pb.NewPolicyServiceClient(conn)
	if _, err := pc.DeletePolicy(ctx, &pb.DeletePolicyRequest{Name: "basep"}); err != nil {
		t.Fatalf("DeletePolicy: %v", err)
	}
	if _, err := pc.GetPolicy(ctx, &pb.GetPolicyRequest{Name: "basep"}); err == nil {
		t.Fatal("base policy should be hidden by tombstone")
	}
}

func TestGetPolicyAuditLog(t *testing.T) {
	ctx, conn := newTestClient(t)
	pc := pb.NewPolicyServiceClient(conn)
	if _, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{Name: "x", Policy: &pb.SecurityPolicy{Name: "x", Active: true}}); err != nil {
		t.Fatalf("SetPolicy: %v", err)
	}
	if _, err := pc.DeletePolicy(ctx, &pb.DeletePolicyRequest{Name: "x"}); err != nil {
		t.Fatalf("DeletePolicy: %v", err)
	}

	all, err := pc.GetPolicyAuditLog(ctx, &pb.GetPolicyAuditLogRequest{Limit: 0})
	if err != nil {
		t.Fatalf("GetPolicyAuditLog: %v", err)
	}
	if len(all.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(all.Entries))
	}
	// insecure test transport -> peerUser returns "unknown"
	for _, e := range all.Entries {
		if e.GetUser() != "unknown" {
			t.Fatalf("expected user unknown, got %q", e.GetUser())
		}
	}

	filtered, err := pc.GetPolicyAuditLog(ctx, &pb.GetPolicyAuditLogRequest{Name: "x"})
	if err != nil {
		t.Fatalf("GetPolicyAuditLog filter: %v", err)
	}
	if len(filtered.Entries) != 2 {
		t.Fatalf("name filter wrong: %d", len(filtered.Entries))
	}
}
