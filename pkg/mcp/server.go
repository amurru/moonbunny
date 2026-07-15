package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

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

type activeExecution struct {
	id     string
	cancel context.CancelFunc
	done   chan struct{}
}

// Server is the MCP (Model Context Protocol) HTTP/SSE server. It exposes the
// embedded Lua engine to AI agents via the tools/call method.
type Server struct {
	cfg              *config.Config
	engine           *lua.Engine
	registry         ToolRegistry
	server           *http.Server
	commands         chan string
	activeExecutions map[string]*activeExecution
	activeMu         sync.Mutex
}

type Command struct {
	ID     json.RawMessage        `json:"id"`
	Method string                 `json:"method"`
	Params map[string]interface{} `json:"params"`
}

func rpcResponse(id json.RawMessage, result interface{}) map[string]interface{} {
	return map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	}
}

func rpcError(id json.RawMessage, code int, message string) map[string]interface{} {
	return map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]interface{}{
			"code":    code,
			"message": message,
		},
	}
}

func NewServer(cfg *config.Config, registry ToolRegistry) (*Server, error) {
	engine, err := lua.NewEngine()
	if err != nil {
		return nil, fmt.Errorf("create lua engine: %w", err)
	}
	engine.RegisterSystemModule()
	engine.RegisterIOModule()
	engine.RegisterNetworkModule()

	return &Server{
		cfg:              cfg,
		engine:           engine,
		registry:         registry,
		commands:         make(chan string, 1000),
		activeExecutions: make(map[string]*activeExecution),
	}, nil
}

// Handler returns the HTTP handler (SSE on /sse, JSON-RPC on /). Exposed so the
// server can be driven by httptest without binding a port.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/sse", s.handleSSE)
	mux.HandleFunc("/", s.handleRPC)
	return mux
}

func (s *Server) Start() error {
	addr := fmt.Sprintf("%s:%d", s.cfg.MCP.Host, s.cfg.MCP.Port)
	s.server = &http.Server{
		Addr:    addr,
		Handler: s.Handler(),
	}

	fmt.Printf("MCP server listening on %s\n", addr)

	go func() {
		if err := s.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Printf("MCP server error: %v\n", err)
		}
	}()

	return nil
}

func (s *Server) Stop() error {
	var err error
	if s.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = s.server.Shutdown(ctx)
	}
	if s.engine != nil {
		s.engine.Close()
	}
	return err
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	_, _ = fmt.Fprintf(w, "event: connected\n")
	flusher.Flush()

	for {
		select {
		case cmd := <-s.commands:
			data, _ := json.Marshal(cmd)
			_, _ = fmt.Fprintf(w, "event: message\n")
			_, _ = fmt.Fprintf(w, "data: %s\n", data)
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var cmd Command
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		resp := rpcError(nil, -32700, "Parse error")
		data, _ := json.Marshal(resp)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}

	response := s.handleCommand(&cmd)
	data, _ := json.Marshal(response)

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleCommand(cmd *Command) map[string]interface{} {
	switch cmd.Method {
	case "initialize":
		return rpcResponse(cmd.ID, map[string]interface{}{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]interface{}{
				"tools":     map[string]interface{}{"listChanged": false},
				"resources": map[string]interface{}{},
				"prompts":   map[string]interface{}{},
			},
			"serverInfo": map[string]interface{}{
				"name":    "moonbunny",
				"version": "0.1.0",
			},
		})
	case "tools/list":
		return rpcResponse(cmd.ID, map[string]interface{}{
			"tools": s.listTools(),
		})
	case "tools/call":
		return rpcResponse(cmd.ID, s.callTool(cmd.Params))
	case "tools/cancel":
		return rpcResponse(cmd.ID, s.cancelTool(cmd.Params))
	default:
		return rpcError(cmd.ID, -32601, "Method not found: "+cmd.Method)
	}
}

// listTools returns the catalog of tools the agent can call: the built-in
// execute_lua tool plus every enabled tool from the registry (if one is wired).
func (s *Server) listTools() []interface{} {
	tools := []interface{}{
		map[string]interface{}{
			"name":        "execute_lua",
			"description": "Execute Lua source code on the embedded VM and return captured output.",
			"inputSchema": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"source": map[string]interface{}{
						"type":        "string",
						"description": "Lua source code to execute.",
					},
					"timeout": map[string]interface{}{
						"type":        "number",
						"description": "Optional execution timeout in seconds. Script is killed if it exceeds this limit.",
					},
				},
				"required": []string{"source"},
			},
		},
	}

	if s.registry != nil {
		for _, name := range s.registry.RegisteredToolNames() {
			desc, inputSchema, ok := s.registry.RegisteredTool(name)
			if !ok {
				continue
			}
			tools = append(tools, map[string]interface{}{
				"name":        name,
				"description": desc,
				"inputSchema": parseInputSchema(inputSchema),
			})
		}
	}

	return tools
}

// parseInputSchema turns a stored JSON Schema string into the object shape MCP
// expects for inputSchema. Falls back to a permissive {"type":"object"} schema
// when the stored value is empty or not valid JSON.
func parseInputSchema(stored string) interface{} {
	if stored != "" {
		var schema map[string]interface{}
		if err := json.Unmarshal([]byte(stored), &schema); err == nil {
			return schema
		}
	}
	return map[string]interface{}{"type": "object"}
}

// callTool runs the tools/call method. A request that names a registered tool
// is routed to the registry; everything else runs inline Lua via the built-in
// execute_lua. The built-in is deliberately not registered, so it always
// reaches the inline path - even when a registry is wired. That is what makes
// execute_lua callable through a standard MCP client, which sends the tool name
// it discovered from tools/list.
//
// Execution errors are returned as a result with isError=true (per MCP);
// missing/invalid parameters are returned as a protocol error. Source and
// timeout may arrive either at the top level of params (legacy callers) or
// nested under "arguments" (standard MCP clients).
func (s *Server) callTool(params map[string]interface{}) map[string]interface{} {
	name, _ := params["name"].(string)

	// A registered tool name is forwarded to the registry. The built-in
	// execute_lua is not registered, so it skips this branch and runs inline.
	if name != "" && s.registry != nil {
		if _, _, ok := s.registry.RegisteredTool(name); ok {
			args := toStringMap(params["arguments"])
			result, err := s.registry.CallRegisteredTool(name, args)
			text := result
			isError := false
			if err != nil {
				text = err.Error()
				isError = true
			}
			return map[string]interface{}{
				"content": []interface{}{
					map[string]interface{}{"type": "text", "text": text},
				},
				"isError": isError,
			}
		}
		if name != "execute_lua" {
			return map[string]interface{}{"error": fmt.Sprintf("tool %q not found", name)}
		}
	}

	// Built-in execute_lua. Source/timeout may be top-level (legacy) or nested
	// under "arguments" (standard MCP).
	args, _ := params["arguments"].(map[string]interface{})
	source := stringParam(params, args, "source")
	if source == "" {
		return map[string]interface{}{"error": "missing or empty 'source' parameter"}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if timeoutSecs := numberParam(params, args, "timeout"); timeoutSecs > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), time.Duration(timeoutSecs*float64(time.Second)))
		defer cancel()
	}

	execID := fmt.Sprintf("mcp-%d", time.Now().UnixNano())
	ae := &activeExecution{id: execID, cancel: cancel, done: make(chan struct{})}
	s.activeMu.Lock()
	s.activeExecutions[execID] = ae
	s.activeMu.Unlock()
	defer func() {
		close(ae.done)
		s.activeMu.Lock()
		delete(s.activeExecutions, execID)
		s.activeMu.Unlock()
	}()

	output, err := s.engine.Execute(ctx, source)
	text := output
	isError := false
	if err != nil {
		text = err.Error()
		isError = true
	}

	return map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{"type": "text", "text": text},
		},
		"isError": isError,
	}
}

// toStringMap coerces an MCP arguments value (a map[string]interface{}) into
// the map[string]string the Lua tool-call path expects. Non-string values are
// formatted with fmt's default %v.
func (s *Server) cancelTool(params map[string]interface{}) map[string]interface{} {
	execID, _ := params["execution_id"].(string)
	if execID == "" {
		return map[string]interface{}{"error": "missing 'execution_id' parameter"}
	}

	s.activeMu.Lock()
	ae, ok := s.activeExecutions[execID]
	s.activeMu.Unlock()

	if !ok {
		return map[string]interface{}{
			"content": []interface{}{
				map[string]interface{}{"type": "text", "text": "execution not found or already completed"},
			},
			"isError": false,
		}
	}

	ae.cancel()
	<-ae.done

	return map[string]interface{}{
		"content": []interface{}{
			map[string]interface{}{"type": "text", "text": "execution cancelled"},
		},
		"isError": false,
	}
}

func toStringMap(v interface{}) map[string]string {
	out := map[string]string{}
	m, ok := v.(map[string]interface{})
	if !ok {
		return out
	}
	for k, val := range m {
		out[k] = fmt.Sprintf("%v", val)
	}
	return out
}

// stringParam reads a string value from the top-level params, falling back to
// the nested arguments map (where standard MCP clients place it). Returns "" if
// absent.
func stringParam(params, args map[string]interface{}, key string) string {
	if v, ok := params[key].(string); ok && v != "" {
		return v
	}
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

// numberParam reads a numeric value from the top-level params, falling back to
// the nested arguments map. Returns 0 when absent or non-numeric.
func numberParam(params, args map[string]interface{}, key string) float64 {
	if v, ok := params[key].(float64); ok {
		return v
	}
	if v, ok := args[key].(float64); ok {
		return v
	}
	return 0
}
