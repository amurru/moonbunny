package grpc_test

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"

	"shodow/moonbunny/pkg/config"
	grpcserver "shodow/moonbunny/pkg/grpc"
	pb "shodow/moonbunny/proto"
)

const bufSize = 1024 * 1024

// newTestClient brings up a real gRPC server over an in-memory bufconn and
// returns a connected client. The gRPC transport (serialization, status codes)
// is exercised end to end.
func newTestClient(t *testing.T) (context.Context, *grpc.ClientConn) {
	t.Helper()

	srv, err := grpcserver.NewServer(config.DefaultConfig())
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() }) // closes the embedded Lua engine

	ln := bufconn.Listen(bufSize)
	g, err := srv.NewGRPCServer()
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}
	go func() { _ = g.Serve(ln) }()
	t.Cleanup(g.GracefulStop)

	dialer := func(_ context.Context, _ string) (net.Conn, error) { return ln.Dial() }
	// The passthrough scheme bypasses DNS and hands "bufnet" straight to the
	// context dialer above.
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(dialer),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	return context.Background(), conn
}

func TestExecuteInlineSource(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	resp, err := c.Execute(ctx, &pb.ExecuteRequest{Source: `print("hello from lua")`})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Result.Status != pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatalf("status = %v", resp.Result.Status)
	}
	if resp.Result.Output != "hello from lua\n" {
		t.Fatalf("output = %q", resp.Result.Output)
	}
}

func TestExecuteSyntaxErrorReportsFailed(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	resp, err := c.Execute(ctx, &pb.ExecuteRequest{Source: `print("broken`})
	if err != nil {
		t.Fatalf("Execute RPC itself should not error: %v", err)
	}
	if resp.Result.Status != pb.ExecutionStatus_EXECUTION_STATUS_FAILED {
		t.Fatalf("expected FAILED, got %v", resp.Result.Status)
	}
	if resp.Result.Error == "" {
		t.Fatal("expected non-empty error message")
	}
}

func TestLoadThenCallFunction(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	ec := pb.NewExecutionServiceClient(conn)

	src := `function add(a, b) return tostring(tonumber(a) + tonumber(b)) end`
	load, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "math", Source: src})
	if err != nil {
		t.Fatalf("LoadScript: %v", err)
	}
	if !load.Success {
		t.Fatalf("LoadScript failed: %s", load.Message)
	}

	// ListScripts should now report it.
	list, err := sc.ListScripts(ctx, &pb.ListScriptsRequest{})
	if err != nil {
		t.Fatalf("ListScripts: %v", err)
	}
	if list.TotalCount != 1 || list.Scripts[0].Name != "math" {
		t.Fatalf("unexpected list: %+v", list)
	}

	exec, err := ec.Execute(ctx, &pb.ExecuteRequest{ScriptName: "math", FunctionName: "add", Args: []string{"2", "3"}})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if exec.Result.Output != "5" {
		t.Fatalf("output = %q", exec.Result.Output)
	}
}

func TestGetScriptInfoNotFound(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewScriptServiceClient(conn)
	if _, err := c.GetScriptInfo(ctx, &pb.GetScriptInfoRequest{Name: "missing"}); err == nil {
		t.Fatal("expected NotFound error")
	}
}

func TestValidateScript(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewScriptServiceClient(conn)

	v, err := c.ValidateScript(ctx, &pb.ValidateScriptRequest{Source: `print("ok")`})
	if err != nil {
		t.Fatalf("ValidateScript: %v", err)
	}
	if !v.Valid {
		t.Fatal("expected valid")
	}

	v2, err := c.ValidateScript(ctx, &pb.ValidateScriptRequest{Source: `function x(`})
	if err != nil {
		t.Fatalf("ValidateScript: %v", err)
	}
	if v2.Valid {
		t.Fatal("expected invalid")
	}
}

func TestCancelExecutionUnknown(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	resp, err := c.CancelExecution(ctx, &pb.CancelExecutionRequest{ExecutionId: "exec-nonexistent"})
	if err != nil {
		t.Fatalf("CancelExecution: %v", err)
	}
	if resp.Success {
		t.Fatal("expected success=false for unknown execution")
	}
}

func TestForceCancelUnknownExecution(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	resp, err := c.CancelExecution(ctx, &pb.CancelExecutionRequest{
		ExecutionId: "exec-nonexistent",
		Force:       true,
	})
	if err != nil {
		t.Fatalf("CancelExecution: %v", err)
	}
	if resp.Success {
		t.Fatal("expected success=false for unknown execution")
	}
}

func TestExecuteAndCancelThenReexecute(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)

	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `print("first")`})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Result.Output != "first\n" {
		t.Fatalf("output = %q", resp.Result.Output)
	}

	cancelResp, err := ec.CancelExecution(ctx, &pb.CancelExecutionRequest{
		ExecutionId: resp.ExecutionId,
	})
	if err != nil {
		t.Fatalf("CancelExecution: %v", err)
	}
	if cancelResp.Success {
		t.Fatal("expected success=false for completed execution")
	}

	resp2, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `print("second")`})
	if err != nil {
		t.Fatalf("Execute after cancel: %v", err)
	}
	if resp2.Result.Output != "second\n" {
		t.Fatalf("output = %q", resp2.Result.Output)
	}
}

func TestCancelAlreadyCompleted(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)

	// Run a quick script that will complete immediately
	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `print("done")`})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// Try to cancel the already-completed execution
	cancelResp, err := ec.CancelExecution(ctx, &pb.CancelExecutionRequest{
		ExecutionId: resp.ExecutionId,
	})
	if err != nil {
		t.Fatalf("CancelExecution: %v", err)
	}
	if cancelResp.Success {
		t.Fatal("expected success=false for completed execution")
	}
}

func TestGetExecutionStatusCompleted(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)

	resp, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `print("hello")`})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	statusResp, err := ec.GetExecutionStatus(ctx, &pb.GetExecutionStatusRequest{
		ExecutionId: resp.ExecutionId,
	})
	if err != nil {
		t.Fatalf("GetExecutionStatus: %v", err)
	}
	if statusResp.Status != pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatalf("expected COMPLETED, got %v", statusResp.Status)
	}
}

func TestGetExecutionStatusNotFound(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	_, err := c.GetExecutionStatus(ctx, &pb.GetExecutionStatusRequest{
		ExecutionId: "exec-nonexistent",
	})
	if err == nil {
		t.Fatal("expected error for unknown execution")
	}
}

func TestStatusHealthAndVersion(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewStatusServiceClient(conn)

	h, err := c.GetHealth(ctx, &pb.HealthRequest{})
	if err != nil {
		t.Fatalf("GetHealth: %v", err)
	}
	if h.Status != pb.HealthStatus_HEALTH_STATUS_SERVING {
		t.Fatalf("health = %v", h.Status)
	}

	v, err := c.GetVersion(ctx, &emptypb.Empty{})
	if err != nil {
		t.Fatalf("GetVersion: %v", err)
	}
	if v.Version == "" || v.GoVersion == "" {
		t.Fatalf("missing version info: %+v", v)
	}
}

func TestExecuteTimeout(t *testing.T) {
	_, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)

	execDone := make(chan struct{})
	var execResp *pb.ExecuteResponse
	go func() {
		defer close(execDone)
		resp, err := ec.Execute(context.Background(), &pb.ExecuteRequest{
			Source: `system.execute("sleep 10")`,
			Options: &pb.ExecutionOptions{
				Timeout: durationpb.New(50 * time.Millisecond),
			},
		})
		if err == nil {
			execResp = resp
		}
	}()

	<-execDone

	if execResp == nil {
		t.Fatal("expected response")
	}
	if execResp.Result.Status != pb.ExecutionStatus_EXECUTION_STATUS_TIMEOUT {
		t.Fatalf("expected TIMEOUT, got %v", execResp.Result.Status)
	}
	if execResp.Result.Error != "execution timed out" {
		t.Fatalf("expected timeout error message, got %q", execResp.Result.Error)
	}
}
