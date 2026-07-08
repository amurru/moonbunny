package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"shodow/moonbunny/pkg/config"
)

type Server struct {
	cfg      *config.Config
	server   *http.Server
	commands chan string
	mu       sync.RWMutex
}

type Command struct {
	ID     string                 `json:"id"`
	Method string                 `json:"method"`
	Params map[string]interface{} `json:"params"`
}

type SSEEvent struct {
	Event string      `json:"event"`
	Data  interface{} `json:"data"`
}

func NewServer(cfg *config.Config) *Server {
	return &Server{
		cfg:      cfg,
		commands: make(chan string, 1000),
	}
}

func (s *Server) Start() error {
	mux := http.NewServeMux()

	mux.HandleFunc("/sse", s.handleSSE)
	mux.HandleFunc("/", s.handleRPC)

	addr := fmt.Sprintf("%s:%d", s.cfg.MCP.Host, s.cfg.MCP.Port)
	s.server = &http.Server{
		Addr:    addr,
		Handler: mux,
	}

	fmt.Printf("MCP server listening on %s\n", addr)

	go s.server.ListenAndServe()

	return nil
}

func (s *Server) Stop() error {
	if s.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.server.Shutdown(ctx)
	}

	return nil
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
			"protocolVersion": "1.0.0",
			"capabilities": map[string]interface{}{
				"tools":     true,
				"resources": true,
				"prompts":   true,
			},
			"serverInfo": map[string]interface{}{
				"name":    "moonbunny",
				"version": "0.1.0",
			},
		}
	case "tools/list":
		return map[string]interface{}{
			"tools": []interface{}{},
		}
	case "tools/call":
		return map[string]interface{}{
			"content": map[string]interface{}{},
			"error":   "not implemented",
		}
	default:
		return map[string]interface{}{
			"error": "unknown method",
		}
	}
}
