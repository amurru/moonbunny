package lua

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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

func TestFileOpCounterBreaches(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	e.RegisterIOModule()
	enf := NewEnforcement(Limits{MaxFileOps: 3})
	ctx := WithEnforcement(context.Background(), enf)
	_, err = e.Execute(ctx, `for i=1,10 do io.exists("/") end`)
	if err == nil {
		t.Fatal("expected breach error, got nil")
	}
	if !enf.Breached() || !strings.Contains(enf.Reason(), "max_file_operations") {
		t.Fatalf("breach not recorded: breached=%v reason=%q", enf.Breached(), enf.Reason())
	}
}

func TestCounterIsolationPerExecution(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	e.RegisterIOModule()

	// First execution with a tight limit breaches.
	enf1 := NewEnforcement(Limits{MaxFileOps: 1})
	if _, err := e.Execute(WithEnforcement(context.Background(), enf1), `io.exists("/"); io.exists("/")`); err == nil {
		t.Fatal("expected first execution to breach")
	}
	if !enf1.Breached() {
		t.Fatal("first execution should have breached")
	}

	// A fresh enforcement for the next execution starts clean (state is
	// per-context, not carried on the shared LState).
	enf2 := NewEnforcement(Limits{MaxFileOps: 100})
	if _, err := e.Execute(WithEnforcement(context.Background(), enf2), `io.exists("/")`); err != nil || enf2.Breached() {
		t.Fatalf("second execution should be clean: err=%v breached=%v", err, enf2.Breached())
	}
}

// runUnderPCall invokes f as a Lua function under a protected call so a
// L.RaiseError inside it surfaces as a returned error (the same path the engine
// takes via DoString/PCall) rather than a panic.
func runUnderPCall(L *lua.LState, f func(*lua.LState) int) error {
	L.Push(L.NewFunction(f))
	return L.PCall(0, 0, nil)
}

func TestCheckFSAllowsAndDenies(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	dir := t.TempDir()
	enf := NewEnforcement(Limits{RestrictFS: true, FSAllow: []string{dir}})
	L.SetContext(WithEnforcement(context.Background(), enf))

	// Inside allowlist: no error, no breach.
	inside := filepath.Join(dir, "ok.txt")
	if err := runUnderPCall(L, func(L *lua.LState) int { checkFS(L, inside); return 0 }); err != nil {
		t.Fatalf("inside path should be allowed: %v", err)
	}
	if enf.Breached() {
		t.Fatal("inside path should not breach")
	}

	// Outside allowlist: error + breach.
	if err := runUnderPCall(L, func(L *lua.LState) int { checkFS(L, "/etc/hosts"); return 0 }); err == nil {
		t.Fatal("expected error for outside path")
	}
	if !enf.Breached() || !strings.Contains(enf.Reason(), "filesystem access denied") {
		t.Fatalf("expected fs breach: breached=%v reason=%q", enf.Breached(), enf.Reason())
	}
}

func TestCheckNetDeniesWhenRestricted(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	enf := NewEnforcement(Limits{RestrictNet: true})
	L.SetContext(WithEnforcement(context.Background(), enf))
	err := runUnderPCall(L, func(L *lua.LState) int { checkNet(L); return 0 })
	if err == nil || !enf.Breached() || !strings.Contains(enf.Reason(), "network access denied") {
		t.Fatalf("expected net breach: err=%v breached=%v reason=%q", err, enf.Breached(), enf.Reason())
	}
}

func TestCheckNoOpWithoutEnforcement(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	// No enforcement in context: both checks must be no-ops.
	err := runUnderPCall(L, func(L *lua.LState) int { checkNet(L); checkFS(L, "/x"); return 0 })
	if err != nil {
		t.Fatalf("checks should be no-op without enforcement: %v", err)
	}
}

func TestApplyDropGlobalsRestores(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	L.SetGlobal("debug", lua.LString("SENTINEL"))

	restore := applyDropGlobals(L, []string{"debug"})
	if v := L.GetGlobal("debug"); v != lua.LNil {
		t.Fatalf("debug should be nil during run, got %v", v)
	}
	restore()
	if v := L.GetGlobal("debug"); v != lua.LString("SENTINEL") {
		t.Fatalf("debug should be restored after run, got %v", v)
	}

	// Empty names -> no-op closure, nothing changes.
	noop := applyDropGlobals(L, nil)
	noop()
	if v := L.GetGlobal("debug"); v != lua.LString("SENTINEL") {
		t.Fatalf("debug should still be present after no-op drop, got %v", v)
	}
}

func TestEngineFSRestrictionDenies(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	e.RegisterIOModule()
	dir := t.TempDir()
	enf := NewEnforcement(Limits{RestrictFS: true, FSAllow: []string{dir}})
	// /etc/hosts is outside the allowlist -> denied before os.Stat runs.
	_, err = e.Execute(WithEnforcement(context.Background(), enf),
		fmt.Sprintf("io.exists(%q)", "/etc/hosts"))
	if err == nil {
		t.Fatal("expected fs denial error for off-allowlist path")
	}
	if !enf.Breached() || !strings.Contains(enf.Reason(), "filesystem access denied") {
		t.Fatalf("expected fs breach: breached=%v reason=%q", enf.Breached(), enf.Reason())
	}
}

func TestEngineFSRestrictionAllowsAllowlisted(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	e.RegisterIOModule()
	dir := t.TempDir()
	target := filepath.Join(dir, "inside.txt")
	if err := os.WriteFile(target, []byte("ok"), 0644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	enf := NewEnforcement(Limits{RestrictFS: true, FSAllow: []string{dir}})
	out, err := e.Execute(WithEnforcement(context.Background(), enf),
		fmt.Sprintf("print(io.read(%q))", target))
	if err != nil {
		t.Fatalf("allowlisted read should succeed: %v", err)
	}
	if !strings.Contains(out, "ok") {
		t.Fatalf("expected to read fixture content, got %q", out)
	}
	if enf.Breached() {
		t.Fatal("allowlisted read should not breach")
	}
}

func TestEngineNetRestrictionDenies(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	e.RegisterNetworkModule()
	enf := NewEnforcement(Limits{RestrictNet: true})
	// Denied before any nslookup subprocess runs.
	_, err = e.Execute(WithEnforcement(context.Background(), enf),
		`network.dns_lookup("localhost")`)
	if err == nil {
		t.Fatal("expected net denial error")
	}
	if !enf.Breached() || !strings.Contains(enf.Reason(), "network access denied") {
		t.Fatalf("expected net breach: breached=%v reason=%q", enf.Breached(), enf.Reason())
	}
}

// TestEngineFSSymlinkInsideAllowlistDenied guards the symlink-resolution fix:
// a symlink whose path is inside the allowlist but whose target is outside
// must be denied (EvalSymlinks resolves the target before the prefix compare).
func TestEngineFSSymlinkInsideAllowlistDenied(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	e.RegisterIOModule()

	dir := t.TempDir() // allowlist root
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("SECRET"), 0644); err != nil {
		t.Fatalf("write secret: %v", err)
	}
	lnk := filepath.Join(dir, "lnk")
	if err := os.Symlink(secret, lnk); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	enf := NewEnforcement(Limits{RestrictFS: true, FSAllow: []string{dir}})
	_, err = e.Execute(WithEnforcement(context.Background(), enf),
		fmt.Sprintf("print(io.read(%q))", lnk))
	if err == nil {
		t.Fatal("expected symlink pointing outside the allowlist to be denied")
	}
	if !enf.Breached() || !strings.Contains(enf.Reason(), "filesystem access denied") {
		t.Fatalf("expected fs breach via symlink: breached=%v reason=%q", enf.Breached(), enf.Reason())
	}
}

// TestEngineFSRestrictionDeniesWrite exercises the writeFile callback's check
// (not just io.read/io.exists), guarding against a refactor that drops it.
func TestEngineFSRestrictionDeniesWrite(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	e.RegisterIOModule()
	dir := t.TempDir()
	outside := filepath.Join(dir, "..", "out.txt") // resolves outside the allowlist
	enf := NewEnforcement(Limits{RestrictFS: true, FSAllow: []string{dir}})
	_, err = e.Execute(WithEnforcement(context.Background(), enf),
		fmt.Sprintf("io.write(%q, 'x')", outside))
	if err == nil || !enf.Breached() {
		t.Fatalf("expected write denial: err=%v breached=%v", err, enf.Breached())
	}
}

func TestEngineDropGlobalsForExecution(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	// debug is opened by default (OpenLibs). Drop it for one execution only.
	enf := NewEnforcement(Limits{DropGlobals: []string{"debug"}})
	out, err := e.Execute(WithEnforcement(context.Background(), enf),
		`print(tostring(debug))`)
	if err != nil {
		t.Fatalf("sandboxed exec err: %v", err)
	}
	if !strings.Contains(out, "nil") {
		t.Fatalf("debug should be nil during sandboxed run, got %q", out)
	}

	// A subsequent unbound execution must see debug restored (not nil).
	out2, err := e.Execute(context.Background(), `print(tostring(debug == nil))`)
	if err != nil {
		t.Fatalf("follow-up exec err: %v", err)
	}
	if strings.TrimSpace(out2) == "true" {
		t.Fatalf("debug should be restored after sandboxed run, got %q", out2)
	}
}

func TestEngineDropGlobalsRestoredAfterError(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer e.Close()
	enf := NewEnforcement(Limits{DropGlobals: []string{"debug"}})
	// Script raises mid-run; the deferred restore must still fire.
	if _, err := e.Execute(WithEnforcement(context.Background(), enf), `error("boom")`); err == nil {
		t.Fatal("expected error from error()")
	}
	out, err := e.Execute(context.Background(), `print(tostring(debug == nil))`)
	if err != nil {
		t.Fatalf("follow-up exec err: %v", err)
	}
	if strings.TrimSpace(out) == "true" {
		t.Fatalf("debug should be restored after errored sandboxed run, got %q", out)
	}
}
