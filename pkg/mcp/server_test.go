package mcp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"shodow/moonbunny/pkg/certs"
	"shodow/moonbunny/pkg/config"
)

// --- test helpers ---

func newTestServer(t *testing.T) *Server {
	t.Helper()
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return srv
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

// connect serves srv under httptest and connects an MCP client session to its
// /mcp endpoint. The session is initialized automatically by Connect.
func connect(t *testing.T, srv *Server) *mcp.ClientSession {
	t.Helper()
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0.0.1"}, nil)
	sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}

func ctxbg(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// textResult returns the first text content of a CallToolResult.
func textResult(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) == 0 {
		t.Fatalf("expected at least one content block, got none")
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("expected *TextContent, got %T", res.Content[0])
	}
	return tc.Text
}

func toolNames(tools []*mcp.Tool) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

// inputSchemaMap returns the tool's input schema as a map (how the client
// decodes the server's schema).
func inputSchemaMap(t *testing.T, tool *mcp.Tool) map[string]any {
	t.Helper()
	m, ok := tool.InputSchema.(map[string]any)
	if !ok {
		t.Fatalf("expected inputSchema to be a map, got %T", tool.InputSchema)
	}
	return m
}

// --- stub registries ---

// stubRegistry: "greet"/"echo"/"add" return "result:"+args["x"]; "boom" errors.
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

// flakyRegistry advertises names but only resolves those in its tools map.
type flakyRegistry struct {
	names []string
	tools map[string]string
}

func (f *flakyRegistry) RegisteredToolNames() []string { return f.names }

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

// liveRegistry is a ToolRegistry + ToolRegistryChangeNotifier for the live-sync
// test. signal() notifies subscribers that the tool set may have changed.
type liveRegistry struct {
	mu    sync.Mutex
	descs map[string]string
	subs  []chan struct{}
}

func (r *liveRegistry) RegisteredToolNames() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	names := make([]string, 0, len(r.descs))
	for n := range r.descs {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (r *liveRegistry) RegisteredTool(name string) (string, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.descs[name]
	if !ok {
		return "", "", false
	}
	return d, `{"type":"object"}`, true
}

func (r *liveRegistry) CallRegisteredTool(name string, args map[string]string) (string, error) {
	return "ok:" + name, nil
}

func (r *liveRegistry) NotifyToolChanges() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 16)
	r.mu.Lock()
	r.subs = append(r.subs, ch)
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		for i, c := range r.subs {
			if c == ch {
				r.subs = append(r.subs[:i], r.subs[i+1:]...)
				return
			}
		}
	}
}

func (r *liveRegistry) add(name string) {
	r.mu.Lock()
	r.descs[name] = "tool " + name
	subs := append([]chan struct{}(nil), r.subs...)
	r.mu.Unlock()
	r.broadcast(subs)
}

func (r *liveRegistry) remove(name string) {
	r.mu.Lock()
	delete(r.descs, name)
	subs := append([]chan struct{}(nil), r.subs...)
	r.mu.Unlock()
	r.broadcast(subs)
}

func (r *liveRegistry) broadcast(subs []chan struct{}) {
	for _, s := range subs {
		select {
		case s <- struct{}{}:
		default:
		}
	}
}

// --- initialize / tools/list ---

func TestInitializeAndToolsList(t *testing.T) {
	srv := newTestServer(t)
	sess := connect(t, srv)

	res, err := sess.ListTools(ctxbg(t), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) != 1 || res.Tools[0].Name != "execute_lua" {
		t.Fatalf("expected only execute_lua, got %+v", toolNames(res.Tools))
	}
}

func TestToolsListIncludesRegistered(t *testing.T) {
	reg := &stubRegistry{
		descs:  map[string]string{"greet": "say hi"},
		schema: map[string]string{"greet": `{"type":"object","properties":{"x":{"type":"string"}}}`},
	}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.ListTools(ctxbg(t), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if got := toolNames(res.Tools); len(got) != 2 || got[0] != "execute_lua" || got[1] != "greet" {
		t.Fatalf("expected [execute_lua greet], got %v", got)
	}
	// The registered tool's description and parsed schema come through.
	var greet *mcp.Tool
	for _, tool := range res.Tools {
		if tool.Name == "greet" {
			greet = tool
		}
	}
	if greet == nil || greet.Description != "say hi" {
		t.Fatalf("unexpected greet tool: %+v", greet)
	}
	if inputSchemaMap(t, greet)["type"] != "object" {
		t.Fatalf("greet inputSchema not parsed: %+v", greet.InputSchema)
	}
}

func TestToolsListRegisteredSchemaFallback(t *testing.T) {
	reg := &stubRegistry{
		descs:  map[string]string{"t": "tool with no schema"},
		schema: map[string]string{"t": ""}, // empty -> fallback object schema
	}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.ListTools(ctxbg(t), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		if tool.Name == "t" {
			if inputSchemaMap(t, tool)["type"] != "object" {
				t.Fatalf("expected fallback object schema, got %v", tool.InputSchema)
			}
			return
		}
	}
	t.Fatal("tool t not found")
}

func TestToolsListRegisteredInvalidJSONSchema(t *testing.T) {
	reg := &stubRegistry{
		descs:  map[string]string{"broken": "tool with bad schema"},
		schema: map[string]string{"broken": "not-valid-json{{{"},
	}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.ListTools(ctxbg(t), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		if tool.Name == "broken" {
			if inputSchemaMap(t, tool)["type"] != "object" {
				t.Fatalf("expected fallback object schema for invalid JSON, got %v", tool.InputSchema)
			}
			return
		}
	}
	t.Fatal("tool broken not found")
}

func TestHandleToolsListWithRegisteredTools(t *testing.T) {
	reg := &stubRegistry{
		descs: map[string]string{"search": "search the web", "fetch": "fetch a URL"},
	}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.ListTools(ctxbg(t), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if got := toolNames(res.Tools); len(got) != 3 {
		t.Fatalf("expected 3 tools, got %d: %v", len(got), got)
	}
	want := []string{"execute_lua", "fetch", "search"}
	names := toolNames(res.Tools)
	for i, w := range want {
		if names[i] != w {
			t.Fatalf("tool[%d] = %q, want %q", i, names[i], w)
		}
	}
}

func TestListToolsRegistryToolNotFound(t *testing.T) {
	reg := &flakyRegistry{
		names: []string{"phantom", "real"},
		tools: map[string]string{"real": "a real tool"},
	}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.ListTools(ctxbg(t), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if got := toolNames(res.Tools); len(got) != 2 || got[0] != "execute_lua" || got[1] != "real" {
		t.Fatalf("expected [execute_lua real], got %v", got)
	}
}

func TestExecuteLuaSchemaIncludesTimeout(t *testing.T) {
	srv := newTestServer(t)
	sess := connect(t, srv)

	res, err := sess.ListTools(ctxbg(t), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	schema := inputSchemaMap(t, res.Tools[0])
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("expected properties map, got %v", schema["properties"])
	}
	if _, ok := props["timeout"]; !ok {
		t.Fatal("execute_lua schema missing timeout property")
	}
}

// --- tools/call execute_lua ---

func TestToolsCallExecute(t *testing.T) {
	srv := newTestServer(t)
	sess := connect(t, srv)

	res, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name:      "execute_lua",
		Arguments: map[string]any{"source": `print("hello from mcp")`},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if got := textResult(t, res); got != "hello from mcp\n" {
		t.Fatalf("text = %q", got)
	}
	if res.IsError {
		t.Fatalf("expected IsError=false, got %+v", res)
	}
}

func TestToolsCallExecuteLuaByNameWithRegistry(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"greet": "say hi"}}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name:      "execute_lua",
		Arguments: map[string]any{"source": `print("hi")`},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if reg.called != "" {
		t.Fatalf("registry should not be invoked for execute_lua, called=%q", reg.called)
	}
	if got := textResult(t, res); got != "hi\n" {
		t.Fatalf("text = %q", got)
	}
}

func TestToolsCallSyntaxError(t *testing.T) {
	srv := newTestServer(t)
	sess := connect(t, srv)

	res, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name:      "execute_lua",
		Arguments: map[string]any{"source": `print("broken`},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected IsError=true, got %+v", res)
	}
}

func TestToolsCallMissingSource(t *testing.T) {
	srv := newTestServer(t)
	sess := connect(t, srv)

	res, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name:      "execute_lua",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected IsError=true for missing source, got %+v", res)
	}
	if got := textResult(t, res); !strings.Contains(got, "source") {
		t.Fatalf("expected error text to mention source, got %q", got)
	}
}

func TestToolsCallTimeout(t *testing.T) {
	srv := newTestServer(t)
	sess := connect(t, srv)

	res, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name: "execute_lua",
		Arguments: map[string]any{
			"source":  `system.execute("sleep 10")`,
			"timeout": 0.1,
		},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected IsError=true for timeout, got %+v", res)
	}
	got := textResult(t, res)
	if !strings.Contains(got, "context deadline exceeded") && !strings.Contains(got, "signal: killed") && !strings.Contains(got, "context canceled") {
		t.Fatalf("expected deadline/killed/canceled error, got %q", got)
	}
}

// --- tools/call registered tools ---

func TestToolsCallByName(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"greet": "say hi"}}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name:      "greet",
		Arguments: map[string]any{"x": "world"},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if reg.called != "greet" {
		t.Fatalf("registry not invoked for greet (called=%q)", reg.called)
	}
	if reg.args["x"] != "world" {
		t.Fatalf("args not forwarded: %v", reg.args)
	}
	if got := textResult(t, res); got != "result:world" {
		t.Fatalf("text = %q", got)
	}
}

func TestToolsCallByNameError(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"boom": "fails"}}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name:      "boom",
		Arguments: map[string]any{},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected IsError=true, got %+v", res)
	}
	if got := textResult(t, res); !strings.Contains(got, "kaboom") {
		t.Fatalf("expected error text to contain kaboom, got %q", got)
	}
}

func TestHandleToolsCallWithRegisteredTool(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"add": "add numbers"}}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name:      "add",
		Arguments: map[string]any{"x": "42"},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if reg.called != "add" {
		t.Fatalf("expected registry called with add, got %q", reg.called)
	}
	if got := textResult(t, res); got != "result:42" {
		t.Fatalf("expected result:42, got %q", got)
	}
}

// Non-string argument values are coerced to strings via fmt %v before reaching
// the registry's map[string]string contract.
func TestToStringMapWithNonStringValues(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"echo": "echoes args"}}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	res, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"x": 42, "y": true},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if reg.args["x"] != "42" || reg.args["y"] != "true" {
		t.Fatalf("expected x=42 y=true, got %v", reg.args)
	}
	if res.IsError {
		t.Fatalf("expected IsError=false, got %+v", res)
	}
}

// An unknown tool name must surface as a call error, not silently run Lua.
func TestToolsCallUnknownTool(t *testing.T) {
	reg := &stubRegistry{descs: map[string]string{"greet": "say hi"}}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	_, err := sess.CallTool(ctxbg(t), &mcp.CallToolParams{
		Name:      "nope",
		Arguments: map[string]any{},
	})
	if err == nil {
		t.Fatal("expected error for unknown tool, got nil")
	}
}

// --- live registry sync ---

func TestRegistryToolLiveSync(t *testing.T) {
	reg := &liveRegistry{descs: map[string]string{"greet": "say hi"}}
	srv := newTestServerWithRegistry(t, reg)
	sess := connect(t, srv)

	// Initially: execute_lua + greet.
	waitForTools(t, sess, []string{"execute_lua", "greet"})

	// Register a new tool and signal; it must appear.
	reg.add("farewell")
	waitForTools(t, sess, []string{"execute_lua", "farewell", "greet"})

	// Remove greet and signal; it must disappear.
	reg.remove("greet")
	waitForTools(t, sess, []string{"execute_lua", "farewell"})
}

// waitForTools polls ListTools until the tool set matches want (sorted), or
// times out (the sync is asynchronous).
func waitForTools(t *testing.T, sess *mcp.ClientSession, want []string) {
	t.Helper()
	sort.Strings(want)
	deadline := time.Now().Add(3 * time.Second)
	for {
		res, err := sess.ListTools(context.Background(), nil)
		if err == nil && equal(toolNames(res.Tools), want) {
			return
		}
		if time.Now().After(deadline) {
			got := "<err>"
			if err == nil {
				got = fmt.Sprintf("%v", toolNames(res.Tools))
			}
			t.Fatalf("waitForTools: want %v, last got %s (err=%v)", want, got, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// --- cancellation ---

// Cancelling the client context of an in-flight execute_lua must terminate the
// call (the Lua VM is bound to the request context). This replaces the removed
// non-standard tools/cancel method.
func TestExecuteLuaCanceledOnClientDisconnect(t *testing.T) {
	srv := newTestServer(t)
	sess := connect(t, srv)

	callCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := sess.CallTool(callCtx, &mcp.CallToolParams{
			Name:      "execute_lua",
			Arguments: map[string]any{"source": `system.execute("sleep 8")`},
		})
		done <- err
	}()

	// Give the script time to start, then disconnect.
	time.Sleep(300 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected the in-flight call to error after cancellation, got nil")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("canceled call did not return within 10s")
	}
}

// --- lifecycle ---

func TestNewServerReturnsValidServer(t *testing.T) {
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if srv.engine == nil {
		t.Fatal("expected non-nil engine")
	}
	if srv.mcpsrv == nil {
		t.Fatal("expected non-nil mcp server")
	}
	if srv.registered == nil {
		t.Fatal("expected non-nil registered map")
	}
	if srv.registry != nil {
		t.Fatal("expected nil registry")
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

// TestMTLSConnection exercises the real mTLS path: the server's built tls.Config
// (client-cert required and verified) is installed on an httptest TLS server,
// and a client presenting a CA-signed cert can call execute_lua, while a client
// without a cert is rejected.
func TestMTLSConnection(t *testing.T) {
	dir := t.TempDir()
	if err := certs.Generate(dir); err != nil {
		t.Fatalf("certs.Generate: %v", err)
	}
	caPEM, err := os.ReadFile(filepath.Join(dir, certs.CAFile))
	if err != nil {
		t.Fatalf("read CA: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("failed to parse CA")
	}

	cfg := config.DefaultConfig()
	cfg.MCP.Path = "/mcp"
	cfg.MCP.MTLS = config.MCPMTLS{
		Enabled:    true,
		CertFile:   filepath.Join(dir, certs.CertFile),
		KeyFile:    filepath.Join(dir, certs.KeyFile),
		CACertFile: filepath.Join(dir, certs.CAFile),
	}
	srv, err := NewServer(cfg, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })

	tlsCfg, err := srv.buildTLSConfig()
	if err != nil {
		t.Fatalf("buildTLSConfig: %v", err)
	}
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS = tlsCfg
	ts.StartTLS()
	t.Cleanup(ts.Close)

	// The generated server cert carries the ClientAuth EKU and is signed by the
	// same CA, so it doubles as a valid client cert for this self-contained test.
	clientCert, err := tls.LoadX509KeyPair(filepath.Join(dir, certs.CertFile), filepath.Join(dir, certs.KeyFile))
	if err != nil {
		t.Fatalf("load client keypair: %v", err)
	}
	trusted := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{
			Certificates: []tls.Certificate{clientCert},
			RootCAs:      pool,
			MinVersion:   tls.VersionTLS12,
		},
	}}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "mtls-test", Version: "0.0.1"}, nil)
	sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: trusted}, nil)
	if err != nil {
		t.Fatalf("mTLS connect: %v", err)
	}
	defer func() { _ = sess.Close() }()

	res, err := sess.CallTool(ctx, &mcp.CallToolParams{
		Name:      "execute_lua",
		Arguments: map[string]any{"source": `print("secure")`},
	})
	if err != nil {
		t.Fatalf("CallTool over mTLS: %v", err)
	}
	if got := textResult(t, res); got != "secure\n" {
		t.Fatalf("text = %q", got)
	}

	// A client without a certificate must be rejected at the TLS handshake.
	rogue := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
	}}
	if _, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: rogue}, nil); err == nil {
		t.Fatal("expected mTLS server to reject a client without a certificate")
	}
}

// --- benchmarks ---

func BenchmarkMCPServerCallTool(b *testing.B) {
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "bench", Version: "0.0.1"}, nil)
	sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = sess.Close() }()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := sess.CallTool(ctx, &mcp.CallToolParams{
			Name:      "execute_lua",
			Arguments: map[string]any{"source": `print(2 + 2)`},
		}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMCPServerListTools(b *testing.B) {
	srv, err := NewServer(config.DefaultConfig(), nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "bench", Version: "0.0.1"}, nil)
	sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = sess.Close() }()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := sess.ListTools(ctx, nil); err != nil {
			b.Fatal(err)
		}
	}
}
