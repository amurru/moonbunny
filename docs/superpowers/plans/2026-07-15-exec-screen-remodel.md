# Execute Screen Remodel Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Remodel the Execute tab so output fills the terminal, is scrollable (arrows + vim) with auto-follow-while-running, the form auto-collapses to a bar (side-by-side split when editing), and run history is a collapsible bottom panel.

**Architecture:** All changes are confined to `cmd/tui/execution.go` (plus tests in `cmd/tui/tui_test.go`). A pure `computeExecLayout` function derives region sizes from terminal dimensions; `handleKey` is split into per-zone handlers (`zoneOutput`/`zoneForm`/`zoneHistory`); `View` assembles responsive regions with lipgloss. Run/stream/cancel RPC logic, the four input modes, and `buildRequest` are unchanged.

**Tech Stack:** Go 1.25, charmbracelet/bubbletea v1.3.10, bubbles (viewport, table, textarea, textinput), lipgloss.

## Global Constraints

- Commit messages: conventional prefixes (`feat:`, `fix:`, `refactor:`), NO Co-authored-by trailer.
- Never use the em dash character; use a plain hyphen.
- Run/stream/cancel RPC code, input modes, and `buildRequest` must not change.
- Every task leaves the package compiling and `go test ./cmd/tui/` green.
- Minimum supported terminal: 80x24. No region may go negative.
- `tab` cycles fields within the form (app-wide consistency). Zone switching uses `e`/`o`/`H`/`esc`.

---

### Task 1: Add layout state and pure sizing math

**Files:**
- Modify: `cmd/tui/execution.go` (struct `execModel`, `newExecModel`, add new types/functions at end of file)
- Test: `cmd/tui/tui_test.go`

**Interfaces:**
- Produces: `focusZone` type with consts `zoneOutput`/`zoneForm`/`zoneHistory`; `execLayout` struct; `computeExecLayout(w, h int, editing, historyOpen bool) execLayout`. New `execModel` fields `zone focusZone`, `historyOpen bool`, `follow bool`.

- [ ] **Step 1: Write the failing tests**

Append to `cmd/tui/tui_test.go`:

```go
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./cmd/tui/ -run TestExecLayout -v`
Expected: FAIL (compile error: `computeExecLayout` undefined).

- [ ] **Step 3: Add the focus-zone type and new model fields**

In `cmd/tui/execution.go`, add this type near the `execMode` type (top of file):

```go
// focusZone identifies which region of the Execute screen owns key input.
type focusZone int

const (
	zoneOutput focusZone = iota // default: reading streamed output
	zoneForm                    // editing the input form (side-by-side split)
	zoneHistory                 // run-history panel (cancel/force-cancel)
)
```

In the `execModel` struct, add three fields immediately after the `focus int` field:

```go
	focus      int

	zone        focusZone
	historyOpen bool
	follow      bool
```

- [ ] **Step 4: Set the follow default in newExecModel**

In `newExecModel`, change the returned struct to initialize `follow`:

```go
	return execModel{
		exec: exec, scripts: scripts,
		scriptTbl: st, execTbl: et,
		nameIn: name, fnIn: fn, argsIn: args, srcArea: src, pathIn: path,
		viewport: vp,
		out:     &strings.Builder{},
		follow:  true,
	}
```

(`zone` is `zoneOutput` and `historyOpen` is `false` by zero value, which are the correct defaults.)

- [ ] **Step 5: Add the layout types and compute function**

Append to `cmd/tui/execution.go`:

```go
// execLayout holds computed region sizes for the Execute screen, derived from
// the terminal dimensions and the current focus/history state.
type execLayout struct {
	mid      int // middle budget = height - header(1) - status(1)
	historyH int // 0 when the history panel is closed
	paneH    int // height shared by output and (when editing) the form pane
	barH     int // 1 in reading mode (collapsed bar), 0 when editing
	outputH  int // output viewport height
	inputW   int // form pane width when editing
	outputW  int // output viewport width
}

// computeExecLayout derives region sizes for the Execute screen. editing true
// means the form is focused (side-by-side split); historyOpen true shows the
// run-history panel at the bottom. All values are clamped to be non-negative.
func computeExecLayout(w, h int, editing, historyOpen bool) execLayout {
	const headerH, statusH = 1, 1
	lo := execLayout{}

	mid := h - headerH - statusH
	if mid < 0 {
		mid = 0
	}
	lo.mid = mid

	if historyOpen {
		lo.historyH = clampInt((h*38+50)/100, 6, 14) // ~38% of height, rounded
		if lo.historyH > mid {
			lo.historyH = mid
		}
	}
	lo.paneH = mid - lo.historyH
	if lo.paneH < 0 {
		lo.paneH = 0
	}

	if editing {
		lo.barH = 0
		lo.outputH = lo.paneH
		lo.inputW = clampInt((w*40+50)/100, 34, 64) // ~40% of width, rounded
		if lo.inputW > w-1 {
			lo.inputW = w - 1
		}
		if lo.inputW < 0 {
			lo.inputW = 0
		}
		lo.outputW = w - lo.inputW - 1 // -1 for the divider column
		if lo.outputW < 0 {
			lo.outputW = 0
		}
	} else {
		lo.barH = 1
		lo.outputH = lo.paneH - 1 // -1 for the collapsed form bar
		if lo.outputH < 0 {
			lo.outputH = 0
		}
		lo.outputW = w
	}
	return lo
}
```

- [ ] **Step 6: Run tests to verify they pass**

Run: `go test ./cmd/tui/ -run TestExecLayout -v`
Expected: PASS.

- [ ] **Step 7: Run the full suite and build**

Run: `go build ./cmd/tui/ && go test ./cmd/tui/`
Expected: build OK, all tests PASS (existing tests unaffected; new fields are unused for now).

- [ ] **Step 8: Commit**

```bash
git add cmd/tui/execution.go cmd/tui/tui_test.go
git commit -m "feat(tui): add exec screen layout state and sizing math"
```

---

### Task 2: Restructure handleKey into focus zones

**Files:**
- Modify: `cmd/tui/execution.go` (`handleKey`, `fieldCount`, `fieldAt`; add `handleFormKey`/`handleHistoryKey`/`handleOutputKey`)
- Test: `cmd/tui/tui_test.go` (update `TestTabRouting` exec assertion; add zone-transition tests)

**Interfaces:**
- Consumes: `focusZone` consts, `execModel.zone`/`historyOpen` from Task 1.
- Produces: `handleKey` routes by `m.zone` to `handleFormKey`/`handleHistoryKey`/`handleOutputKey`. `fieldCount`/`fieldAt` no longer include the exec table (it moved to the history zone).

- [ ] **Step 1: Update the field cycle to drop the exec table**

In `cmd/tui/execution.go`, replace the `fieldCount` function:

```go
func (m execModel) fieldCount() int {
	switch m.mode {
	case execLoaded, execNamed:
		return 3 // script/name + function + args
	case execInline, execFile:
		return 1 // source or path
	}
	return 1
}
```

Replace the `fieldAt` function (the exec table is now reached via the history zone, not the form cycle):

```go
func (m execModel) fieldAt(i int) fieldKind {
	switch m.mode {
	case execLoaded:
		switch i {
		case 0:
			return fkScriptTbl
		case 1:
			return fkFn
		case 2:
			return fkArgs
		}
	case execInline:
		if i == 0 {
			return fkSrc
		}
	case execFile:
		if i == 0 {
			return fkPath
		}
	case execNamed:
		switch i {
		case 0:
			return fkName
		case 1:
			return fkFn
		case 2:
			return fkArgs
		}
	}
	return fkNone
}
```

(The `fkExecTbl` constant may now be unused; leave it defined. Unused constants are allowed in Go.)

- [ ] **Step 2: Write the failing zone-transition tests**

Append to `cmd/tui/tui_test.go`:

```go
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

// keyMsg builds a tea.KeyMsg for the given key string. (Defined once here.)
func keyMsg(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}
```

Note: `tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}` produces `msg.String() == s` for single-letter inputs. For the few special keys (`tab`, `esc`), use `tea.KeyMsg{Type: tea.KeyTab}` and `tea.KeyMsg{Type: tea.KeyEsc}`. Adjust the two lines above to:

```go
	m2, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})     // tab from output
	...
	mf3, _ := mf.Update(tea.KeyMsg{Type: tea.KeyEsc})   // esc from form
	...
	mf4, _ := mf.Update(tea.KeyMsg{Type: tea.KeyTab})   // tab in form
```

(Replace the `keyMsg("tab")` and `keyMsg("esc")` calls with the typed versions; keep `keyMsg` for `e`/`H`.)

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./cmd/tui/ -run TestExecZoneTransitions -v`
Expected: FAIL (current `handleKey` ignores `zone`, so `e` does nothing and zone stays `zoneOutput`).

- [ ] **Step 4: Replace handleKey with zone routing**

In `cmd/tui/execution.go`, replace the entire `handleKey` function with:

```go
func (m execModel) handleKey(msg tea.KeyMsg) (execModel, tea.Cmd) {
	// Global keys work in every zone.
	switch msg.String() {
	case "ctrl+m":
		m.mode = (m.mode + 1) % 4
		m.focus = 0
		m.applyFocus()
		return m, nil
	case "ctrl+e":
		return m.startRun()
	}

	switch m.zone {
	case zoneForm:
		return m.handleFormKey(msg)
	case zoneHistory:
		return m.handleHistoryKey(msg)
	default:
		return m.handleOutputKey(msg)
	}
}
```

- [ ] **Step 5: Add the three zone handlers**

Append to `cmd/tui/execution.go`:

```go
// handleFormKey routes keys within the input form: tab cycles fields, esc
// returns to output, everything else goes to the focused widget.
func (m execModel) handleFormKey(msg tea.KeyMsg) (execModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.zone = zoneOutput
		return m, nil
	case "tab":
		m.focus = (m.focus + 1) % m.fieldCount()
		m.applyFocus()
		return m, nil
	case "shift+tab":
		m.focus = (m.focus - 1 + m.fieldCount()) % m.fieldCount()
		m.applyFocus()
		return m, nil
	case "up", "down":
		// Loaded mode's first field is the script picker table.
		if m.fieldAt(m.focus) == fkScriptTbl {
			var cmd tea.Cmd
			m.scriptTbl, cmd = m.scriptTbl.Update(msg)
			return m, cmd
		}
	}

	// Route to the focused text field.
	var cmd tea.Cmd
	switch m.fieldAt(m.focus) {
	case fkName:
		m.nameIn, cmd = m.nameIn.Update(msg)
	case fkFn:
		m.fnIn, cmd = m.fnIn.Update(msg)
	case fkArgs:
		m.argsIn, cmd = m.argsIn.Update(msg)
	case fkSrc:
		m.srcArea, cmd = m.srcArea.Update(msg)
	case fkPath:
		m.pathIn, cmd = m.pathIn.Update(msg)
	}
	return m, cmd
}

// handleHistoryKey routes keys in the run-history panel: arrows select, c/C
// cancel, H/esc close.
func (m execModel) handleHistoryKey(msg tea.KeyMsg) (execModel, tea.Cmd) {
	switch msg.String() {
	case "esc", "H":
		m.historyOpen = false
		m.zone = zoneOutput
		return m, nil
	case "tab":
		m.zone = zoneOutput
		return m, nil
	case "shift+tab", "e":
		m.zone = zoneForm
		m.focus = 0
		m.applyFocus()
		return m, nil
	case "o":
		m.zone = zoneOutput
		return m, nil
	case "up", "down":
		var cmd tea.Cmd
		m.execTbl, cmd = m.execTbl.Update(msg)
		return m, cmd
	case "c":
		if id := m.selectedExecID(); id != "" {
			id := id
			m.confirm = m.confirm.ask(fmt.Sprintf("Cancel execution %s?", truncate(id, 16)), func() tea.Cmd {
				return m.cancelCmd(id, false)
			})
		}
		return m, nil
	case "C":
		if id := m.selectedExecID(); id != "" {
			id := id
			m.confirm = m.confirm.ask(fmt.Sprintf("FORCE cancel %s? (resets the VM)", truncate(id, 16)), func() tea.Cmd {
				return m.cancelCmd(id, true)
			})
		}
		return m, nil
	}
	return m, nil
}

// handleOutputKey routes zone-switch keys and (in Task 3) scroll keys.
func (m execModel) handleOutputKey(msg tea.KeyMsg) (execModel, tea.Cmd) {
	switch msg.String() {
	case "e", "tab":
		m.zone = zoneForm
		m.focus = 0
		m.applyFocus()
		return m, nil
	case "shift+tab":
		if m.historyOpen {
			m.zone = zoneHistory
		} else {
			m.zone = zoneForm
			m.focus = 0
			m.applyFocus()
		}
		return m, nil
	case "o":
		return m, nil
	case "H":
		m.historyOpen = true
		m.zone = zoneHistory
		return m, nil
	}
	return m, nil // scroll keys wired in Task 3
}
```

- [ ] **Step 6: Update TestTabRouting's exec assertion**

In `cmd/tui/tui_test.go`, the `TestTabRouting` test currently asserts that on the Executions tab a top-level `tab` advances `execTab.focus` to 1. With the new zone routing, `tab` from `zoneOutput` enters the form (`zone == zoneForm`, `focus == 0`). Update the third block of `TestTabRouting`:

Replace:

```go
	if got.execTab.focus != 1 {
		t.Fatalf("exec tab: tab should advance focus 0->1; got %d", got.execTab.focus)
	}
```

with:

```go
	if got.execTab.zone != zoneForm {
		t.Fatalf("exec tab: tab should be delegated and enter the form zone; got %v", got.execTab.zone)
	}
```

(The point of `TestTabRouting` is that the global `tab` switcher delegates to the sub-model; it still does.)

- [ ] **Step 7: Run tests to verify they pass**

Run: `go test ./cmd/tui/ -run 'TestExecZoneTransitions|TestTabRouting' -v`
Expected: PASS.

- [ ] **Step 8: Run the full suite**

Run: `go build ./cmd/tui/ && go test ./cmd/tui/`
Expected: build OK, all tests PASS.

- [ ] **Step 9: Commit**

```bash
git add cmd/tui/execution.go cmd/tui/tui_test.go
git commit -m "refactor(tui): route exec keys by focus zone (output/form/history)"
```

---

### Task 3: Output scrolling and auto-follow

**Files:**
- Modify: `cmd/tui/execution.go` (`handleOutputKey` calls `scrollOutput`; `startRun` and `streamReadyMsg` set `follow = true`)
- Test: `cmd/tui/tui_test.go`

**Interfaces:**
- Consumes: viewport pointer-receiver methods `LineUp`/`LineDown`/`HalfViewUp`/`HalfViewDown`/`GotoTop`/`GotoBottom`, field `YOffset`.
- Produces: `scrollOutput(msg tea.KeyMsg) (execModel, tea.Cmd)`; `follow` toggled by scroll direction and run start.

- [ ] **Step 1: Write the failing auto-follow test**

Append to `cmd/tui/tui_test.go`:

```go
func TestExecAutoFollow(t *testing.T) {
	m := newExecModel(nil, nil)
	m.zone = zoneOutput
	m.viewport.Width = 40
	m.viewport.Height = 4
	m.viewport.SetContent("a\nb\nc\nd\ne\nf\ng\nh") // 8 lines, viewport 4 -> scrollable

	// A run starts: follow must be true.
	m.follow = false
	m2, _ := m.startRun()
	if !m2.follow {
		t.Fatalf("startRun should set follow=true")
	}

	// Scrolling up pauses follow.
	m.follow = true
	m3, _ := m.scrollOutput(tea.KeyMsg{Type: tea.KeyUp})
	if m3.follow {
		t.Fatalf("scrolling up should set follow=false")
	}

	// F re-enables follow.
	m4, _ := m3.scrollOutput(keyMsg("F"))
	if !m4.follow {
		t.Fatalf("F should set follow=true")
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./cmd/tui/ -run TestExecAutoFollow -v`
Expected: FAIL (`scrollOutput` undefined).

- [ ] **Step 3: Add scrollOutput**

Append to `cmd/tui/execution.go`:

```go
// scrollOutput handles vim + arrow scrolling of the output viewport. Any
// upward movement pauses auto-follow; F and G re-pin to the tail.
func (m execModel) scrollOutput(msg tea.KeyMsg) (execModel, tea.Cmd) {
	prevY := m.viewport.YOffset
	switch msg.String() {
	case "up", "k":
		m.viewport.LineUp(1)
	case "down", "j":
		m.viewport.LineDown(1)
	case "pgup", "ctrl+u":
		m.viewport.HalfViewUp()
	case "pgdown", "ctrl+d":
		m.viewport.HalfViewDown()
	case "g":
		m.viewport.GotoTop()
	case "G", "F":
		m.viewport.GotoBottom()
		m.follow = true
	default:
		return m, nil // not a scroll key; ignore
	}
	if m.viewport.YOffset < prevY {
		m.follow = false
	}
	return m, nil
}
```

- [ ] **Step 4: Wire scrollOutput into handleOutputKey**

In `handleOutputKey`, change the final return so unrecognized keys go to scrolling. Replace the trailing `return m, nil // scroll keys wired in Task 3` with:

```go
	return m.scrollOutput(msg)
```

- [ ] **Step 5: Set follow on run start**

In `startRun`, set `m.follow = true` right after the `m.out.Reset()` line (before `return m, m.runCmd(...)`). The relevant block becomes:

```go
	m.err = ""
	m.out.Reset()
	m.follow = true
	m.final = nil
	m.status = "starting..."
	return m, m.runCmd(req, label, useStream)
```

In the `streamReadyMsg` case of `Update`, set `m.follow = true` alongside `m.running = true`:

```go
		m.running = true
		m.follow = true
		m.runningLabel = msg.label
```

- [ ] **Step 6: Run the test to verify it passes**

Run: `go test ./cmd/tui/ -run TestExecAutoFollow -v`
Expected: PASS.

- [ ] **Step 7: Run the full suite**

Run: `go build ./cmd/tui/ && go test ./cmd/tui/`
Expected: build OK, all tests PASS.

- [ ] **Step 8: Commit**

```bash
git add cmd/tui/execution.go cmd/tui/tui_test.go
git commit -m "feat(tui): scrollable exec output with auto-follow"
```

---

### Task 4: Responsive View rendering

**Files:**
- Modify: `cmd/tui/execution.go` (`View`, `renderForm` splits into `renderFormBar`/`renderFormPane`; add `renderOutput`/`renderHistory`/`renderStatus`/`execHeader`/`fieldSummary`)
- Test: `cmd/tui/tui_test.go`

**Interfaces:**
- Consumes: `computeExecLayout`, `follow`, `zone`, `historyOpen` from prior tasks.
- Produces: a `View(width, height)` that assembles header + (bar | split) + output + optional history + status, all sized from the terminal.

- [ ] **Step 1: Write the failing render tests**

Append to `cmd/tui/tui_test.go`:

```go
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
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./cmd/tui/ -run TestExecRenderNoPanic -v`
Expected: FAIL or stale output (current `View` ignores height and hardcodes width 70/height 8; it will not panic but the test asserts non-empty which passes trivially - this test is a smoke guard for Task 4's rewrite, so expect it to PASS before the rewrite and remain PASS after; the real guard is that the rewrite does not panic). If it already passes, proceed - the test protects future regressions.

- [ ] **Step 3: Replace View with the responsive assembler**

In `cmd/tui/execution.go`, replace the entire `View` function with:

```go
func (m execModel) View(width, height int) string {
	if width < 1 {
		width = 1
	}
	editing := m.zone == zoneForm
	lo := computeExecLayout(width, height, editing, m.historyOpen)

	var middle string
	if editing {
		left := m.renderFormPane(lo.inputW, lo.paneH)
		divider := lipgloss.NewStyle().Foreground(lipgloss.Color("#333333")).Render("│")
		right := m.renderOutput(lo.outputW, lo.paneH)
		middle = lipgloss.JoinHorizontal(lipgloss.Top, left, divider, right)
	} else {
		bar := m.renderFormBar(width)
		out := m.renderOutput(lo.outputW, lo.outputH)
		middle = lipgloss.JoinVertical(lipgloss.Top, bar, out)
	}

	if m.historyOpen {
		middle = lipgloss.JoinVertical(lipgloss.Top, middle, m.renderHistory(width, lo.historyH))
	}

	header := headerStyle.Width(width).Render(m.execHeader())
	status := m.renderStatus(width)

	out := lipgloss.JoinVertical(lipgloss.Top, header, middle, status)

	if m.confirm.active() {
		out = lipgloss.JoinVertical(lipgloss.Top, out, renderConfirmBox(m.confirm.prompt, width))
	}
	return out
}
```

- [ ] **Step 4: Add the header and status renderers**

Append to `cmd/tui/execution.go`:

```go
func (m execModel) execHeader() string {
	return fmt.Sprintf("Execute  mode:%s  %s", m.mode, m.runStateSummary())
}

func (m execModel) runStateSummary() string {
	switch {
	case m.running:
		return successStyle.Render("● running ") + m.runningLabel
	case m.status != "":
		return m.status
	default:
		return hintStyle.Render("ctrl+m mode  ctrl+e run")
	}
}

func (m execModel) renderStatus(width int) string {
	followMark := "follow"
	if !m.follow {
		followMark = "follow off"
	}
	parts := []string{followMark}
	if m.final != nil {
		parts = append(parts, fmt.Sprintf("%d bytes", len(m.final.GetOutput())))
	}
	if m.err != "" {
		parts = append(parts, errorStyle.Render(m.err))
	}
	zoneHint := map[focusZone]string{
		zoneOutput:  "up/dn j/k scroll  g/G  F follow  e edit  H history",
		zoneForm:    "tab fields  ctrl+e run  ctrl+m mode  esc back",
		zoneHistory: "up/dn select  c cancel  C force  H close",
	}[m.zone]
	line := fmt.Sprintf(" %s   %s", strings.Join(parts, "  "), hintStyle.Render(zoneHint))
	return lipgloss.NewStyle().Width(width).Render(line)
}
```

- [ ] **Step 5: Add the output, form-bar, form-pane, history renderers**

Append to `cmd/tui/execution.go`:

```go
func (m execModel) renderOutput(width, height int) string {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	m.viewport.Width = width
	m.viewport.Height = height
	m.viewport.SetContent(m.outputContent())
	if m.follow {
		m.viewport.GotoBottom()
	}
	return m.viewport.View()
}

func (m execModel) renderFormBar(width int) string {
	line := fmt.Sprintf(" mode:%s  %s  %s",
		m.mode,
		m.fieldSummary(),
		hintStyle.Render("[e] edit  [ctrl+e] run  [ctrl+m] mode"))
	return lipgloss.NewStyle().Width(width).Render(line)
}

// fieldSummary is a one-line description of the active form field for the bar.
func (m execModel) fieldSummary() string {
	switch m.fieldAt(m.focus) {
	case fkName:
		return "name:" + orPlaceholder(m.nameIn.Value(), "script name")
	case fkFn:
		return "fn:" + orPlaceholder(m.fnIn.Value(), "function")
	case fkArgs:
		return "args:" + orPlaceholder(m.argsIn.Value(), "a,b,c")
	case fkSrc:
		return "src:" + orPlaceholder(m.srcArea.Value(), "Lua source")
	case fkPath:
		return "path:" + orPlaceholder(m.pathIn.Value(), "/path/file.lua")
	case fkScriptTbl:
		if row := m.scriptTbl.SelectedRow(); len(row) > 0 {
			return "script:" + row[0]
		}
		return "script:(none)"
	}
	return ""
}

func orPlaceholder(v, ph string) string {
	if strings.TrimSpace(v) == "" {
		return hintStyle.Render("<" + ph + ">")
	}
	return truncate(strings.ReplaceAll(v, "\n", " "), 40)
}
```

- [ ] **Step 6: Rename the existing renderForm to renderFormPane and adapt it**

In `cmd/tui/execution.go`, rename the current `renderForm(width int) string` to `renderFormPane(width, height int) string`. Keep its body (the mode-specific field rendering with markers) unchanged, but it is now called only in editing mode. The signature change is the only edit to that function:

```go
func (m execModel) renderFormPane(width, height int) string {
	// ... existing renderForm body unchanged ...
}
```

(Its existing content already uses `m.fieldAt(m.focus)` markers and the mode switch; no body change needed.)

- [ ] **Step 7: Add the history renderer**

Append to `cmd/tui/execution.go`:

```go
func (m execModel) renderHistory(width, height int) string {
	if height < 2 {
		height = 2
	}
	m.execTbl.SetHeight(height - 2) // leave room for header + hint
	title := headerStyle.Width(width).Render(fmt.Sprintf("Executions (%d)  up/dn select  c cancel  C force  H close", len(m.execs)))
	hint := ""
	if m.zone == zoneHistory {
		hint = hintStyle.Render("  ▸ focused")
	}
	return lipgloss.JoinVertical(lipgloss.Top, title+hint, m.execTbl.View())
}
```

- [ ] **Step 8: Remove the now-unused executions block and error block from the old View**

The old `View` body (header, renderForm, Output section with hardcoded viewport height 8, status, Executions table, err, confirm) is fully replaced by Step 3. Ensure no leftover references to the removed inline blocks remain. `outputContent` stays (used by `renderOutput`).

- [ ] **Step 9: Run the render test and full suite**

Run: `go build ./cmd/tui/ && go test ./cmd/tui/ -run TestExecRenderNoPanic -v && go test ./cmd/tui/`
Expected: build OK, render test PASS, full suite PASS.

- [ ] **Step 10: Commit**

```bash
git add cmd/tui/execution.go cmd/tui/tui_test.go
git commit -m "feat(tui): responsive exec screen layout (split/bar/history)"
```

---

### Task 5: Integration verification and manual run

**Files:**
- Verify only: `cmd/tui/`

- [ ] **Step 1: Full build and test**

Run: `go build ./... && go test ./cmd/tui/ && go vet ./cmd/tui/`
Expected: build OK, all tests PASS, vet clean.

- [ ] **Step 2: Build the binary**

Run: `go build -o bin/tui ./cmd/tui`
Expected: `bin/tui` produced, no errors.

- [ ] **Step 3: Manual verification checklist**

With a server running, launch `./bin/tui --addr localhost:50051`, go to tab 5 (Executions), and confirm:

1. Output fills the full width and most of the height (reading mode).
2. The form is a one-line bar; press `e` -> side-by-side split opens, type into fields, `tab` cycles fields.
3. Press `esc` -> back to reading, output full-width.
4. Run `os_info` (ctrl+e): output streams and auto-follows the tail.
5. While/after running, press `up`/`j` -> scrolls up, status shows `follow off`; press `F` -> jumps to tail, `follow` resumes.
6. Press `H` -> history panel opens at bottom; `up`/`down` select, `c` cancels a run; `H` closes.
7. Resize the terminal larger and smaller -> layout adapts, no overlap or panic at 80x24.

- [ ] **Step 4: Commit any manual-fix churn (if needed)**

```bash
git add -A
git commit -m "fix(tui): exec screen manual-verification tweaks"
```

(Only if Step 3 surfaced issues; otherwise skip.)

---

## Self-Review (completed during authoring)

- **Spec coverage:** Output scrollable (Task 3) + fills screen (Task 4); auto-follow while running (Task 3); responsive to width and height, min 80x24 (Task 1 layout + Task 4 render + Task 1 min-size test); side-by-side on edit, collapsed bar on read (Task 4); collapsible history hidden by default (Tasks 2 + 4). Non-goals respected (no RPC/mode/buildRequest changes). All covered.
- **Placeholder scan:** No TBD/TODO; every code step has full code. The one soft spot - Task 4 Step 6 renames `renderForm` and says "body unchanged" - is explicit that the body needs no change, only the signature; acceptable since the full existing body is already in the file.
- **Type consistency:** `focusZone`/`zoneOutput`/`zoneForm`/`zoneHistory`, `computeExecLayout`, `scrollOutput`, `renderFormBar`/`renderFormPane`/`renderOutput`/`renderHistory`/`renderStatus`/`execHeader`/`fieldSummary`/`orPlaceholder` are named consistently across tasks. `fieldCount`/`fieldAt` changes are confined to Task 2 and consumed by Task 2's `handleFormKey`.
- **Viewport API:** confirmed via `go doc` - `LineUp`/`LineDown`/`HalfViewUp`/`HalfViewDown`/`GotoTop`/`GotoBottom` are pointer-receiver methods usable on the value field through the value-receiver handler pattern (same as the existing `execTbl.Update` usage).
