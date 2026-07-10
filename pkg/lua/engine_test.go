package lua

import (
	"context"
	"testing"
)

func TestExecuteCapturesPrint(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	out, err := e.Execute(context.Background(), `print("hello") print("world")`)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out != "hello\nworld\n" {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestExecuteSyntaxError(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	if _, err := e.Execute(context.Background(), `print("missing paren`); err == nil {
		t.Fatal("expected syntax error")
	}
}

func TestValidate(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	if err := e.Validate(`print("ok")`); err != nil {
		t.Fatalf("valid code failed validate: %v", err)
	}
	if err := e.Validate(`function broken(`); err == nil {
		t.Fatal("expected syntax error")
	}
}

func TestCallFunction(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	src := `function greet(name) return "hi " .. name end`
	out, err := e.CallFunction(context.Background(), src, "greet", []string{"world"})
	if err != nil {
		t.Fatalf("CallFunction: %v", err)
	}
	if out != "hi world" {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestCallFunctionMissing(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	if _, err := e.CallFunction(context.Background(), `x = 1`, "nope", nil); err == nil {
		t.Fatal("expected error for missing function")
	}
}

func TestCallFunctionTable(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	src := `function greet(t) return "hi " .. t.name .. " from " .. t.city end`
	out, err := e.CallFunctionTable(context.Background(), src, "greet", map[string]string{"name": "world", "city": "berlin"})
	if err != nil {
		t.Fatalf("CallFunctionTable: %v", err)
	}
	if out != "hi world from berlin" {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestCallFunctionTableMissing(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	if _, err := e.CallFunctionTable(context.Background(), `x = 1`, "nope", map[string]string{"a": "b"}); err == nil {
		t.Fatal("expected error for missing function")
	}
}

func TestCallFunctionTableCapturesPrint(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	src := `function log(t) print("running " .. t.id) return "done" end`
	out, err := e.CallFunctionTable(context.Background(), src, "log", map[string]string{"id": "42"})
	if err != nil {
		t.Fatalf("CallFunctionTable: %v", err)
	}
	// Return value is concatenated ahead of captured print output.
	if out != "donerunning 42\n" {
		t.Fatalf("unexpected output %q", out)
	}
}

func TestSetGetGlobal(t *testing.T) {
	e, _ := NewEngine()
	defer e.Close()
	e.SetGlobal("token", "secret")
	v, ok := e.GetGlobal("token")
	if !ok || v != "secret" {
		t.Fatalf("global round-trip failed: %q ok=%v", v, ok)
	}
}
