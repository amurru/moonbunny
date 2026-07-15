package main

import (
	"fmt"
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

// TestTickLoopDoesNotRescheduleOnDataMsg guards against the exponential
// tick-growth leak: the poll loop must be driven by tickMsg alone. If the
// dataMsg handler also re-armed the tick, every cycle doubled the number of
// pending timers (and the in-flight gRPC calls they fire), exploding goroutines
// and memory while connected.
func TestTickLoopDoesNotRescheduleOnDataMsg(t *testing.T) {
	m := newModel("localhost:50051")

	// A successful fetch landing must update state without scheduling a tick.
	_, cmd := m.Update(dataMsg{data: serverData{health: &pb.HealthResponse{}}})
	if cmd != nil {
		t.Fatalf("dataMsg must not reschedule the tick (causes exponential growth); got non-nil cmd: %T", cmd)
	}
}

// TestTabRouting asserts the tab/shift+tab key collision is resolved: when
// the active sub-model is in a field mode it owns the key to move between
// fields; otherwise the key switches the top-level tab.
func TestTabRouting(t *testing.T) {
	// Scripts tab, load form closed -> tab switches the top-level tab.
	m := newModel("localhost:50051")
	m.activeTab = tabScripts
	m.scriptsTab = newScriptsModel(nil)
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := next.(model).activeTab; got != tabExecutions {
		t.Fatalf("form closed: tab should advance top-level tab to Executions; got %v", got)
	}

	// Scripts tab, load form open -> tab is delegated to the form (focus moves,
	// top-level tab must not change).
	m = newModel("localhost:50051")
	m.activeTab = tabScripts
	m.scriptsTab = newScriptsModel(nil)
	m.scriptsTab.loadForm = true
	m.scriptsTab.loadFocus = 0
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	got := next.(model)
	if got.activeTab != tabScripts {
		t.Fatalf("form open: tab must stay on Scripts; got %v", got.activeTab)
	}
	if got.scriptsTab.loadFocus != 1 {
		t.Fatalf("form open: tab should advance loadFocus 0->1; got %d", got.scriptsTab.loadFocus)
	}

	// Executions tab always owns tab (always renders a field form).
	m = newModel("localhost:50051")
	m.activeTab = tabExecutions
	m.execTab = newExecModel(nil, nil)
	m.execTab.focus = 0
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	got = next.(model)
	if got.activeTab != tabExecutions {
		t.Fatalf("exec tab: tab must stay on Executions; got %v", got.activeTab)
	}
	if got.execTab.zone != zoneForm {
		t.Fatalf("exec tab: tab should be delegated and enter the form zone; got %v", got.execTab.zone)
	}
}

// TestScriptsLoadFormFieldFocusLetsYouType guards against the value-receiver
// focus bug: focusLoadField must actually focus the target field, otherwise the
// unfocused textinput silently drops keystrokes (Name worked, Source/Path did
// not after tabbing into them).
func TestScriptsLoadFormFieldFocusLetsYouType(t *testing.T) {
	m := newScriptsModel(nil)
	m.loadForm = true
	m.loadName.Focus() // form opens focused on Name

	// Tab Name -> Source -> Path.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.loadFocus != 2 {
		t.Fatalf("expected focus on Path (2); got %d", m.loadFocus)
	}

	// Typing must land in the Path field.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if got := m.loadPath.Value(); got != "/" {
		t.Fatalf("Path field should accept input when focused; got %q", got)
	}
}

// TestExecStreamOutputAccumulatesAcrossChunks reproduces the panic where a
// second streamed chunk tripped strings.Builder's copy check: each
// value-receiver Update copied the non-zero Builder field, so WriteString
// panicked. With out as a *strings.Builder the builder is shared, not copied.
func TestExecStreamOutputAccumulatesAcrossChunks(t *testing.T) {
	m := newExecModel(nil, nil)
	m, _ = m.Update(streamChunkMsg{data: "line1"})
	m, _ = m.Update(streamChunkMsg{data: "line2"})
	if got := m.outputContent(); got != "line1\nline2" {
		t.Fatalf("streamed output should accumulate as 'line1\\nline2'; got %q", got)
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

func TestExecLayoutReading(t *testing.T) {
	lo := computeExecLayout(100, 30, false, false)
	if lo.mid != 28 || lo.barH != 1 || lo.outputH != 27 || lo.outputW != 100 || lo.inputW != 0 || lo.historyH != 0 {
		t.Fatalf("reading layout mismatch: %+v", lo)
	}
}

func TestExecLayoutEditing(t *testing.T) {
	lo := computeExecLayout(100, 30, true, false)
	if lo.inputW != 40 || lo.outputW != 59 || lo.outputH != 28 || lo.barH != 0 || lo.paneH != 28 {
		t.Fatalf("editing layout mismatch: %+v", lo)
	}
}

func TestExecLayoutHistoryOpen(t *testing.T) {
	lo := computeExecLayout(100, 30, false, true)
	if lo.historyH != 11 || lo.paneH != 17 || lo.outputH != 16 {
		t.Fatalf("history-open layout mismatch: %+v", lo)
	}
}

func TestExecLayoutMinSize(t *testing.T) {
	// 80x24 with history open: output must stay >= 4 rows and nothing negative.
	lo := computeExecLayout(80, 24, false, true)
	if lo.historyH != 9 || lo.outputH < 4 || lo.outputH != 12 {
		t.Fatalf("min-size layout mismatch: %+v", lo)
	}
}

func TestExecZoneTransitions(t *testing.T) {
	m := newExecModel(nil, nil)
	m.zone = zoneOutput

	// e / tab from output -> form.
	m1, _ := m.Update(keyMsg("e"))
	if m1.zone != zoneForm {
		t.Fatalf("e should enter form zone; got %v", m1.zone)
	}
	m2, _ := m.Update(keyMsg("tab"))
	if m2.zone != zoneForm {
		t.Fatalf("tab from output should enter form zone; got %v", m2.zone)
	}

	// From form, esc -> output.
	mf := newExecModel(nil, nil)
	mf.zone = zoneForm
	mf3, _ := mf.Update(keyMsg("esc"))
	if mf3.zone != zoneOutput {
		t.Fatalf("esc from form should return to output; got %v", mf3.zone)
	}

	// From form, tab still cycles internal fields (does not leave the zone).
	mf = newExecModel(nil, nil)
	mf.zone = zoneForm
	mf.mode = execNamed
	mf.applyFocus()
	mf4, _ := mf.Update(keyMsg("tab"))
	if mf4.zone != zoneForm || mf4.focus != 1 {
		t.Fatalf("tab in form should cycle fields staying in zone; zone=%v focus=%d", mf4.zone, mf4.focus)
	}

	// From output, H opens history and focuses it.
	mh := newExecModel(nil, nil)
	mh.zone = zoneOutput
	mh5, _ := mh.Update(keyMsg("H"))
	if !mh5.historyOpen || mh5.zone != zoneHistory {
		t.Fatalf("H should open history and focus it; open=%v zone=%v", mh5.historyOpen, mh5.zone)
	}

	// From history, H closes it and returns to output.
	mh6, _ := mh5.Update(keyMsg("H"))
	if mh6.historyOpen || mh6.zone != zoneOutput {
		t.Fatalf("H from history should close panel; open=%v zone=%v", mh6.historyOpen, mh6.zone)
	}
}

func TestExecAutoFollow(t *testing.T) {
	m := newExecModel(nil, nil)
	m.zone = zoneOutput
	m.viewport.Width = 40
	m.viewport.Height = 4
	m.viewport.SetContent("a\nb\nc\nd\ne\nf\ng\nh") // 8 lines, viewport 4 -> scrollable

	// A run starts: follow must be true. Set up valid inline source first.
	m.mode = execInline
	m.srcArea.SetValue(`print("hi")`)
	m.follow = false
	m2, _ := m.startRun()
	if !m2.follow {
		t.Fatalf("startRun should set follow=true")
	}

	// Scrolling up pauses follow. First scroll down to create offset.
	m3, _ := m2.scrollOutput(keyMsg("j"))
	if m3.viewport.YOffset == 0 {
		t.Fatalf("scrolling down should create YOffset")
	}
	// Now scroll up - should pause follow.
	m3.follow = true
	m4, _ := m3.scrollOutput(keyMsg("k"))
	if m4.follow {
		t.Fatalf("scrolling up should set follow=false")
	}

	// F re-enables follow.
	m5, _ := m4.scrollOutput(keyMsg("F"))
	if !m5.follow {
		t.Fatalf("F should set follow=true")
	}
}

func TestExecRenderNoPanic(t *testing.T) {
	states := []struct {
		name    string
		zone    focusZone
		history bool
	}{
		{"reading", zoneOutput, false},
		{"editing", zoneForm, false},
		{"history-open", zoneHistory, true},
	}
	for _, st := range states {
		for _, size := range [][2]int{{80, 24}, {200, 50}} {
			m := newExecModel(nil, nil)
			m.zone = st.zone
			m.historyOpen = st.history
			out := m.View(size[0], size[1])
			if out == "" {
				t.Fatalf("%s @ %v: View returned empty", st.name, size)
			}
		}
	}
}

// TestExecScrollIntegration guards the value/pointer-receiver viewport bug
// (C1): a View between Updates must establish viewport content + follow-tail
// that persists to the next Update, so scrolling up actually moves the offset
// and pauses follow. With a value viewport field this fails (content is lost).
func TestExecScrollIntegration(t *testing.T) {
	m := newExecModel(nil, nil)
	m.zone = zoneOutput
	// Stream enough output to be scrollable in an 80x24 viewport.
	for i := 0; i < 30; i++ {
		m, _ = m.Update(streamChunkMsg{data: fmt.Sprintf("line %02d", i)})
	}
	// In the real loop a View runs between Updates; it must persist viewport
	// state to the next Update.
	_ = m.View(80, 24)

	m2, _ := m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m2.follow {
		t.Fatalf("scrolling up must pause follow (follow should be false)")
	}
	if m2.viewport.YOffset <= 0 {
		t.Fatalf("scrolling up must advance YOffset above 0; got %d", m2.viewport.YOffset)
	}
}

// keyMsg builds a tea.KeyMsg for the given key string.
func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}
