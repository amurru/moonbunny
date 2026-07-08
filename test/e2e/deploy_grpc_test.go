//go:build e2e

package e2e

import (
	"context"
	"io"
	"testing"

	"google.golang.org/protobuf/types/known/emptypb"

	pb "shodow/moonbunny/proto"
)

func TestDeployBootFromEmbeddedConfig(t *testing.T) {
	requireReady(t)
	conn := dialTrusted(t)
	sc := pb.NewStatusServiceClient(conn)

	h, err := sc.GetHealth(context.Background(), &pb.HealthRequest{})
	if err != nil {
		t.Fatalf("GetHealth: %v", err)
	}
	if h.Status != pb.HealthStatus_HEALTH_STATUS_SERVING {
		t.Fatalf("health = %v", h.Status)
	}
	v, err := sc.GetVersion(context.Background(), &emptypb.Empty{})
	if err != nil {
		t.Fatalf("GetVersion: %v", err)
	}
	if v.Version == "" {
		t.Fatal("empty version")
	}
}

func TestScriptLifecycle(t *testing.T) {
	requireReady(t)
	ctx := context.Background()
	conn := dialTrusted(t)
	sc := pb.NewScriptServiceClient(conn)

	src := `function add(a, b) return tostring(tonumber(a) + tonumber(b)) end`
	load, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "math", Source: src})
	if err != nil || !load.Success {
		t.Fatalf("LoadScript: %v %+v", err, load)
	}
	t.Cleanup(func() {
		_, _ = sc.UnloadScript(context.Background(), &pb.UnloadScriptRequest{Name: "math"})
	})
	list, err := sc.ListScripts(ctx, &pb.ListScriptsRequest{})
	if err != nil {
		t.Fatalf("ListScripts: %v", err)
	}
	if list.TotalCount != 1 || list.Scripts[0].Name != "math" {
		t.Fatalf("unexpected list: %+v", list)
	}
	if _, err := sc.GetScriptInfo(ctx, &pb.GetScriptInfoRequest{Name: "math"}); err != nil {
		t.Fatalf("GetScriptInfo: %v", err)
	}
	if _, err := sc.ReloadScript(ctx, &pb.ReloadScriptRequest{Name: "math"}); err != nil {
		t.Fatalf("ReloadScript: %v", err)
	}
	v, err := sc.ValidateScript(ctx, &pb.ValidateScriptRequest{Source: `print("ok")`})
	if err != nil || !v.Valid {
		t.Fatalf("ValidateScript: %v %+v", err, v)
	}
}

func TestExecutionInlineAndFunction(t *testing.T) {
	requireReady(t)
	ctx := context.Background()
	conn := dialTrusted(t)
	sc := pb.NewScriptServiceClient(conn)
	ec := pb.NewExecutionServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name: "addtool", Source: `function add(a, b) return tostring(tonumber(a) + tonumber(b)) end`,
	}); err != nil {
		t.Fatalf("LoadScript: %v", err)
	}
	t.Cleanup(func() {
		_, _ = sc.UnloadScript(context.Background(), &pb.UnloadScriptRequest{Name: "addtool"})
	})

	r1, err := ec.Execute(ctx, &pb.ExecuteRequest{Source: `print("hello from lua")`})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if r1.Result.Output != "hello from lua\n" {
		t.Fatalf("inline output = %q", r1.Result.Output)
	}

	r2, err := ec.Execute(ctx, &pb.ExecuteRequest{ScriptName: "addtool", FunctionName: "add", Args: []string{"2", "3"}})
	if err != nil {
		t.Fatalf("Execute fn: %v", err)
	}
	if r2.Result.Output != "5" {
		t.Fatalf("fn output = %q", r2.Result.Output)
	}
}

func TestExecutionBatch(t *testing.T) {
	requireReady(t)
	ctx := context.Background()
	ec := pb.NewExecutionServiceClient(dialTrusted(t))

	resp, err := ec.ExecuteBatch(ctx, &pb.ExecuteBatchRequest{Requests: []*pb.ExecuteRequest{
		{Source: `print("ok")`},
		{Source: `print("broken`}, // syntax error -> failed
		{Source: `print("ok2")`},
	}})
	if err != nil {
		t.Fatalf("ExecuteBatch: %v", err)
	}
	if resp.Successful != 2 || resp.Failed != 1 {
		t.Fatalf("expected 2/1, got %d/%d", resp.Successful, resp.Failed)
	}
}

func TestExecutionStream(t *testing.T) {
	requireReady(t)
	ctx := context.Background()
	ec := pb.NewExecutionServiceClient(dialTrusted(t))

	stream, err := ec.ExecuteStream(ctx, &pb.ExecuteRequest{Source: `print("line1") print("line2") print("line3")`})
	if err != nil {
		t.Fatalf("ExecuteStream: %v", err)
	}
	var msgs []*pb.ExecuteStreamResponse
	for {
		m, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		msgs = append(msgs, m)
	}
	outputs := 0
	for _, m := range msgs {
		if m.Type == pb.ExecuteStreamResponse_STREAM_TYPE_OUTPUT {
			outputs++
		}
	}
	if outputs != 3 {
		t.Fatalf("expected 3 OUTPUT messages, got %d", outputs)
	}
	last := msgs[len(msgs)-1]
	if last.Type != pb.ExecuteStreamResponse_STREAM_TYPE_COMPLETE || last.FinalResult.Output != "line1\nline2\nline3\n" {
		t.Fatalf("bad final result: %+v", last.FinalResult)
	}
}

func TestStatsReflectActivity(t *testing.T) {
	requireReady(t)
	ctx := context.Background()
	ec := pb.NewExecutionServiceClient(dialTrusted(t))
	sc := pb.NewStatusServiceClient(dialTrusted(t))

	_, _ = ec.Execute(ctx, &pb.ExecuteRequest{Source: `print("a")`})
	_, _ = ec.Execute(ctx, &pb.ExecuteRequest{Source: `print(broken`})

	st, err := sc.GetExecutionStats(ctx, &pb.ExecutionStatsRequest{})
	if err != nil {
		t.Fatalf("GetExecutionStats: %v", err)
	}
	if st.TotalExecutions < 2 {
		t.Fatalf("expected >=2 executions, got %d", st.TotalExecutions)
	}
}
