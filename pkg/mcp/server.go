// Package mcp implements moonbunny's MCP (Model Context Protocol) server. It
// exposes the embedded Lua engine and the gRPC server's registered tool
// catalog to AI agents over the Streamable HTTP transport (protocol revisions
// 2025-03-26 and later), with optional mutual TLS.
//
// Transport, session lifecycle, JSON-RPC dispatch and the protocol-version
// handshake are provided by the official Go MCP SDK
// (github.com/modelcontextprotocol/go-sdk). Moonbunny supplies the Lua
// execution behind the built-in execute_lua tool and bridges the gRPC
// ToolRegistry so MCP advertises and invokes the same tools the gRPC
// ToolRegistryService exposes.
package mcp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"shodow/moonbunny/pkg/config"
	"shodow/moonbunny/pkg/lua"
)

// ToolRegistry is an in-process source of registered Lua tools. It is
// implemented by the gRPC server (pkg/grpc.Server) and injected at
// construction so MCP can advertise and invoke the same tool catalog the gRPC
// ToolRegistryService exposes. A nil registry means only the built-in
// execute_lua tool is advertised. The interface uses primitive types only, so
// this package does not need to depend on gRPC or proto types.
type ToolRegistry interface {
	RegisteredToolNames() []string
	RegisteredTool(name string) (description, inputSchema string, ok bool)
	CallRegisteredTool(name string, args map[string]string) (result string, err error)
}

// ToolRegistryChangeNotifier is an optional capability of a ToolRegistry. When
// the registry implements it, the MCP server subscribes and re-syncs its tool
// list live (AddTool/RemoveTools) as tools are registered or removed, instead
// of only reflecting changes on the next tools/list call. pkg/grpc.Server
// implements this via its NotifyToolChanges method.
type ToolRegistryChangeNotifier interface {
	NotifyToolChanges() (changes <-chan struct{}, cancel func())
}

// Server is the MCP Streamable HTTP server. It exposes the embedded Lua engine
// (via the built-in execute_lua tool) plus any tools sourced from a wired
// ToolRegistry.
type Server struct {
	cfg      *config.Config
	engine   *lua.Engine
	registry ToolRegistry

	mcpsrv  *mcp.Server
	handler http.Handler
	httpSrv *http.Server

	// cancelSub unsubscribes from registry change notifications; nil when the
	// registry does not support live notifications.
	cancelSub func()

	regMu      sync.Mutex
	registered map[string]struct{} // registry tool names currently added to mcpsrv
}

// executeLuaInputSchema is advertised for the built-in execute_lua tool.
var executeLuaInputSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "source": { "type": "string", "description": "Lua source code to execute." },
    "timeout": { "type": "number", "description": "Optional execution timeout in seconds. Script is killed if it exceeds this limit." }
  },
  "required": ["source"]
}`)

// NewServer builds an MCP server backed by a fresh embedded Lua VM. The
// built-in execute_lua tool is always registered; if registry is non-nil its
// tools are advertised too, and kept in sync live when the registry implements
// ToolRegistryChangeNotifier.
func NewServer(cfg *config.Config, registry ToolRegistry) (*Server, error) {
	engine, err := lua.NewEngine()
	if err != nil {
		return nil, fmt.Errorf("create lua engine: %w", err)
	}
	engine.RegisterSystemModule()
	engine.RegisterIOModule()
	engine.RegisterNetworkModule()

	s := &Server{
		cfg:        cfg,
		engine:     engine,
		registry:   registry,
		mcpsrv:     mcp.NewServer(&mcp.Implementation{Name: "moonbunny", Version: "0.1.0"}, nil),
		registered: make(map[string]struct{}),
	}

	// Built-in execute_lua. Always present; never part of the registry, so the
	// sync loop never touches it.
	s.registerExecuteLuaTool()

	// Seed the current registry tools, then keep them in sync if supported.
	s.syncRegistryTools()
	if notifier, ok := registry.(ToolRegistryChangeNotifier); ok && notifier != nil {
		changes, cancel := notifier.NotifyToolChanges()
		s.cancelSub = cancel
		go s.watchRegistryChanges(changes)
	}

	return s, nil
}

func (s *Server) registerExecuteLuaTool() {
	s.mcpsrv.AddTool(&mcp.Tool{
		Name:        "execute_lua",
		Description: "Execute Lua source code on the embedded VM and return captured output.",
		InputSchema: executeLuaInputSchema,
	}, s.executeLua)
}

// executeLua runs Lua source on the embedded VM. Source and an optional timeout
// (seconds) are read from the tool arguments. The VM is bound to the request
// context, so cancelling the request (client disconnect / session DELETE)
// kills the running script. Execution errors are returned as MCP results with
// IsError=true so the agent can see them and self-correct.
func (s *Server) executeLua(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var args struct {
		Source  string  `json:"source"`
		Timeout float64 `json:"timeout"`
	}
	if len(req.Params.Arguments) > 0 {
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf("invalid arguments: %v", err)}},
				IsError: true,
			}, nil
		}
	}
	if args.Source == "" {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "missing or empty 'source' parameter"}},
			IsError: true,
		}, nil
	}

	execCtx, cancel := context.WithCancel(ctx)
	if args.Timeout > 0 {
		execCtx, cancel = context.WithTimeout(ctx, time.Duration(args.Timeout*float64(time.Second)))
	}
	defer cancel()

	output, err := s.engine.Execute(execCtx, args.Source)
	if err != nil {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
			IsError: true,
		}, nil
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: output}},
	}, nil
}

// syncRegistryTools reconciles the SDK server's tool set with the current
// registry snapshot by diffing: add tools present in the registry but not yet
// registered locally, and remove locally-registered tools that have vanished
// from the registry. execute_lua is never touched (it is not a registry tool).
func (s *Server) syncRegistryTools() {
	if s.registry == nil {
		return
	}
	s.regMu.Lock()
	defer s.regMu.Unlock()

	want := make(map[string]struct{})
	for _, name := range s.registry.RegisteredToolNames() {
		want[name] = struct{}{}
	}

	for name := range want {
		if _, exists := s.registered[name]; exists {
			continue
		}
		desc, inputSchema, ok := s.registry.RegisteredTool(name)
		if !ok {
			continue // raced: gone before we could add it
		}
		s.mcpsrv.AddTool(s.buildRegistryTool(name, desc, inputSchema), s.makeRegistryToolHandler(name))
		s.registered[name] = struct{}{}
	}
	for name := range s.registered {
		if _, exists := want[name]; exists {
			continue
		}
		s.mcpsrv.RemoveTools(name)
		delete(s.registered, name)
	}
}

// watchRegistryChanges re-syncs the tool set each time the registry signals a
// possible change. Exits when the changes channel is closed (on Stop).
func (s *Server) watchRegistryChanges(changes <-chan struct{}) {
	for range changes {
		s.syncRegistryTools()
	}
}

func (s *Server) buildRegistryTool(name, description, inputSchema string) *mcp.Tool {
	schema := json.RawMessage(`{"type":"object"}`)
	if inputSchema != "" {
		// Use the stored schema only if it parses; otherwise fall back.
		var probe map[string]any
		if json.Unmarshal([]byte(inputSchema), &probe) == nil {
			schema = json.RawMessage(inputSchema)
		}
	}
	return &mcp.Tool{
		Name:        name,
		Description: description,
		InputSchema: schema,
	}
}

// makeRegistryToolHandler returns a tool handler that forwards a call to the
// registry. Arguments are coerced to map[string]string (the registry's typed
// contract). Errors are returned as MCP results with IsError=true.
func (s *Server) makeRegistryToolHandler(name string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := toStringMap(req.Params.Arguments)
		out, err := s.registry.CallRegisteredTool(name, args)
		if err != nil {
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
				IsError: true,
			}, nil
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: out}},
		}, nil
	}
}

// toStringMap coerces the raw MCP arguments object into the map[string]string
// the Lua tool-call path expects. Non-string values use fmt's default %v.
func toStringMap(raw json.RawMessage) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return out
	}
	for k, v := range m {
		out[k] = fmt.Sprintf("%v", v)
	}
	return out
}

// Handler returns the HTTP handler exposing the Streamable HTTP transport at
// the configured MCP path (default "/mcp"). Exposed so tests can drive the
// server with httptest without binding a port.
func (s *Server) Handler() http.Handler {
	if s.handler != nil {
		return s.handler
	}
	path := s.cfg.MCP.Path
	if path == "" {
		path = "/mcp"
	}
	opts := &mcp.StreamableHTTPOptions{
		SessionTimeout: 5 * time.Minute,
		// The SDK enables DNS-rebinding protection by default, which rejects
		// non-localhost Host headers. That is correct for loopback servers but
		// would reject legitimate requests when the server is bound to a real
		// interface; in that case we disable it and rely on mTLS for trust.
		DisableLocalhostProtection: !isLoopbackHost(s.cfg.MCP.Host),
	}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.mcpsrv }, opts)
	mux := http.NewServeMux()
	mux.Handle(path, h)
	mux.Handle(path+"/", h)
	s.handler = mux
	return mux
}

// Start brings up the Streamable HTTP server, with optional mTLS. It returns
// once the server is bound; serving continues in a background goroutine until
// Stop.
func (s *Server) Start() error {
	addr := fmt.Sprintf("%s:%d", s.cfg.MCP.Host, s.cfg.MCP.Port)
	s.httpSrv = &http.Server{
		Addr:    addr,
		Handler: s.Handler(),
	}

	mtlsEnabled := s.cfg.MCP != nil && s.cfg.MCP.MTLS.Enabled
	if mtlsEnabled {
		tlsCfg, err := s.buildTLSConfig()
		if err != nil {
			return err
		}
		s.httpSrv.TLSConfig = tlsCfg
		fmt.Printf("MCP server listening on %s (mtls=on)\n", addr)
		go func() {
			if err := s.httpSrv.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
				fmt.Printf("MCP server error: %v\n", err)
			}
		}()
	} else {
		fmt.Printf("MCP server listening on %s (mtls=off)\n", addr)
		go func() {
			if err := s.httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				fmt.Printf("MCP server error: %v\n", err)
			}
		}()
	}
	return nil
}

// buildTLSConfig loads the server keypair and CA pool from cfg.MCP.MTLS and
// returns a *tls.Config that requires and verifies client certificates. This
// mirrors the gRPC server's mTLS wiring (pkg/grpc transportCredentials).
func (s *Server) buildTLSConfig() (*tls.Config, error) {
	m := s.cfg.MCP.MTLS
	cert, err := tls.LoadX509KeyPair(m.CertFile, m.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("load MCP server keypair: %w", err)
	}
	caPEM, err := os.ReadFile(m.CACertFile)
	if err != nil {
		return nil, fmt.Errorf("read MCP CA cert: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("failed to parse MCP CA cert %s", m.CACertFile)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
		MinVersion:   tls.VersionTLS12,
	}, nil
}

// Stop unsubscribes from registry notifications, shuts down the HTTP server,
// and closes the embedded Lua VM.
func (s *Server) Stop() error {
	if s.cancelSub != nil {
		s.cancelSub()
	}
	var err error
	if s.httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = s.httpSrv.Shutdown(ctx)
	}
	if s.engine != nil {
		s.engine.Close()
	}
	return err
}

// isLoopbackHost reports whether host names or addresses a loopback interface.
// An empty host (all interfaces) is treated as non-loopback so the safer
// default DNS-rebinding protection stays enabled.
func isLoopbackHost(host string) bool {
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return host == "localhost"
}
