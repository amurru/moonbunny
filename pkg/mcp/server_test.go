package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"shodow/moonbunny/pkg/config"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	srv, err := NewServer(config.DefaultConfig())
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return srv
}

func call(t *testing.T, srv *Server, cmd Command) map[string]interface{} {
	t.Helper()
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	body, _ := json.Marshal(cmd)
	resp, err := http.Post(ts.URL, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("http.Post: %v", err)
	}
	defer resp.Body.Close()

	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func TestInitialize(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{Method: "initialize"})

	info, ok := out["serverInfo"].(map[string]interface{})
	if !ok || info["name"] != "moonbunny" {
		t.Fatalf("unexpected serverInfo: %v", out["serverInfo"])
	}
	if out["protocolVersion"] == "" {
		t.Fatal("missing protocolVersion")
	}
}

func TestToolsList(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{Method: "tools/list"})

	tools, ok := out["tools"].([]interface{})
	if !ok || len(tools) != 1 {
		t.Fatalf("expected 1 tool, got %v", out["tools"])
	}
	tool := tools[0].(map[string]interface{})
	if tool["name"] != "execute_lua" {
		t.Fatalf("unexpected tool name: %v", tool["name"])
	}
}

func TestToolsCallExecute(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{"source": `print("hello from mcp")`},
	})

	content, ok := out["content"].([]interface{})
	if !ok || len(content) != 1 {
		t.Fatalf("unexpected content: %v", out["content"])
	}
	entry := content[0].(map[string]interface{})
	if entry["text"] != "hello from mcp\n" {
		t.Fatalf("text = %q", entry["text"])
	}
	if out["isError"] != false {
		t.Fatalf("expected isError=false, got %v", out["isError"])
	}
}

func TestToolsCallSyntaxError(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{"source": `print("broken`},
	})
	if out["isError"] != true {
		t.Fatalf("expected isError=true, got %v", out)
	}
}

func TestToolsCallMissingSource(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{Method: "tools/call", Params: map[string]interface{}{}})
	if out["error"] == nil || out["error"] == "" {
		t.Fatalf("expected protocol error for missing source, got %v", out)
	}
}

func TestUnknownMethod(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{Method: "bogus"})
	if out["error"] == nil {
		t.Fatal("expected error for unknown method")
	}
}
