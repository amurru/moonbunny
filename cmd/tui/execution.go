package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	pb "shodow/moonbunny/proto"
)

// execModel powers tab 5 (Executions): run Lua via one of four input methods,
// see live streamed output, and cancel running jobs from the executions list.
type execMode int

const (
	execLoaded execMode = iota
	execInline
	execFile
	execNamed
)

func (e execMode) String() string {
	switch e {
	case execLoaded:
		return "loaded"
	case execInline:
		return "inline"
	case execFile:
		return "file"
	case execNamed:
		return "named"
	}
	return "?"
}

// focusZone identifies which region of the Execute screen owns key input.
type focusZone int

const (
	zoneOutput focusZone = iota // default: reading streamed output
	zoneForm                    // editing the input form (side-by-side split)
	zoneHistory                 // run-history panel (cancel/force-cancel)
)

// fieldKind identifies which widget is at a focus index for the active mode.
type fieldKind int

const (
	fkNone fieldKind = iota
	fkScriptTbl
	fkName
	fkFn
	fkArgs
	fkSrc
	fkPath
	fkExecTbl
)

type execModel struct {
	exec    pb.ExecutionServiceClient
	scripts pb.ScriptServiceClient

	mode execMode

	scriptTbl  table.Model
	scriptList []*pb.ScriptInfo
	nameIn     textinput.Model
	fnIn       textinput.Model
	argsIn     textinput.Model
	srcArea    textarea.Model
	pathIn     textinput.Model
	focus      int

	zone        focusZone
	historyOpen bool
	follow      bool

	// out accumulates streamed execution output. It is a pointer so copying
	// execModel (Update uses value receivers throughout) does not trip
	// strings.Builder's copy check, which panicked on the second chunk.
	out      *strings.Builder
	viewport *viewport.Model
	status   string
	final    *pb.ExecutionResult

	running      bool
	runningID    string
	runningLabel string
	stream       pb.ExecutionService_ExecuteStreamClient
	streamCancel context.CancelFunc

	execTbl table.Model
	execs   []*pb.ExecutionSummary

	confirm confirmState
	err     string
}

type execRefreshMsg struct {
	scripts []*pb.ScriptInfo
	execs   []*pb.ExecutionSummary
	err     error
}

type streamReadyMsg struct {
	stream pb.ExecutionService_ExecuteStreamClient
	cancel context.CancelFunc
	err    error
	label  string
}

type streamChunkMsg struct {
	execID string
	kind   pb.ExecuteStreamResponse_StreamType
	data   string
	final  *pb.ExecutionResult
	err    error
}

type execResultMsg struct {
	executionID string
	label       string
	result      *pb.ExecutionResult
	err         error
}

type execCancelResultMsg struct {
	id    string
	force bool
	err   error
}

func newExecModel(exec pb.ExecutionServiceClient, scripts pb.ScriptServiceClient) execModel {
	st := table.New(
		table.WithColumns([]table.Column{{Title: "Script", Width: 26}}),
		table.WithHeight(6),
	)
	et := table.New(
		table.WithColumns([]table.Column{
			{Title: "ID", Width: 20},
			{Title: "Script", Width: 18},
			{Title: "Status", Width: 12},
			{Title: "Duration", Width: 10},
			{Title: "OK", Width: 5},
		}),
		table.WithHeight(6),
	)
	name := textinput.New()
	name.Placeholder = "script name"
	name.CharLimit = 64
	fn := textinput.New()
	fn.Placeholder = "function (blank = run whole script)"
	fn.CharLimit = 64
	args := textinput.New()
	args.Placeholder = "a, b, c"
	args.CharLimit = 128
	src := textarea.New()
	src.Placeholder = "Lua source (multiline)..."
	src.SetHeight(4)
	path := textinput.New()
	path.Placeholder = "/path/to/file.lua"
	path.CharLimit = 256
	vp := viewport.New(70, 8)
	return execModel{
		exec: exec, scripts: scripts,
		scriptTbl: st, execTbl: et,
		nameIn: name, fnIn: fn, argsIn: args, srcArea: src, pathIn: path,
		viewport: &vp,
		out:     &strings.Builder{},
		follow:  true,
	}
}

func (m execModel) refresh() tea.Cmd {
	if m.exec == nil {
		return nil
	}
	execSvc, scriptSvc := m.exec, m.scripts
	return func() tea.Msg {
		ctx, cancel := callCtx()
		defer cancel()
		var (
			scripts []*pb.ScriptInfo
			execs   []*pb.ExecutionSummary
		)
		if scriptSvc != nil {
			if lr, err := scriptSvc.ListScripts(ctx, &pb.ListScriptsRequest{}); err == nil {
				scripts = lr.GetScripts()
			}
		}
		er, err := execSvc.ListExecutions(ctx, &pb.ListExecutionsRequest{})
		if err == nil {
			execs = er.GetExecutions()
		}
		return execRefreshMsg{scripts: scripts, execs: execs, err: err}
	}
}

func (m execModel) fieldCount() int {
	switch m.mode {
	case execLoaded, execNamed:
		return 3 // script/name + function + args
	case execInline, execFile:
		return 1 // source or path
	}
	return 1
}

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

// applyFocus blurs every text field, then focuses the one at the current index.
func (m *execModel) applyFocus() {
	m.nameIn.Blur()
	m.fnIn.Blur()
	m.argsIn.Blur()
	m.srcArea.Blur()
	m.pathIn.Blur()
	switch m.fieldAt(m.focus) {
	case fkName:
		m.nameIn.Focus()
	case fkFn:
		m.fnIn.Focus()
	case fkArgs:
		m.argsIn.Focus()
	case fkSrc:
		m.srcArea.Focus()
	case fkPath:
		m.pathIn.Focus()
	}
}

// wantsTab reports whether the Execute screen owns the tab/shift+tab keys.
// Execute always owns tab/shift+tab (form-field cycling and zone entry); use
// 1-6 to switch top-level tabs.
func (m execModel) wantsTab() bool { return true }

func (m execModel) Update(msg tea.Msg) (execModel, tea.Cmd) {
	if m.confirm.active() {
		if k, ok := msg.(tea.KeyMsg); ok {
			switch k.String() {
			case "y", "Y":
				var cmd tea.Cmd
				m.confirm, cmd = m.confirm.accept()
				return m, cmd
			case "n", "N", "esc":
				m.confirm = m.confirm.dismiss()
				return m, nil
			}
		}
	}

	switch msg := msg.(type) {
	case execRefreshMsg:
		if msg.err != nil {
			m.err = fmt.Sprintf("refresh: %v", msg.err)
		} else {
			m.err = ""
		}
		if msg.scripts != nil {
			m.scriptList = msg.scripts
			m.scriptTbl.SetRows(scriptNameRows(msg.scripts))
		}
		if msg.execs != nil {
			m.execs = msg.execs
		}
		m.refreshExecTable()
		return m, nil

	case streamReadyMsg:
		if msg.err != nil {
			m.running = false
			m.err = fmt.Sprintf("execute: %v", msg.err)
			return m, nil
		}
		m.running = true
		m.follow = true
		m.runningLabel = msg.label
		m.runningID = ""
		m.stream = msg.stream
		m.streamCancel = msg.cancel
		m.status = "running..."
		return m, recvChunk(m.stream)

	case streamChunkMsg:
		if msg.execID != "" && m.runningID == "" {
			m.runningID = msg.execID
			m.refreshExecTable()
		}
		if msg.data != "" {
			if m.out.Len() > 0 {
				m.out.WriteString("\n")
			}
			m.out.WriteString(msg.data)
		}
		done := false
		switch {
		case msg.err != nil:
			if msg.err != io.EOF {
				m.err = fmt.Sprintf("stream: %v", msg.err)
			}
			done = true
		case msg.kind == pb.ExecuteStreamResponse_STREAM_TYPE_COMPLETE:
			m.final = msg.final
			done = true
		case msg.kind == pb.ExecuteStreamResponse_STREAM_TYPE_ERROR:
			m.err = msg.data
		}
		if done {
			m.finishRun()
			return m, nil
		}
		return m, recvChunk(m.stream)

	case execResultMsg:
		m.running = false
		if msg.err != nil {
			m.err = fmt.Sprintf("execute: %v", msg.err)
			m.status = "failed"
			return m, nil
		}
		m.err = ""
		m.runningID = msg.executionID
		m.final = msg.result
		if msg.result != nil {
			m.out.Reset()
			m.out.WriteString(msg.result.GetOutput())
		}
		m.status = "done"
		m.refreshExecTable()
		return m, m.refresh()

	case execCancelResultMsg:
		if msg.err != nil {
			m.err = fmt.Sprintf("cancel %s: %v", msg.id, msg.err)
		} else {
			m.err = ""
			m.status = fmt.Sprintf("cancelled %s", truncate(msg.id, 12))
		}
		if msg.id == m.runningID {
			m.finishRun()
		}
		return m, m.refresh()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	return m, nil
}

func (m *execModel) finishRun() {
	m.running = false
	m.runningID = ""
	m.runningLabel = ""
	if m.streamCancel != nil {
		m.streamCancel()
		m.streamCancel = nil
	}
	if m.final != nil {
		m.status = fmt.Sprintf("%s  (%s, %d bytes)",
			m.final.GetStatus().String(),
			formatDuration(m.final.GetExecutionTime()),
			len(m.final.GetOutput()))
	}
}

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

func (m execModel) selectedExecID() string {
	row := m.execTbl.SelectedRow()
	if len(row) == 0 {
		return ""
	}
	return row[0]
}

// buildRequest assembles an ExecuteRequest from the active input method. If a
// function name is set it returns useStream=false because the server's stream
// path ignores FunctionName (function calls must use the sync Execute RPC).
func (m execModel) buildRequest() (req *pb.ExecuteRequest, label string, useStream bool, verr string) {
	fn := strings.TrimSpace(m.fnIn.Value())
	args := joinArgs(m.argsIn.Value())
	switch m.mode {
	case execLoaded:
		row := m.scriptTbl.SelectedRow()
		if len(row) == 0 {
			return nil, "", false, "no script selected"
		}
		name := row[0]
		return &pb.ExecuteRequest{ScriptName: name, FunctionName: fn, Args: args}, name, fn == "", ""
	case execInline:
		src := m.srcArea.Value()
		if strings.TrimSpace(src) == "" {
			return nil, "", false, "no source entered"
		}
		return &pb.ExecuteRequest{Source: src, FunctionName: fn, Args: args}, "inline", fn == "", ""
	case execFile:
		path := strings.TrimSpace(m.pathIn.Value())
		if path == "" {
			return nil, "", false, "no file path"
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, "", false, fmt.Sprintf("read %q: %v", path, err)
		}
		return &pb.ExecuteRequest{Source: string(b), FunctionName: fn, Args: args}, path, fn == "", ""
	case execNamed:
		name := strings.TrimSpace(m.nameIn.Value())
		if name == "" {
			return nil, "", false, "no script name"
		}
		return &pb.ExecuteRequest{ScriptName: name, FunctionName: fn, Args: args}, name, fn == "", ""
	}
	return nil, "", false, "unknown mode"
}

func (m execModel) startRun() (execModel, tea.Cmd) {
	if m.running {
		m.err = "a run is already in progress; cancel it first"
		return m, nil
	}
	req, label, useStream, verr := m.buildRequest()
	if req == nil {
		m.err = verr
		return m, nil
	}
	m.err = ""
	m.out.Reset()
	m.follow = true
	m.final = nil
	m.status = "starting..."
	return m, m.runCmd(req, label, useStream)
}

func (m execModel) runCmd(req *pb.ExecuteRequest, label string, useStream bool) tea.Cmd {
	svc := m.exec
	if useStream {
		return func() tea.Msg {
			ctx, cancel := context.WithCancel(context.Background())
			stream, err := svc.ExecuteStream(ctx, req)
			if err != nil {
				cancel()
				return streamReadyMsg{err: err, label: label}
			}
			return streamReadyMsg{stream: stream, cancel: cancel, label: label}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), executeTimeout())
		defer cancel()
		resp, err := svc.Execute(ctx, req)
		if err != nil {
			return execResultMsg{label: label, err: err}
		}
		return execResultMsg{executionID: resp.GetExecutionId(), label: label, result: resp.GetResult()}
	}
}

func recvChunk(stream pb.ExecutionService_ExecuteStreamClient) tea.Cmd {
	if stream == nil {
		return nil
	}
	return func() tea.Msg {
		chunk, err := stream.Recv()
		if err != nil {
			return streamChunkMsg{err: err}
		}
		return streamChunkMsg{
			execID: chunk.GetMetadata()["execution_id"],
			kind:   chunk.GetType(),
			data:   chunk.GetData(),
			final:  chunk.GetFinalResult(),
		}
	}
}

func (m execModel) cancelCmd(id string, force bool) tea.Cmd {
	svc := m.exec
	return func() tea.Msg {
		ctx, cancel := callCtx()
		defer cancel()
		_, err := svc.CancelExecution(ctx, &pb.CancelExecutionRequest{ExecutionId: id, Force: force})
		return execCancelResultMsg{id: id, force: force, err: err}
	}
}

func (m *execModel) refreshExecTable() {
	rows := make([]table.Row, 0, len(m.execs)+1)
	if m.running {
		rows = append(rows, table.Row{m.runningID, truncate(m.runningLabel, 18), "RUNNING", "-", "-"})
	}
	for _, e := range m.execs {
		rows = append(rows, table.Row{
			truncate(e.GetExecutionId(), 20),
			truncate(e.GetScriptName(), 18),
			execStatusShort(e.GetStatus()),
			formatDuration(e.GetDuration()),
			boolMark(e.GetSucceeded()),
		})
	}
	m.execTbl.SetRows(rows)
}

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
		// Bound the error so a long message plus the zone hint cannot wrap and
		// steal a row from the output viewport.
		parts = append(parts, errorStyle.Render(truncate(m.err, width/2)))
	}
	zoneHint := map[focusZone]string{
		zoneOutput:  "up/dn j/k scroll  g/G  F follow  e edit  H history",
		zoneForm:    "tab fields  ctrl+e run  ctrl+m mode  esc back",
		zoneHistory: "up/dn select  c cancel  C force  H close",
	}[m.zone]
	line := fmt.Sprintf(" %s   %s", strings.Join(parts, "  "), hintStyle.Render(zoneHint))
	return lipgloss.NewStyle().Width(width).Render(line)
}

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

func (m execModel) renderHistory(width, height int) string {
	if height < 2 {
		height = 2
	}
	m.execTbl.SetHeight(height - 1) // leave room for the title row
	title := headerStyle.Width(width).Render(fmt.Sprintf("Executions (%d)  up/dn select  c cancel  C force  H close", len(m.execs)))
	hint := ""
	if m.zone == zoneHistory {
		hint = hintStyle.Render("  ▸ focused")
	}
	return lipgloss.JoinVertical(lipgloss.Top, title+hint, m.execTbl.View())
}

func (m execModel) outputContent() string {
	var s strings.Builder
	s.WriteString(m.out.String())
	if m.final != nil && m.final.GetError() != "" {
		if s.Len() > 0 {
			s.WriteString("\n")
		}
		s.WriteString(errorStyle.Render("[error] " + m.final.GetError()))
	}
	return s.String()
}

func (m execModel) renderFormPane(width, height int) string {
	var b strings.Builder
	marker := func(on bool) string {
		if on {
			return lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Render("▸ ")
		}
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#555555")).Render("  ")
	}
	label := lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))

	switch m.mode {
	case execLoaded:
		// Bound the picker by the pane height: leave room for the Script label
		// plus the Function and Args rows (3 rows total).
		m.scriptTbl.SetHeight(clampInt(height-3, 1, 6))
		b.WriteString(marker(m.fieldAt(m.focus) == fkScriptTbl))
		b.WriteString(label.Render("Script:"))
		b.WriteString("\n")
		b.WriteString(m.scriptTbl.View())
		b.WriteString("\n")
		b.WriteString(marker(m.fieldAt(m.focus) == fkFn))
		b.WriteString(label.Render("Function: "))
		b.WriteString(m.fnIn.View())
		b.WriteString("\n")
		b.WriteString(marker(m.fieldAt(m.focus) == fkArgs))
		b.WriteString(label.Render("Args: "))
		b.WriteString(m.argsIn.View())
	case execInline:
		// Bound the source area by the pane height, leaving one row for the
		// Source label.
		m.srcArea.SetHeight(clampInt(height-1, 1, height))
		b.WriteString(marker(m.fieldAt(m.focus) == fkSrc))
		b.WriteString(label.Render("Source:"))
		b.WriteString("\n")
		b.WriteString(m.srcArea.View())
	case execFile:
		b.WriteString(marker(m.fieldAt(m.focus) == fkPath))
		b.WriteString(label.Render("Path: "))
		b.WriteString(m.pathIn.View())
	case execNamed:
		b.WriteString(marker(m.fieldAt(m.focus) == fkName))
		b.WriteString(label.Render("Name: "))
		b.WriteString(m.nameIn.View())
		b.WriteString("\n")
		b.WriteString(marker(m.fieldAt(m.focus) == fkFn))
		b.WriteString(label.Render("Function: "))
		b.WriteString(m.fnIn.View())
		b.WriteString("\n")
		b.WriteString(marker(m.fieldAt(m.focus) == fkArgs))
		b.WriteString(label.Render("Args: "))
		b.WriteString(m.argsIn.View())
	}
	return b.String()
}

func scriptNameRows(scripts []*pb.ScriptInfo) []table.Row {
	rows := make([]table.Row, 0, len(scripts))
	for _, s := range scripts {
		rows = append(rows, table.Row{s.GetName()})
	}
	return rows
}

func execStatusShort(s pb.ExecutionStatus) string {
	switch s {
	case pb.ExecutionStatus_EXECUTION_STATUS_PENDING:
		return "PENDING"
	case pb.ExecutionStatus_EXECUTION_STATUS_RUNNING:
		return "RUNNING"
	case pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED:
		return "DONE"
	case pb.ExecutionStatus_EXECUTION_STATUS_FAILED:
		return "FAILED"
	case pb.ExecutionStatus_EXECUTION_STATUS_CANCELLED:
		return "CANCELLED"
	case pb.ExecutionStatus_EXECUTION_STATUS_TIMEOUT:
		return "TIMEOUT"
	}
	return s.String()
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// executeTimeout is the deadline for a synchronous Execute call. Generous so
// long-but-finite function calls complete.
func executeTimeout() time.Duration {
	return 60 * time.Second
}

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

// scrollOutput handles vim + arrow scrolling of the output viewport. Any
// upward movement pauses auto-follow; F and G re-pin to the tail.
func (m execModel) scrollOutput(msg tea.KeyMsg) (execModel, tea.Cmd) {
	prevY := m.viewport.YOffset
	switch msg.String() {
	case "up", "k":
		m.viewport.ScrollUp(1)
	case "down", "j":
		m.viewport.ScrollDown(1)
	case "pgup", "ctrl+u":
		m.viewport.HalfPageUp()
	case "pgdown", "ctrl+d":
		m.viewport.HalfPageDown()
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
	return m.scrollOutput(msg)
}
