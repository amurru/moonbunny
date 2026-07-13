package grpc

import (
	"context"
	"net"
	"sync"
	"time"

	"google.golang.org/grpc/peer"
)

type ClientInfo struct {
	ID          string
	Address     string
	UserAgent   string
	ConnectedAt time.Time
	LastActive  time.Time
	IsConnected bool
	Metadata    map[string]string
}

type ClientTracker struct {
	mu      sync.RWMutex
	clients map[string]*ClientInfo
}

func NewClientTracker() *ClientTracker {
	return &ClientTracker{
		clients: make(map[string]*ClientInfo),
	}
}

func (t *ClientTracker) TrackClient(ctx context.Context, id string, userAgent string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	p, ok := peer.FromContext(ctx)
	if !ok {
		return
	}

	addr, _, err := net.SplitHostPort(p.Addr.String())
	if err != nil {
		addr = p.Addr.String()
	}

	now := time.Now()
	if client, exists := t.clients[addr]; exists {
		client.LastActive = now
		client.IsConnected = true
		if id != "" {
			client.ID = id
		}
		if userAgent != "" {
			client.UserAgent = userAgent
		}
	} else {
		t.clients[addr] = &ClientInfo{
			ID:          id,
			Address:     addr,
			UserAgent:   userAgent,
			ConnectedAt: now,
			LastActive:  now,
			IsConnected: true,
			Metadata:    make(map[string]string),
		}
	}
}

func (t *ClientTracker) MarkDisconnected(addr string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if client, exists := t.clients[addr]; exists {
		client.IsConnected = false
	}
}

func (t *ClientTracker) ListClients(connectedOnly bool, filter string) []*ClientInfo {
	t.mu.RLock()
	defer t.mu.RUnlock()

	var result []*ClientInfo
	for _, client := range t.clients {
		if connectedOnly && !client.IsConnected {
			continue
		}
		if filter != "" {
			if client.Address != filter && client.UserAgent != filter && client.ID != filter {
				continue
			}
		}
		result = append(result, client)
	}
	return result
}

func (t *ClientTracker) GetClient(addr string) *ClientInfo {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.clients[addr]
}
