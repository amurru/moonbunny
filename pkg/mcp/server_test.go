package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"shodow/moonbunny/pkg/config"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	srv, err := NewServer(config.DefaultConfig(), nil)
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

// stubRegistry is a test-only ToolRegistry: greet returns args["x"], boom errors.
type stubRegistry struct {
	descs  map[string]string
	schema map[string]string
	called string
	args   map[string]string
}

func (s *stubRegistry) RegisteredToolNames() []string {
	names := make([]string, 0, len(s.descs))
	for n := range s.descs {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (s *stubRegistry) RegisteredTool(name string) (string, string, bool) {
	d, ok := s.descs[name]
	if !ok {
		return "", "", false
	}
	return d, s.schema[name], true
}

func (s *stubRegistry) CallRegisteredTool(name string, args map[string]string) (string, error) {
	s.called = name
	s.args = args
	if name == "boom" {
		return "", errors.New("kaboom")
	}
	return "result:" + args["x"], nil
}

func newTestServerWithRegistry(t *testing.T, reg ToolRegistry) *Server {
	t.Helper()
	srv, err := NewServer(config.DefaultConfig(), reg)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return srv
}

func TestToolsListIncludesRegistered(t *testing.T) {
	reg := &stubRegistry{
		descs:  map[string]string{"greet": "say hi"},
		schema: map[string]string{"greet": `{"type":"object","properties":{"x":{"type":"string"}}}`},
	}
	srv := newTestServerWithRegistry(t, reg)
	out := call(t, srv, Command{Method: "tools/list"})

	tools, ok := out["tools"].([]interface{})
	if !ok || len(tools) != 2 {
		t.Fatalf("expected 2 tools (execute_lua + greet), got %v", out["tools"])
	}
	greet := tools[1].(map[string]interface{})
	if greet["name"] != "greet" || greet["description"] != "say hi" {
		t.Fatalf("unexpected registered tool entry: %v", greet)
	}
	schema, _ := greet["inputSchema"].(map[string]interface{})
	if schema["type"] != "object" {
		t.Fatalf("inputSchema not parsed: %v", greet["inputSchema"])
	}
}

func TestToolsListRegisteredSchemaFallback(t *testing.T) {
	reg := &stubRegistry{
		descs:  map[string]string{"t": "tool with no schema"},
		schema: map[string]string{"t": ""}, // empty -> fallback object schema
	}
	srv := newTestServerWithRegistry(t, reg)
	out := call(t, srv, Command{Method: "tools/list"})

	tools := out["tools"].([]interface{})
	entry := tools[1].(map[string]interface{})
	schema, _ := entry["inputSchema"].(map[string]interface{})
	if schema["type"] != "object" {
		t.Fatalf("expected fallback object schema, got %v", entry["inputSchema"])
	}
}

func TestToolsCallByName(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"greet": "say hi"}}
	srv := newTestServerWithRegistry(t, reg)
	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{"name": "greet", "arguments": map[string]interface{}{"x": "world"}},
	})

	if reg.called != "greet" {
		t.Fatalf("registry not invoked for greet (called=%q)", reg.called)
	}
	if reg.args["x"] != "world" {
		t.Fatalf("args not forwarded: %v", reg.args)
	}
	content, ok := out["content"].([]interface{})
	if !ok || len(content) != 1 {
		t.Fatalf("unexpected content: %v", out["content"])
	}
	entry := content[0].(map[string]interface{})
	if entry["text"] != "result:world" {
		t.Fatalf("text = %q", entry["text"])
	}
	if out["isError"] != false {
		t.Fatalf("expected isError=false, got %v", out["isError"])
	}
}

func TestToolsCallByNameError(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"boom": "fails"}}
	srv := newTestServerWithRegistry(t, reg)
	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{"name": "boom"},
	})

	if out["isError"] != true {
		t.Fatalf("expected isError=true, got %v", out)
	}
	content := out["content"].([]interface{})
	text := content[0].(map[string]interface{})["text"].(string)
	if !strings.Contains(text, "kaboom") {
		t.Fatalf("expected error text to contain kaboom, got %q", text)
	}
}

// A nil registry must keep the legacy execute_lua-only behavior intact.
func TestToolsListNilRegistry(t *testing.T) {
	srv := newTestServer(t) // nil registry
	out := call(t, srv, Command{Method: "tools/list"})
	tools := out["tools"].([]interface{})
	if len(tools) != 1 || tools[0].(map[string]interface{})["name"] != "execute_lua" {
		t.Fatalf("nil registry should expose only execute_lua, got %v", tools)
	}
}

func TestToolsCallTimeout(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{
			"source":  `system.execute("sleep 10")`,
			"timeout": 0.1,
		},
	})
	if out["isError"] != true {
		t.Fatalf("expected isError=true for timeout, got %v", out)
	}
	content := out["content"].([]interface{})
	text := content[0].(map[string]interface{})["text"].(string)
	if !strings.Contains(text, "context deadline exceeded") && !strings.Contains(text, "signal: killed") {
		t.Fatalf("expected deadline exceeded or killed error, got %q", text)
	}
}

func TestToolsCancelMissingID(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{
		Method: "tools/cancel",
		Params: map[string]interface{}{},
	})
	if out["error"] == nil {
		t.Fatal("expected error for missing execution_id")
	}
}

func TestToolsCancelNotFound(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{
		Method: "tools/cancel",
		Params: map[string]interface{}{"execution_id": "mcp-fake-123"},
	})
	content := out["content"].([]interface{})
	text := content[0].(map[string]interface{})["text"].(string)
	if text != "execution not found or already completed" {
		t.Fatalf("unexpected message: %q", text)
	}
}

func TestToolsCallExecuteLuaSchemaIncludesTimeout(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{Method: "tools/list"})
	tools := out["tools"].([]interface{})
	tool := tools[0].(map[string]interface{})
	schema := tool["inputSchema"].(map[string]interface{})
	props := schema["properties"].(map[string]interface{})
	if _, ok := props["timeout"]; !ok {
		t.Fatal("execute_lua schema missing timeout property")
	}
}

func TestToolsCancelIntegration(t *testing.T) {
	srv := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	timer := time.AfterFunc(5*time.Second, func() { t.Fatal("test timed out") })
	defer timer.Stop()

	body, _ := json.Marshal(Command{
		Method: "tools/call",
		Params: map[string]interface{}{"source": `system.execute("sleep 30")`},
	})

	var callErr error
	var callOut map[string]interface{}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		resp, err := http.Post(ts.URL, "application/json", bytes.NewReader(body))
		if err != nil {
			callErr = err
			return
		}
		defer resp.Body.Close()
		callErr = json.NewDecoder(resp.Body).Decode(&callOut)
	}()

	var execID string
	deadline := time.After(2 * time.Second)
	for {
		srv.activeMu.Lock()
		for id := range srv.activeExecutions {
			execID = id
			break
		}
		srv.activeMu.Unlock()
		if execID != "" {
			break
		}
		select {
		case <-deadline:
			t.Fatal("execution never appeared in activeExecutions")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}

	cancelBody, _ := json.Marshal(Command{
		Method: "tools/cancel",
		Params: map[string]interface{}{"execution_id": execID},
	})
	cancelResp, err := http.Post(ts.URL, "application/json", bytes.NewReader(cancelBody))
	if err != nil {
		t.Fatalf("cancel http.Post: %v", err)
	}
	defer cancelResp.Body.Close()

	var cancelOut map[string]interface{}
	if err := json.NewDecoder(cancelResp.Body).Decode(&cancelOut); err != nil {
		t.Fatalf("decode cancel response: %v", err)
	}

	wg.Wait()
	if callErr != nil {
		t.Fatalf("call http.Post: %v", callErr)
	}

	if callOut["isError"] != true {
		t.Fatalf("expected isError=true on call after cancel, got %v", callOut)
	}

	cancelContent := cancelOut["content"].([]interface{})
	cancelText := cancelContent[0].(map[string]interface{})["text"].(string)
	if cancelText != "execution cancelled" {
		t.Fatalf("unexpected cancel message: %q", cancelText)
	}
	if cancelOut["isError"] != false {
		t.Fatalf("expected isError=false on cancel response, got %v", cancelOut)
	}
}
