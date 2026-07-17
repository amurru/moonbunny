//go:build e2e

package e2e

import (
	"context"
	"testing"

	pb "shodow/moonbunny/proto"
)

func TestMCPStreamableInitialize(t *testing.T) {
	requireReady(t)
	// Connecting over the Streamable HTTP transport performs the initialize
	// handshake; a successful tools/list confirms the session is usable.
	sess := mcpClient(t)
	if _, err := sess.ListTools(context.Background(), nil); err != nil {
		t.Fatalf("mcp initialize/tools/list: %v", err)
	}
}

func TestMCPToolsListAndCallInline(t *testing.T) {
	requireReady(t)
	if !contains(mcpToolNames(t), "execute_lua") {
		t.Fatalf("tools/list missing execute_lua")
	}

	text := mcpCallTool(t, "execute_lua", map[string]any{"source": `print(2+2)`})
	if text != "4\n" {
		t.Fatalf("inline call text = %q", text)
	}
}

func TestToolRegistrySync(t *testing.T) {
	requireReady(t)
	ctx := context.Background()
	sc := pb.NewScriptServiceClient(dialTrusted(t))
	tc := pb.NewToolRegistryServiceClient(dialTrusted(t))

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name:   "greeter",
		Source: `function greet(cfg) return "hi " .. cfg.who end`,
	}); err != nil {
		t.Fatalf("LoadScript: %v", err)
	}
	t.Cleanup(func() {
		_, _ = sc.UnloadScript(ctx, &pb.UnloadScriptRequest{Name: "greeter"})
	})

	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "greeter", ScriptName: "greeter", FunctionName: "greet", Enabled: true,
	}); err != nil {
		t.Fatalf("RegisterTool: %v", err)
	}

	// The MCP server re-syncs its tool list asynchronously on registry change.
	waitForTool(t, "greeter", true)
	if got := mcpCallTool(t, "greeter", map[string]any{"who": "world"}); got != "hi world" {
		t.Fatalf("greeter output = %q", got)
	}

	if _, err := sc.UnloadScript(ctx, &pb.UnloadScriptRequest{Name: "greeter"}); err != nil {
		t.Fatalf("UnloadScript: %v", err)
	}
	waitForTool(t, "greeter", false)
}

func TestUDPTelemetry(t *testing.T) {
	requireReady(t)
	clearCollector(t)
	ec := pb.NewExecutionServiceClient(dialTrusted(t))
	if _, err := ec.Execute(context.Background(), &pb.ExecuteRequest{Source: `print("telemetry")`}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	// The gRPC server logs "executed (...) in ..." per Execute via the remote
	// UDP logger. Assert that packet arrives at the collector.
	pollCollectorMessage(t, "executed")
}

func contains(slice []string, s string) bool {
	for _, x := range slice {
		if x == s {
			return true
		}
	}
	return false
}
