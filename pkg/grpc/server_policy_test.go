package grpc_test

import (
	"testing"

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
