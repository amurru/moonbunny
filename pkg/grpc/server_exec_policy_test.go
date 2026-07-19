package grpc_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	pb "shodow/moonbunny/proto"
)

func setExecTestPolicy(t *testing.T, ctx context.Context, pc pb.PolicyServiceClient, name string, p *pb.SecurityPolicy) {
	t.Helper()
	if _, err := pc.SetPolicy(ctx, &pb.SetPolicyRequest{Name: name, Policy: p}); err != nil {
		t.Fatalf("SetPolicy(%s): %v", name, err)
	}
}

func TestExecuteUnknownPolicyOverrideRejected(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	_, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: "print('hi')", PolicyOverride: "nope"})
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument, got %v", err)
	}
}

func TestExecuteFileOpsPolicyBreachesAndAudits(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	setExecTestPolicy(t, ctx, pc, "tight", &pb.SecurityPolicy{Name: "tight", Active: true, MaxFileOperations: 2})

	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source:         `for i=1,10 do io.exists("/") end`,
		PolicyOverride: "tight",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Result.Status == pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatal("expected non-completed status under breached policy")
	}

	log, err := pc.GetPolicyAuditLog(ctx, &pb.GetPolicyAuditLogRequest{Name: "tight"})
	if err != nil {
		t.Fatalf("audit log: %v", err)
	}
	var violations int
	for _, e := range log.Entries {
		if e.Action == "violation" && e.Blocked {
			violations++
		}
	}
	if violations == 0 {
		t.Fatal("expected a violation audit entry")
	}
}

func TestExecuteTimeoutPolicyInterruptsCPULoop(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	setExecTestPolicy(t, ctx, pc, "quick", &pb.SecurityPolicy{
		Name: "quick", Active: true, MaxExecutionTime: durationpb.New(200 * time.Millisecond),
	})

	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source:         `while true do end`,
		PolicyOverride: "quick",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Result.Status != pb.ExecutionStatus_EXECUTION_STATUS_TIMEOUT {
		t.Fatalf("expected TIMEOUT, got %s (err=%q)", resp.Result.Status, resp.Result.GetError())
	}
}

func TestExecuteDefaultOpenUnrestricted(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `for i=1,1000 do io.exists("/") end`})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Result.Status != pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatalf("expected completed under open default, got %s: %s", resp.Result.Status, resp.Result.GetError())
	}
}
