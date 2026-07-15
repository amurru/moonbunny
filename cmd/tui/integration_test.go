package main

import (
	"context"
	"net"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	"shodow/moonbunny/pkg/config"
	grpcserver "shodow/moonbunny/pkg/grpc"
	pb "shodow/moonbunny/proto"
)

// newBufconnClients brings up a real gRPC server over an in-memory bufconn and
// returns connected clients - the same pattern as pkg/grpc's newTestClient, but
// here it drives the TUI's own model command-functions end to end.
func newBufconnClients(t *testing.T) (pb.ScriptServiceClient, pb.ExecutionServiceClient, pb.StatusServiceClient) {
	t.Helper()
	srv, err := grpcserver.NewServer(config.DefaultConfig())
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })

	ln := bufconn.Listen(1024 * 1024)
	g, err := srv.NewGRPCServer()
	if err != nil {
		t.Fatalf("NewGRPCServer: %v", err)
	}
	go func() { _ = g.Serve(ln) }()
	t.Cleanup(g.GracefulStop)

	dialer := func(context.Context, string) (net.Conn, error) { return ln.Dial() }
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(dialer),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return pb.NewScriptServiceClient(conn), pb.NewExecutionServiceClient(conn), pb.NewStatusServiceClient(conn)
}

// runMsg executes a tea.Cmd synchronously and returns its message. The TUI
// normally pumps these through the Bubble Tea runtime; here we drive the model
// by hand to assert its command wiring against a real server.
func runMsg(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestScriptsTabLoadAndList(t *testing.T) {
	scriptSvc, _, _ := newBufconnClients(t)
	m := newScriptsModel(scriptSvc)

	// Initially empty.
	if msg := runMsg(t, m.refresh()).(scriptsListMsg); len(msg.scripts) != 0 {
		t.Fatalf("expected 0 scripts initially, got %d", len(msg.scripts))
	}

	// Load a script via the model's load command, then refresh and confirm it
	// appears in the model's state.
	m, _ = m.Update(runMsg(t, m.loadCmd("greet", "function greet(n) return 'hi ' .. n end")))
	m, _ = m.Update(runMsg(t, m.refresh()))
	if len(m.scripts) != 1 || m.scripts[0].GetName() != "greet" {
		t.Fatalf("expected 1 script 'greet', got %+v", m.scripts)
	}
}

func TestExecTabStreamAndCancel(t *testing.T) {
	scriptSvc, execSvc, _ := newBufconnClients(t)
	m := newExecModel(execSvc, scriptSvc)

	// Refresh populates the script picker + executions list via the model.
	m, _ = m.Update(runMsg(t, m.refresh()))

	// Inline source, no function -> streamable whole-script run.
	m.mode = execInline
	m.srcArea.SetValue(`system.execute("sleep 5")`)
	req, label, useStream, verr := m.buildRequest()
	if req == nil || !useStream || verr != "" {
		t.Fatalf("build request failed: req=%v stream=%v verr=%q", req, useStream, verr)
	}

	// Start the stream through the model's command.
	ready := runMsg(t, m.runCmd(req, label, useStream)).(streamReadyMsg)
	if ready.err != nil {
		t.Fatalf("stream start: %v", ready.err)
	}
	defer ready.cancel()

	// The first streamed chunk must carry execution_id (the server change that
	// lets the TUI cancel a live run).
	first := runMsg(t, recvChunk(ready.stream)).(streamChunkMsg)
	if first.execID == "" {
		t.Fatal("expected execution_id in first stream chunk metadata")
	}

	// Cancel through the model's command while the run is still active.
	cm := runMsg(t, m.cancelCmd(first.execID, false)).(execCancelResultMsg)
	if cm.err != nil {
		t.Fatalf("cancel via model command: %v", cm.err)
	}
}
