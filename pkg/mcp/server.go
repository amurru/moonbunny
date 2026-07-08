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

// Server is the MCP (Model Context Protocol) HTTP/SSE server. It exposes the
// embedded Lua engine to AI agents via the tools/call method.
type Server struct {
	cfg      *config.Config
	engine   *lua.Engine
	server   *http.Server
	commands chan string
	mu       sync.RWMutex
}

type Command struct {
	ID     string                 `json:"id"`
	Method string                 `json:"method"`
	Params map[string]interface{} `json:"params"`
}

func NewServer(cfg *config.Config) (*Server, error) {
	engine, err := lua.NewEngine()
	if err != nil {
		return nil, fmt.Errorf("create lua engine: %w", err)
	}
	engine.RegisterSystemModule()
	engine.RegisterIOModule()
	engine.RegisterNetworkModule()

	return &Server{
		cfg:      cfg,
		engine:   engine,
		commands: make(chan string, 1000),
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

	go s.server.ListenAndServe()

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

	fmt.Fprintf(w, "event: connected\n")
	flusher.Flush()

	id := r.URL.Query().Get("id")
	if id == "" {
		id = "default"
	}

	for {
		select {
		case cmd := <-s.commands:
			data, _ := json.Marshal(cmd)
			fmt.Fprintf(w, "event: message\n")
			fmt.Fprintf(w, "data: %s\n", data)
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
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	response := s.handleCommand(&cmd)
	data, _ := json.Marshal(response)

	w.WriteHeader(http.StatusOK)
	w.Write(data)
}

func (s *Server) handleCommand(cmd *Command) map[string]interface{} {
	switch cmd.Method {
	case "initialize":
		return map[string]interface{}{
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
		}
	case "tools/list":
		return map[string]interface{}{
			"tools": s.listTools(),
		}
	case "tools/call":
		return s.callTool(cmd.Params)
	default:
		return map[string]interface{}{"error": "unknown method: " + cmd.Method}
	}
}

// listTools returns the catalog of tools the agent can call.
func (s *Server) listTools() []interface{} {
	return []interface{}{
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
				},
				"required": []string{"source"},
			},
		},
	}
}

// callTool runs the tools/call method. Execution errors are returned as a
// result with isError=true (per MCP); missing/invalid parameters are returned
// as a protocol error.
func (s *Server) callTool(params map[string]interface{}) map[string]interface{} {
	source, _ := params["source"].(string)
	if source == "" {
		return map[string]interface{}{"error": "missing or empty 'source' parameter"}
	}

	output, err := s.engine.Execute(source)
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
