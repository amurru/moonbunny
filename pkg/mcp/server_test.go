package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"shodow/moonbunny/pkg/config"
)

// --- New tests for uncovered paths ---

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
	defer func() { _ = resp.Body.Close() }()

	var envelope map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result, ok := envelope["result"]; ok {
		if m, ok := result.(map[string]interface{}); ok {
			return m
		}
	}
	if rpcErr, ok := envelope["error"].(map[string]interface{}); ok {
		return map[string]interface{}{"error": rpcErr["message"]}
	}
	return envelope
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

// Regression: when a registry is wired, calling the built-in execute_lua by
// name (as a standard MCP client does after tools/list) must run inline Lua,
// not be forwarded to the registry - which previously returned NotFound.
func TestToolsCallExecuteLuaByNameWithRegistry(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"greet": "say hi"}}
	srv := newTestServerWithRegistry(t, reg)

	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{
			"name":      "execute_lua",
			"arguments": map[string]interface{}{"source": `print("hi")`},
		},
	})

	if reg.called != "" {
		t.Fatalf("registry should not be invoked for execute_lua, called=%q", reg.called)
	}
	content, ok := out["content"].([]interface{})
	if !ok || len(content) != 1 {
		t.Fatalf("unexpected content: %v", out["content"])
	}
	entry := content[0].(map[string]interface{})
	if entry["text"] != "hi\n" {
		t.Fatalf("text = %q", entry["text"])
	}
	if out["isError"] != false {
		t.Fatalf("expected isError=false, got %v", out["isError"])
	}
}

// Standard MCP clients nest source/timeout under "arguments"; the server must
// read them from there, not only from the top-level params.
func TestToolsCallSourceNestedInArguments(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{
			"arguments": map[string]interface{}{"source": `print(21 * 2)`},
		},
	})
	content, ok := out["content"].([]interface{})
	if !ok || len(content) != 1 {
		t.Fatalf("unexpected content: %v", out["content"])
	}
	entry := content[0].(map[string]interface{})
	if entry["text"] != "42\n" {
		t.Fatalf("text = %q, want %q", entry["text"], "42\n")
	}
	if out["isError"] != false {
		t.Fatalf("expected isError=false, got %v", out["isError"])
	}
}

// An unknown tool name with a registry wired must report "not found" rather
// than silently running (or failing on) inline Lua.
func TestToolsCallUnknownToolWithRegistry(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"greet": "say hi"}}
	srv := newTestServerWithRegistry(t, reg)

	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{
			"name":      "nope",
			"arguments": map[string]interface{}{},
		},
	})
	if out["error"] == nil || out["error"] == "" {
		t.Fatalf("expected protocol error for unknown tool, got %v", out)
	}
	errStr, ok := out["error"].(string)
	if !ok || !strings.Contains(errStr, "not found") {
		t.Fatalf("expected 'not found' error, got %q", errStr)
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
		defer func() { _ = resp.Body.Close() }()
		var envelope map[string]interface{}
		callErr = json.NewDecoder(resp.Body).Decode(&envelope)
		if callErr == nil {
			if result, ok := envelope["result"].(map[string]interface{}); ok {
				callOut = result
			}
		}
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
	defer func() { _ = cancelResp.Body.Close() }()

	var cancelResult map[string]interface{}
	if err := json.NewDecoder(cancelResp.Body).Decode(&cancelResult); err != nil {
		t.Fatalf("decode cancel response: %v", err)
	}
	if r, ok := cancelResult["result"].(map[string]interface{}); ok {
		cancelResult = r
	}

	wg.Wait()
	if callErr != nil {
		t.Fatalf("call http.Post: %v", callErr)
	}

	if callOut["isError"] != true {
		t.Fatalf("expected isError=true on call after cancel, got %v", callOut)
	}

	cancelContent := cancelResult["content"].([]interface{})
	cancelText := cancelContent[0].(map[string]interface{})["text"].(string)
	if cancelText != "execution cancelled" {
		t.Fatalf("unexpected cancel message: %q", cancelText)
	}
	if cancelResult["isError"] != false {
		t.Fatalf("expected isError=false on cancel response, got %v", cancelResult)
	}
}

func TestNewServerReturnsValidServer(t *testing.T) {
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if srv.engine == nil {
		t.Fatal("expected non-nil engine")
	}
	if srv.commands == nil {
		t.Fatal("expected non-nil commands channel")
	}
	if srv.activeExecutions == nil {
		t.Fatal("expected non-nil activeExecutions map")
	}
	if srv.registry != nil {
		t.Fatal("expected nil registry")
	}
}

func TestHandleInitializeCapabilities(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{Method: "initialize"})

	caps, ok := out["capabilities"].(map[string]interface{})
	if !ok {
		t.Fatalf("missing capabilities: %v", out)
	}
	tools := caps["tools"].(map[string]interface{})
	if tools["listChanged"] != false {
		t.Fatalf("expected listChanged=false, got %v", tools["listChanged"])
	}
	if _, ok := caps["resources"]; !ok {
		t.Fatal("missing resources capability")
	}
	if _, ok := caps["prompts"]; !ok {
		t.Fatal("missing prompts capability")
	}
}

func TestHandleInitializeServerInfo(t *testing.T) {
	srv := newTestServer(t)
	out := call(t, srv, Command{Method: "initialize"})

	info := out["serverInfo"].(map[string]interface{})
	if info["name"] != "moonbunny" {
		t.Fatalf("expected name=moonbunny, got %v", info["name"])
	}
	if info["version"] != "0.1.0" {
		t.Fatalf("expected version=0.1.0, got %v", info["version"])
	}
	if out["protocolVersion"] != "2024-11-05" {
		t.Fatalf("expected protocolVersion=2024-11-05, got %v", out["protocolVersion"])
	}
}

func TestHandleToolsListWithRegisteredTools(t *testing.T) {
	reg := &stubRegistry{
		descs: map[string]string{"search": "search the web", "fetch": "fetch a URL"},
		schema: map[string]string{
			"search": `{"type":"object","properties":{"q":{"type":"string"}}}`,
			"fetch":  `{"type":"object","properties":{"url":{"type":"string"}}}`,
		},
	}
	srv := newTestServerWithRegistry(t, reg)
	out := call(t, srv, Command{Method: "tools/list"})

	tools := out["tools"].([]interface{})
	if len(tools) != 3 {
		t.Fatalf("expected 3 tools, got %d", len(tools))
	}

	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.(map[string]interface{})["name"].(string))
	}
	sort.Strings(names)
	expected := []string{"execute_lua", "fetch", "search"}
	for i, want := range expected {
		if names[i] != want {
			t.Fatalf("tool[%d] = %q, want %q", i, names[i], want)
		}
	}
}

func TestHandleToolsCallWithRegisteredTool(t *testing.T) {
	reg := &stubRegistry{
		descs:  map[string]string{"add": "add numbers"},
		schema: map[string]string{"add": `{"type":"object"}`},
	}
	srv := newTestServerWithRegistry(t, reg)
	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{
			"name":      "add",
			"arguments": map[string]interface{}{"x": "42"},
		},
	})

	if reg.called != "add" {
		t.Fatalf("expected registry to be called with 'add', got %q", reg.called)
	}
	content := out["content"].([]interface{})
	text := content[0].(map[string]interface{})["text"].(string)
	if text != "result:42" {
		t.Fatalf("expected result:42, got %q", text)
	}
	if out["isError"] != false {
		t.Fatalf("expected isError=false, got %v", out["isError"])
	}
}

func TestHandleToolsCallToolNotFound(t *testing.T) {
	srv := newTestServer(t) // nil registry
	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{
			"name":      "nonexistent_tool",
			"arguments": map[string]interface{}{},
		},
	})

	if out["error"] == nil || out["error"] == "" {
		t.Fatalf("expected protocol error for tool not found (nil registry), got %v", out)
	}
	errStr, ok := out["error"].(string)
	if !ok || !strings.Contains(errStr, "source") {
		t.Fatalf("expected error about missing source, got %q", errStr)
	}
}

func TestHandleToolsCallInvalidRequest(t *testing.T) {
	srv := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	resp, err := http.Post(ts.URL, "application/json", strings.NewReader("{invalid json"))
	if err != nil {
		t.Fatalf("http.Post: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	rpcErr, ok := out["error"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected JSON-RPC error, got %v", out)
	}
	if rpcErr["code"] != float64(-32700) {
		t.Fatalf("expected parse error code -32700, got %v", rpcErr["code"])
	}
}

func TestHandleToolsCallMissingMethod(t *testing.T) {
	srv := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	body, _ := json.Marshal(map[string]interface{}{
		"id":     "test-1",
		"params": map[string]interface{}{},
	})
	resp, err := http.Post(ts.URL, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("http.Post: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	rpcErr, ok := out["error"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected JSON-RPC error, got %v", out)
	}
	msg, _ := rpcErr["message"].(string)
	if !strings.Contains(msg, "Method not found") {
		t.Fatalf("expected 'Method not found' error, got %q", msg)
	}
}

func TestHandleSSEHeaders(t *testing.T) {
	srv := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(ts.URL + "/sse")
	if err != nil {
		t.Fatalf("GET /sse: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	ct := resp.Header.Get("Content-Type")
	if ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}
	cc := resp.Header.Get("Cache-Control")
	if cc != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", cc)
	}
	conn := resp.Header.Get("Connection")
	if conn != "keep-alive" {
		t.Fatalf("Connection = %q, want keep-alive", conn)
	}
	origin := resp.Header.Get("Access-Control-Allow-Origin")
	if origin != "*" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want *", origin)
	}
}

// nonFlusher is an http.ResponseWriter that does not implement http.Flusher.
type nonFlusher struct {
	code   int
	body   bytes.Buffer
	hdr    http.Header
	writes int
}

func (nf *nonFlusher) Header() http.Header {
	if nf.hdr == nil {
		nf.hdr = http.Header{}
	}
	return nf.hdr
}

func (nf *nonFlusher) Write(b []byte) (int, error) {
	nf.writes++
	return nf.body.Write(b)
}

func (nf *nonFlusher) WriteHeader(code int) {
	nf.code = code
}

func TestHandleSSEStreamingNotSupported(t *testing.T) {
	srv := newTestServer(t)

	nf := &nonFlusher{}
	req := httptest.NewRequest("GET", "/sse", nil)
	srv.handleSSE(nf, req)

	if nf.code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", nf.code)
	}
	if !strings.Contains(nf.body.String(), "Streaming not supported") {
		t.Fatalf("expected 'Streaming not supported' error, got %q", nf.body.String())
	}
}

func TestHandleSSESubscribeEvents(t *testing.T) {
	srv := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	conn, err := net.DialTimeout("tcp", ts.Listener.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()

	_, err = fmt.Fprintf(conn, "GET /sse HTTP/1.1\r\nHost: localhost\r\n\r\n")
	if err != nil {
		t.Fatalf("write request: %v", err)
	}

	scanner := bufio.NewScanner(conn)
	connected := false
	timeout := time.After(5 * time.Second)

	for !connected {
		select {
		case <-timeout:
			t.Fatal("timed out waiting for 'connected' event")
		default:
		}
		if !scanner.Scan() {
			t.Fatalf("scanner ended: %v", scanner.Err())
		}
		line := scanner.Text()
		if line == "event: connected" {
			connected = true
		}
	}
	if !connected {
		t.Fatal("never received 'connected' event")
	}

	srv.commands <- `{"test":"hello"}`

	gotMessage := false
	for i := 0; i < 10; i++ {
		select {
		case <-timeout:
			t.Fatal("timed out waiting for message event")
		default:
		}
		if !scanner.Scan() {
			break
		}
		line := scanner.Text()
		if line == "event: message" {
			gotMessage = true
		}
		if strings.HasPrefix(line, "data: ") {
			data := strings.TrimPrefix(line, "data: ")
			if strings.Contains(data, "test") && strings.Contains(data, "hello") {
				return // success
			}
		}
	}
	if !gotMessage {
		t.Fatal("never received 'message' event")
	}
}

func TestServerStartAndStop(t *testing.T) {
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	cfg := config.DefaultConfig()
	cfg.MCP.Host = "127.0.0.1"
	cfg.MCP.Port = 0
	srv.cfg = cfg

	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}

	time.Sleep(50 * time.Millisecond)

	if err := srv.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

func TestServerStopNilServer(t *testing.T) {
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Stop(); err != nil {
		t.Fatalf("Stop with nil http.Server: %v", err)
	}
}

func TestHandleRPCMethodNotAllowed(t *testing.T) {
	srv := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("http.Get: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", resp.StatusCode)
	}
}

func TestHandleRPCInvalidJSON(t *testing.T) {
	srv := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	resp, err := http.Post(ts.URL+"/", "application/json", strings.NewReader("not json at all"))
	if err != nil {
		t.Fatalf("http.Post: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	rpcErr, ok := out["error"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected JSON-RPC error, got %v", out)
	}
	if rpcErr["code"] != float64(-32700) {
		t.Fatalf("expected parse error code -32700, got %v", rpcErr["code"])
	}
}

func TestListToolsRegistryToolNotFound(t *testing.T) {
	reg := &flakyRegistry{
		names: []string{"phantom", "real"},
		tools: map[string]string{"real": "a real tool"},
	}
	srv := newTestServerWithRegistry(t, reg)
	out := call(t, srv, Command{Method: "tools/list"})

	tools := out["tools"].([]interface{})
	if len(tools) != 2 {
		t.Fatalf("expected 2 tools (execute_lua + real), got %d: %v", len(tools), tools)
	}
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.(map[string]interface{})["name"].(string))
	}
	sort.Strings(names)
	if names[0] != "execute_lua" || names[1] != "real" {
		t.Fatalf("unexpected tools: %v", names)
	}
}

// flakyRegistry returns !ok for names not in its tools map.
type flakyRegistry struct {
	names []string
	tools map[string]string
}

func (f *flakyRegistry) RegisteredToolNames() []string {
	return f.names
}

func (f *flakyRegistry) RegisteredTool(name string) (string, string, bool) {
	d, ok := f.tools[name]
	if !ok {
		return "", "", false
	}
	return d, `{"type":"object"}`, true
}

func (f *flakyRegistry) CallRegisteredTool(name string, args map[string]string) (string, error) {
	return "", fmt.Errorf("not implemented")
}

func TestToStringMapWithNonStringValues(t *testing.T) {
	srv := newTestServer(t)
	reg := &stubRegistry{
		descs:  map[string]string{"echo": "echoes args"},
		schema: map[string]string{"echo": `{"type":"object"}`},
	}
	srv.registry = reg

	out := call(t, srv, Command{
		Method: "tools/call",
		Params: map[string]interface{}{
			"name":      "echo",
			"arguments": map[string]interface{}{"x": 42, "y": true},
		},
	})

	if reg.args["x"] != "42" {
		t.Fatalf("expected x=42, got %q", reg.args["x"])
	}
	if reg.args["y"] != "true" {
		t.Fatalf("expected y=true, got %q", reg.args["y"])
	}
	if out["isError"] != false {
		t.Fatalf("expected isError=false, got %v", out["isError"])
	}
}

func TestToolsListRegisteredInvalidJSONSchema(t *testing.T) {
	reg := &stubRegistry{
		descs:  map[string]string{"broken": "tool with bad schema"},
		schema: map[string]string{"broken": "not-valid-json{{{"},
	}
	srv := newTestServerWithRegistry(t, reg)
	out := call(t, srv, Command{Method: "tools/list"})

	tools := out["tools"].([]interface{})
	entry := tools[1].(map[string]interface{})
	schema, _ := entry["inputSchema"].(map[string]interface{})
	if schema["type"] != "object" {
		t.Fatalf("expected fallback object schema for invalid JSON, got %v", entry["inputSchema"])
	}
}

func TestHandleSSEClientDisconnect(t *testing.T) {
	srv := newTestServer(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	req := httptest.NewRequest("GET", "/sse", nil).WithContext(ctx)

	nf := &nonFlusher{hdr: http.Header{}}
	srv.handleSSE(nf, req)
}

func BenchmarkMCPServerHandleToolsList(b *testing.B) {
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	cmd := &Command{Method: "tools/list"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = srv.handleCommand(cmd)
	}
}

func BenchmarkMCPServerHandleToolsCall(b *testing.B) {
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	cmd := &Command{
		Method: "tools/call",
		Params: map[string]interface{}{"source": `print(2 + 2)`},
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = srv.handleCommand(cmd)
	}
}

func BenchmarkMCPServerHandleInitialize(b *testing.B) {
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	cmd := &Command{Method: "initialize"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = srv.handleCommand(cmd)
	}
}
