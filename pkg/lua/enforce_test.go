package lua

import (
	"context"
	"strings"
	"testing"
	"time"

	lua "github.com/yuin/gopher-lua"
)

func TestEnforcementNoOpWhenAbsent(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	e.RegisterIOModule()
	// No enforcement in the context -> the script runs unrestricted.
	if _, err := e.Execute(context.Background(), `for i=1,5 do io.exists("/") end`); err != nil {
		t.Fatalf("unexpected error without enforcement: %v", err)
	}
}

func TestNetOpChargeUnderPCall(t *testing.T) {
	// Exercise the network counter in isolation (no real curl/network).
	L := lua.NewState()
	defer L.Close()
	enf := NewEnforcement(Limits{MaxNetOps: 1})
	L.SetContext(WithEnforcement(context.Background(), enf))
	fn := func(L *lua.LState) int { chargeNetOps(L); return 0 }

	L.Push(L.NewFunction(fn))
	if err := L.PCall(0, 0, nil); err != nil { // netOps=1, within limit
		t.Fatalf("first charge should pass: %v", err)
	}
	L.Push(L.NewFunction(fn))
	err := L.PCall(0, 0, nil) // netOps=2 > 1 -> breach
	if err == nil || !enf.Breached() ||
		!strings.Contains(enf.Reason(), "max_network_connections") {
		t.Fatalf("expected net breach: err=%v breached=%v reason=%q", err, enf.Breached(), enf.Reason())
	}
}

func TestTimeoutInterruptsCPULoop(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	// gopher-lua's context-aware main loop polls ctx.Done() per instruction, so
	// a pure CPU loop is interrupted when the deadline fires.
	if _, err := e.Execute(ctx, `while true do end`); err == nil {
		t.Fatal("expected timeout error for CPU loop, got nil")
	}
}
