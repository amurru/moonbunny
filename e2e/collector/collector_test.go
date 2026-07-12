package main

import (
	"encoding/json"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestCollectorRoundTrip(t *testing.T) {
	c := &Collector{}

	udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("listen udp: %v", err)
	}
	udpAddr := udpConn.LocalAddr().(*net.UDPAddr)
	go func() { _ = c.serveConn(udpConn) }()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	httpBase := "http://" + ln.Addr().String()
	go func() { _ = http.Serve(ln, c.handler()) }()
	t.Cleanup(func() { _ = ln.Close() })

	// Send one JSON datagram.
	payload, _ := json.Marshal(map[string]any{"message": "hello", "level": "info"})
	conn, err := net.DialUDP("udp", nil, udpAddr)
	if err != nil {
		t.Fatalf("dial udp: %v", err)
	}
	if _, err := conn.Write(payload); err != nil {
		t.Fatalf("write udp: %v", err)
	}
	_ = conn.Close()

	var got []map[string]any
	if err := wait(time.Second*2, time.Millisecond*50, func() error {
		resp, err := http.Get(httpBase + "/entries")
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		return json.NewDecoder(resp.Body).Decode(&got)
	}); err != nil {
		t.Fatalf("get entries: %v", err)
	}
	if len(got) == 0 || got[0]["message"] != "hello" {
		t.Fatalf("unexpected entries: %+v", got)
	}

	// DELETE clears.
	req, _ := http.NewRequest(http.MethodDelete, httpBase+"/entries", nil)
	if _, err := http.DefaultClient.Do(req); err != nil {
		t.Fatalf("delete: %v", err)
	}
	resp, err := http.Get(httpBase + "/entries")
	if err != nil {
		t.Fatalf("get after delete: %v", err)
	}
	var after []map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&after)
	_ = resp.Body.Close()
	if len(after) != 0 {
		t.Fatalf("expected cleared, got %+v", after)
	}
}

func wait(timeout, step time.Duration, fn func() error) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if err := fn(); err == nil {
			return nil
		}
		time.Sleep(step)
	}
	return fn()
}
