package main

import (
	"encoding/json"
	"net"
	"net/http"
	"sync"
)

// Collector receives UDP datagrams (one JSON log entry each) and exposes them
// over HTTP for the e2e tester to assert on.
type Collector struct {
	mu      sync.Mutex
	entries []json.RawMessage
}

func (c *Collector) add(raw []byte) {
	cp := make([]byte, len(raw))
	copy(cp, raw)
	c.mu.Lock()
	c.entries = append(c.entries, cp)
	c.mu.Unlock()
}

func (c *Collector) snapshot() []json.RawMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]json.RawMessage, len(c.entries))
	copy(out, c.entries)
	return out
}

func (c *Collector) clear() {
	c.mu.Lock()
	c.entries = nil
	c.mu.Unlock()
}

func (c *Collector) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/entries", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(c.snapshot())
		case http.MethodDelete:
			c.clear()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return mux
}

func (c *Collector) serveConn(conn *net.UDPConn) error {
	defer func() { _ = conn.Close() }()
	buf := make([]byte, 65535)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return err
		}
		c.add(buf[:n])
	}
}

func (c *Collector) listenUDP(addr string) error {
	a, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp", a)
	if err != nil {
		return err
	}
	return c.serveConn(conn)
}
