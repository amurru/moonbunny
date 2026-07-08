//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	pb "shodow/moonbunny/proto"
)

func TestMCPToolsListAndCallInline(t *testing.T) {
	requireReady(t)
	names := mcpToolNames(t)
	found := false
	for _, n := range names {
		if n == "execute_lua" {
			found = true
		}
	}
	if !found {
		t.Fatalf("tools/list missing execute_lua: %v", names)
	}

	out := mcpPost(t, "tools/call", map[string]any{"source": `print(2+2)`})
	text := mcpContentText(t, out)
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
		sc.UnloadScript(ctx, &pb.UnloadScriptRequest{Name: "greeter"})
	})

	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "greeter", ScriptName: "greeter", FunctionName: "greet", Enabled: true,
	}); err != nil {
		t.Fatalf("RegisterTool: %v", err)
	}

	if !contains(mcpToolNames(t), "greeter") {
		t.Fatal("registered tool not advertised over MCP")
	}
	out := mcpPost(t, "tools/call", map[string]any{"name": "greeter", "arguments": map[string]any{"who": "world"}})
	if mcpContentText(t, out) != "hi world" {
		t.Fatalf("greeter output = %q", mcpContentText(t, out))
	}

	if _, err := sc.UnloadScript(ctx, &pb.UnloadScriptRequest{Name: "greeter"}); err != nil {
		t.Fatalf("UnloadScript: %v", err)
	}
	if contains(mcpToolNames(t), "greeter") {
		t.Fatal("tool still advertised after backing script unloaded")
	}
}

func TestMCPSSEHandshake(t *testing.T) {
	requireReady(t)
	// /sse emits only the "connected" greeting today (verified in source).
	// Assert the handshake; do not expect tool-result push.
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(mcpBase() + "/sse")
	if err != nil {
		t.Fatalf("sse: %v", err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 256)
	n, err := resp.Body.Read(buf)
	if err != nil && n == 0 {
		t.Fatalf("sse read: %v", err)
	}
	if !strings.Contains(string(buf[:n]), "event: connected") {
		t.Fatalf("sse did not send connected greeting: %q", string(buf[:n]))
	}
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

// mcpContentText extracts text from a tools/call response map.
func mcpContentText(t *testing.T, out map[string]any) string {
	t.Helper()
	content, ok := out["content"].([]any)
	if !ok {
		t.Fatalf("content not a slice: %T", out["content"])
	}
	if len(content) == 0 {
		t.Fatalf("no content in MCP response: %+v", out)
	}
	first, ok := content[0].(map[string]any)
	if !ok {
		t.Fatalf("content entry not a map: %T", content[0])
	}
	text, ok := first["text"].(string)
	if !ok {
		t.Fatalf("content[0] has no text field")
	}
	return text
}
