package grpc_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func TestExecuteSandboxBlocksNetworkAndDroppedGlobal(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	setExecTestPolicy(t, ctx, pc, "box", &pb.SecurityPolicy{Name: "box", Active: true, EnableSandbox: true})

	// network is blocked (denied before any subprocess runs).
	r1, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source: `network.dns_lookup("localhost")`, PolicyOverride: "box",
	})
	if err != nil {
		t.Fatalf("Execute net: %v", err)
	}
	if r1.Result.Status == pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatal("network should be blocked under sandbox")
	}

	// a baseline-dropped global (os) is nil for the sandboxed execution.
	r2, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source: `print(tostring(os))`, PolicyOverride: "box",
	})
	if err != nil {
		t.Fatalf("Execute os: %v", err)
	}
	if !strings.Contains(r2.Result.GetOutput(), "nil") {
		t.Fatalf("os should be nil under sandbox, got %q", r2.Result.GetOutput())
	}

	// the network denial produced a violation audit entry.
	log, err := pc.GetPolicyAuditLog(ctx, &pb.GetPolicyAuditLogRequest{Name: "box"})
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	var saw bool
	for _, e := range log.Entries {
		if e.Action == "violation" && e.Blocked {
			saw = true
		}
	}
	if !saw {
		t.Fatal("expected a violation audit entry under sandbox")
	}
}

func TestExecuteRestrictFilesystemAllowlist(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	dir := t.TempDir()
	inside := filepath.Join(dir, "ok.txt")
	if err := os.WriteFile(inside, []byte("ok"), 0644); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	setExecTestPolicy(t, ctx, pc, "fs", &pb.SecurityPolicy{
		Name: "fs", Active: true, RestrictFilesystem: true,
		CustomRules: map[string]string{"fs_allow": dir},
	})

	// Allowlisted read completes.
	r1, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source: fmt.Sprintf("print(io.read(%q))", inside), PolicyOverride: "fs",
	})
	if err != nil {
		t.Fatalf("Execute inside: %v", err)
	}
	if r1.Result.Status != pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED || !strings.Contains(r1.Result.GetOutput(), "ok") {
		t.Fatalf("allowlisted read should complete, got status=%s out=%q err=%q",
			r1.Result.Status, r1.Result.GetOutput(), r1.Result.GetError())
	}

	// Off-allowlist read denied.
	r2, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source: `print(io.read("/etc/hosts"))`, PolicyOverride: "fs",
	})
	if err != nil {
		t.Fatalf("Execute outside: %v", err)
	}
	if r2.Result.Status == pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatal("off-allowlist read should be denied")
	}
}

func TestExecuteBlockedModulesDropsDebug(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	setExecTestPolicy(t, ctx, pc, "nodbg", &pb.SecurityPolicy{
		Name: "nodbg", Active: true, BlockedModules: []string{"debug"},
	})
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source: `print(tostring(debug))`, PolicyOverride: "nodbg",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(resp.Result.GetOutput(), "nil") {
		t.Fatalf("debug should be nil under blocked_modules, got %q", resp.Result.GetOutput())
	}
}

func TestExecuteDefaultOpenKeepsAllModules(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	// No override -> open default: the escape-hatch globals are all present
	// (positive control for the sandbox/restrict drop).
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source: `print(tostring(os ~= nil and system ~= nil and debug ~= nil and require ~= nil and package ~= nil))`,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(resp.Result.GetOutput(), "true") {
		t.Fatalf("escape-hatch globals should be present under open default, got %q", resp.Result.GetOutput())
	}
}

func TestExecuteSandboxDropsEscapeHatches(t *testing.T) {
	// Every escape-hatch global must be nil under enable_sandbox. Table-driven
	// so a regression that drops only some fails loudly.
	escape := []string{"os", "system", "debug", "require", "package", "dofile", "loadfile", "load", "loadstring"}
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	setExecTestPolicy(t, ctx, pc, "sbx", &pb.SecurityPolicy{Name: "sbx", Active: true, EnableSandbox: true})
	for _, g := range escape {
		resp, err := ec.Execute(ctx, &pb.ExecuteRequest{
			Source:         fmt.Sprintf("print(tostring(%s == nil))", g),
			PolicyOverride: "sbx",
		})
		if err != nil {
			t.Fatalf("Execute %s: %v", g, err)
		}
		if !strings.Contains(resp.Result.GetOutput(), "true") {
			t.Errorf("enable_sandbox should drop %q, got %q", g, resp.Result.GetOutput())
		}
	}
}

func TestExecuteSandboxAllowDebugReGrants(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	setExecTestPolicy(t, ctx, pc, "dbg", &pb.SecurityPolicy{
		Name: "dbg", Active: true, EnableSandbox: true, AllowDebug: true,
	})
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source: `print(tostring(debug ~= nil))`, PolicyOverride: "dbg",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(resp.Result.GetOutput(), "true") {
		t.Fatalf("allow_debug should re-grant debug under sandbox, got %q", resp.Result.GetOutput())
	}
}

// TestExecuteRestrictFilesystemBlocksStdlibEscape guards Critical #2: under
// restrict_filesystem alone (no sandbox), the stdlib fs/process escape hatches
// (package.loaded.io, os.execute, load*, etc.) must be dropped so the fs
// allowlist is a real boundary, not theatre.
func TestExecuteRestrictFilesystemBlocksStdlibEscape(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	pc := pb.NewPolicyServiceClient(conn)
	dir := t.TempDir()
	setExecTestPolicy(t, ctx, pc, "fsonly", &pb.SecurityPolicy{
		Name: "fsonly", Active: true, RestrictFilesystem: true,
		CustomRules: map[string]string{"fs_allow": dir},
	})
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{
		Source: `print(tostring(package == nil and os == nil and require == nil and system == nil))`,
		PolicyOverride: "fsonly",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(resp.Result.GetOutput(), "true") {
		t.Fatalf("restrict_filesystem should drop package/os/require/system, got %q", resp.Result.GetOutput())
	}
}
