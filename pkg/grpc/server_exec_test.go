package grpc_test

import (
	"context"
	"io"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "shodow/moonbunny/proto"
)

func TestExecuteBatch(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	resp, err := c.ExecuteBatch(ctx, &pb.ExecuteBatchRequest{
		Requests: []*pb.ExecuteRequest{
			{Source: `print("ok")`},
			{Source: `print("broken`}, // syntax error -> failed
			{Source: `print("ok2")`},
		},
	})
	if err != nil {
		t.Fatalf("ExecuteBatch: %v", err)
	}
	if len(resp.Responses) != 3 {
		t.Fatalf("expected 3 responses, got %d", len(resp.Responses))
	}
	if resp.Successful != 2 || resp.Failed != 1 {
		t.Fatalf("expected successful=2 failed=1, got successful=%d failed=%d", resp.Successful, resp.Failed)
	}
	if resp.TotalTime == nil {
		t.Fatal("expected non-nil TotalTime")
	}
}

func TestExecutionHistoryAndStatus(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	// Run two executions.
	r1, err := c.Execute(ctx, &pb.ExecuteRequest{ScriptName: "", Source: `print("first")`})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := c.Execute(ctx, &pb.ExecuteRequest{ScriptName: "", Source: `print("second")`})
	if err != nil {
		t.Fatal(err)
	}

	list, err := c.ListExecutions(ctx, &pb.ListExecutionsRequest{})
	if err != nil {
		t.Fatalf("ListExecutions: %v", err)
	}
	if list.TotalCount != 2 {
		t.Fatalf("expected 2 executions in history, got %d", list.TotalCount)
	}

	// Status lookup by id returns the recorded output preview.
	st, err := c.GetExecutionStatus(ctx, &pb.GetExecutionStatusRequest{ExecutionId: r1.ExecutionId})
	if err != nil {
		t.Fatalf("GetExecutionStatus: %v", err)
	}
	if st.Status != pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatalf("status = %v", st.Status)
	}
	if st.OutputPreview != "first\n" {
		t.Fatalf("output preview = %q", st.OutputPreview)
	}

	// Unknown id -> NotFound.
	_, err = c.GetExecutionStatus(ctx, &pb.GetExecutionStatusRequest{ExecutionId: "does-not-exist"})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("expected NotFound, got %v", err)
	}

	if r1.ExecutionId == r2.ExecutionId {
		t.Fatal("execution ids should be unique")
	}
}

func TestListExecutionsStatusFilter(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	_, _ = c.Execute(ctx, &pb.ExecuteRequest{Source: `print("ok")`})
	_, _ = c.Execute(ctx, &pb.ExecuteRequest{Source: `print(broken`})

	list, err := c.ListExecutions(ctx, &pb.ListExecutionsRequest{
		Status: pb.ExecutionStatus_EXECUTION_STATUS_FAILED,
	})
	if err != nil {
		t.Fatal(err)
	}
	if list.TotalCount == 0 {
		t.Fatal("expected at least one failed execution")
	}
	for _, e := range list.Executions {
		if e.Status != pb.ExecutionStatus_EXECUTION_STATUS_FAILED {
			t.Fatalf("filter returned non-failed execution: %v", e.Status)
		}
	}
}

func TestStats(t *testing.T) {
	ctx, conn := newTestClient(t)
	ec := pb.NewExecutionServiceClient(conn)
	sc := pb.NewStatusServiceClient(conn)

	// Generate some activity (health/version also count as requests).
	_, _ = ec.Execute(ctx, &pb.ExecuteRequest{Source: `print("a")`})
	_, _ = ec.Execute(ctx, &pb.ExecuteRequest{Source: `print(broken`})

	stats, err := sc.GetStats(ctx, &pb.StatsRequest{})
	if err != nil {
		t.Fatalf("GetStats: %v", err)
	}
	if stats.Server == nil || stats.Vm == nil || stats.Executions == nil {
		t.Fatalf("missing stats section: %+v", stats)
	}
	if stats.Server.TotalRequests < 3 {
		t.Fatalf("expected total requests >= 3, got %d", stats.Server.TotalRequests)
	}
	if stats.Executions.TotalExecutions != 2 {
		t.Fatalf("expected 2 total executions, got %d", stats.Executions.TotalExecutions)
	}
	if stats.Executions.Successful != 1 || stats.Executions.Failed != 1 {
		t.Fatalf("expected 1 successful / 1 failed, got %v / %v",
			stats.Executions.Successful, stats.Executions.Failed)
	}

	vm, err := sc.GetVMStats(ctx, &pb.VMStatsRequest{})
	if err != nil {
		t.Fatalf("GetVMStats: %v", err)
	}
	if vm.PoolSize != 1 {
		t.Fatalf("expected single-VM pool, got %d", vm.PoolSize)
	}
	if vm.TotalAcquisitions != 2 {
		t.Fatalf("expected 2 acquisitions, got %d", vm.TotalAcquisitions)
	}

	es, err := sc.GetExecutionStats(ctx, &pb.ExecutionStatsRequest{})
	if err != nil {
		t.Fatalf("GetExecutionStats: %v", err)
	}
	if es.TotalExecutions != 2 {
		t.Fatalf("expected 2 total executions, got %d", es.TotalExecutions)
	}
	if es.AvgExecutionTime == nil {
		t.Fatal("expected non-nil avg execution time")
	}
}

func TestExecuteStream(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	stream, err := c.ExecuteStream(ctx, &pb.ExecuteRequest{
		Source: `print("line1") print("line2") print("line3")`,
	})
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

	// The first message must be a STATUS chunk announcing the execution id,
	// so clients can cancel a streaming run.
	if len(msgs) == 0 || msgs[0].Type != pb.ExecuteStreamResponse_STREAM_TYPE_STATUS {
		t.Fatalf("expected first message STATUS, got %+v", msgs[:1])
	}
	if id := msgs[0].GetMetadata()["execution_id"]; id == "" {
		t.Fatalf("expected execution_id in first message metadata, got %+v", msgs[0].GetMetadata())
	}

	// Expect three OUTPUT events followed by one COMPLETE.
	outputs := 0
	for _, m := range msgs {
		if m.Type == pb.ExecuteStreamResponse_STREAM_TYPE_OUTPUT {
			outputs++
		}
	}
	if outputs != 3 {
		t.Fatalf("expected 3 OUTPUT messages, got %d", outputs)
	}
	if len(msgs) == 0 || msgs[len(msgs)-1].Type != pb.ExecuteStreamResponse_STREAM_TYPE_COMPLETE {
		t.Fatalf("expected final COMPLETE message, got %+v", msgs)
	}
	last := msgs[len(msgs)-1]
	if last.FinalResult == nil || last.FinalResult.Status != pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		t.Fatalf("bad final result: %+v", last.FinalResult)
	}
	if last.FinalResult.Output != "line1\nline2\nline3\n" {
		t.Fatalf("final output = %q", last.FinalResult.Output)
	}
}

// TestExecuteStreamAnnouncesIDAndIsCancelable verifies the server change that
// lets a client learn a streaming run's execution_id (from the first chunk's
// metadata) and cancel it while still active.
func TestExecuteStreamAnnouncesIDAndIsCancelable(t *testing.T) {
	ctx, conn := newTestClient(t)
	c := pb.NewExecutionServiceClient(conn)

	sctx, scancel := context.WithTimeout(ctx, 15*time.Second)
	defer scancel()

	stream, err := c.ExecuteStream(sctx, &pb.ExecuteRequest{
		Source: `system.execute("sleep 3")`,
	})
	if err != nil {
		t.Fatalf("ExecuteStream: %v", err)
	}

	first, err := stream.Recv()
	if err != nil {
		t.Fatalf("Recv first: %v", err)
	}
	if first.Type != pb.ExecuteStreamResponse_STREAM_TYPE_STATUS {
		t.Fatalf("expected first message STATUS, got %v", first.Type)
	}
	execID := first.GetMetadata()["execution_id"]
	if execID == "" {
		t.Fatalf("expected execution_id in first message metadata, got %+v", first.GetMetadata())
	}

	// While the run is still active, cancelling by that id must succeed.
	cancelResp, err := c.CancelExecution(ctx, &pb.CancelExecutionRequest{ExecutionId: execID})
	if err != nil {
		t.Fatalf("CancelExecution: %v", err)
	}
	if !cancelResp.GetSuccess() {
		t.Fatalf("expected cancel success=true for active stream %s, got %+v", execID, cancelResp)
	}

	// Drain the stream so the server-side goroutine cleans up.
	for {
		if _, err := stream.Recv(); err != nil {
			break
		}
	}
}
