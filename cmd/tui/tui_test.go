package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"google.golang.org/protobuf/types/known/durationpb"

	pb "shodow/moonbunny/proto"
)

func TestJoinArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"a", []string{"a"}},
		{"a, b, c", []string{"a", "b", "c"}},
		{" a ,, b ,", []string{"a", "b"}},
	}
	for _, c := range cases {
		got := joinArgs(c.in)
		if len(got) != len(c.want) {
			t.Fatalf("joinArgs(%q) = %v, want %v", c.in, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("joinArgs(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

func TestTruncate(t *testing.T) {
	if truncate("hello", 10) != "hello" {
		t.Fatal("truncate should leave short strings unchanged")
	}
	if got := truncate("hello", 4); got != "hel…" {
		t.Fatalf("truncate(hello,4) = %q", got)
	}
	if truncate("hello", 0) != "" {
		t.Fatal("truncate with n=0 should be empty")
	}
}

func TestFormatDuration(t *testing.T) {
	if formatDuration(nil) != "-" {
		t.Fatal("nil duration should render -")
	}
	if got := formatDuration(durationpb.New(500 * time.Millisecond)); got != "500ms" {
		t.Fatalf("500ms -> %q", got)
	}
	if got := formatDuration(durationpb.New(2500 * time.Millisecond)); got != "2.50s" {
		t.Fatalf("2.5s -> %q", got)
	}
	if got := formatDuration(durationpb.New(125 * time.Second)); got != "2m 5s" {
		t.Fatalf("125s -> %q", got)
	}
}

func TestConfirmStateTransitions(t *testing.T) {
	var c confirmState
	if c.active() {
		t.Fatal("zero confirmState should be inactive")
	}

	ran := false
	c = c.ask("destroy?", func() tea.Cmd {
		ran = true
		return nil
	})
	if !c.active() {
		t.Fatal("ask should activate the prompt")
	}

	next, cmd := c.accept()
	if cmd != nil {
		t.Fatalf("expected nil cmd, got %v", cmd)
	}
	if !ran {
		t.Fatal("accept should run the action")
	}
	if next.active() {
		t.Fatal("accept should clear the prompt")
	}

	// dismiss path
	c = c.ask("again?", func() tea.Cmd { return nil })
	c = c.dismiss()
	if c.active() {
		t.Fatal("dismiss should clear the prompt")
	}
}

func TestExecStatusShort(t *testing.T) {
	cases := map[pb.ExecutionStatus]string{
		pb.ExecutionStatus_EXECUTION_STATUS_RUNNING:   "RUNNING",
		pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED: "DONE",
		pb.ExecutionStatus_EXECUTION_STATUS_FAILED:    "FAILED",
		pb.ExecutionStatus_EXECUTION_STATUS_CANCELLED: "CANCELLED",
		pb.ExecutionStatus_EXECUTION_STATUS_TIMEOUT:   "TIMEOUT",
		pb.ExecutionStatus_EXECUTION_STATUS_PENDING:   "PENDING",
	}
	for s, want := range cases {
		if got := execStatusShort(s); got != want {
			t.Fatalf("execStatusShort(%v) = %q, want %q", s, got, want)
		}
	}
}

func TestBoolMark(t *testing.T) {
	if boolMark(true) != "yes" || boolMark(false) != "no" {
		t.Fatal("boolMark mismatch")
	}
}

func TestExecBuildRequest(t *testing.T) {
	m := newExecModel(nil, nil)

	// Inline source, no function -> streamable whole-script run.
	m.mode = execInline
	m.srcArea.SetValue(`print("hi")`)
	req, label, useStream, verr := m.buildRequest()
	if req == nil || req.Source != `print("hi")` || !useStream || label != "inline" || verr != "" {
		t.Fatalf("inline build: req=%v label=%q stream=%v verr=%q", req, label, useStream, verr)
	}

	// Empty inline source -> validation error.
	m.srcArea.SetValue("")
	if _, _, _, verr := m.buildRequest(); verr == "" {
		t.Fatal("expected verr for empty inline source")
	}

	// Named script + function + args -> not streamable (server ignores fn on stream).
	m.mode = execNamed
	m.nameIn.SetValue("greet")
	m.fnIn.SetValue("greet")
	m.argsIn.SetValue("a, b")
	req, label, useStream, verr = m.buildRequest()
	if req == nil || req.ScriptName != "greet" || req.FunctionName != "greet" ||
		len(req.Args) != 2 || req.Args[1] != "b" || useStream || verr != "" {
		t.Fatalf("named build: req=%v label=%q stream=%v verr=%q args=%v", req, label, useStream, verr, req.Args)
	}

	// Empty name -> validation error.
	m.nameIn.SetValue("")
	if _, _, _, verr := m.buildRequest(); verr == "" {
		t.Fatal("expected verr for empty name")
	}

	// File path -> source read from file, streamable when fn blank.
	dir := t.TempDir()
	path := filepath.Join(dir, "snippet.lua")
	if err := os.WriteFile(path, []byte(`print("from file")`), 0o644); err != nil {
		t.Fatalf("write tmp lua: %v", err)
	}
	m.mode = execFile
	m.pathIn.SetValue(path)
	m.fnIn.SetValue("")
	req, label, useStream, verr = m.buildRequest()
	if req == nil || req.Source != `print("from file")` || !useStream || verr != "" {
		t.Fatalf("file build: req=%v label=%q stream=%v verr=%q", req, label, useStream, verr)
	}

	// Missing file -> validation error.
	m.pathIn.SetValue(filepath.Join(dir, "nope.lua"))
	if _, _, _, verr := m.buildRequest(); verr == "" {
		t.Fatal("expected verr for missing file")
	}
}
