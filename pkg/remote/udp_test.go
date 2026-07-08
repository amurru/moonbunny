package remote

import "testing"

func TestNormalizeEndpoint(t *testing.T) {
	cases := map[string]string{
		"udp://127.0.0.1:5140": "127.0.0.1:5140",
		"127.0.0.1:5140":       "127.0.0.1:5140",
		"  udp://h:1  ":        "h:1",
		"":                     "",
	}
	for in, want := range cases {
		if got := NormalizeEndpoint(in); got != want {
			t.Errorf("NormalizeEndpoint(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewRemoteLoggerFromConfigDisabled(t *testing.T) {
	l, err := NewRemoteLoggerFromConfig(false, "udp://127.0.0.1:5140")
	if err != nil || l != nil {
		t.Fatal("expected nil logger when disabled")
	}
	l, err = NewRemoteLoggerFromConfig(true, "")
	if err != nil || l != nil {
		t.Fatal("expected nil logger when endpoint empty")
	}
}

func TestRemoteLoggerFireAndForget(t *testing.T) {
	// UDP dial succeeds even with no listener (connectionless). The point of
	// this test is that creating, logging, and stopping never blocks.
	l, err := NewRemoteLogger("udp://127.0.0.1:9")
	if err != nil {
		t.Fatalf("NewRemoteLogger: %v", err)
	}
	l.Start()
	l.Info("test message", map[string]interface{}{"k": "v"})
	l.Stop()
}
