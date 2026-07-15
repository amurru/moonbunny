package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	pb "shodow/moonbunny/proto"
)

// scriptsModel powers tab 4 (Scripts): list/load/unload/reload/validate/info.
type scriptsModel struct {
	svc        pb.ScriptServiceClient
	scripts    []*pb.ScriptInfo
	table      table.Model
	loadForm   bool // load form open
	loadName   textinput.Model
	loadSource textarea.Model
	loadPath   textinput.Model
	loadFocus  int // 0=name 1=source 2=path
	detail     *pb.GetScriptInfoResponse
	validate   *pb.ValidateScriptResponse
	status     string
	err        string
	confirm    confirmState
}

type scriptsListMsg struct {
	scripts []*pb.ScriptInfo
	err     error
}

type scriptInfoMsg struct {
	resp *pb.GetScriptInfoResponse
	err  error
}

type scriptValidateMsg struct {
	resp *pb.ValidateScriptResponse
	err  error
}

type scriptActionResultMsg struct {
	action string
	name   string
	err    error
}

func newScriptsModel(svc pb.ScriptServiceClient) scriptsModel {
	t := table.New(
		table.WithColumns([]table.Column{
			{Title: "Name", Width: 24},
			{Title: "Loaded", Width: 8},
			{Title: "Exports", Width: 28},
			{Title: "Loaded At", Width: 10},
		}),
		table.WithFocused(true),
		table.WithHeight(8),
	)
	name := textinput.New()
	name.Placeholder = "script name"
	name.CharLimit = 64
	src := textarea.New()
	src.Placeholder = "Lua source (multiline)..."
	src.SetHeight(4)
	path := textinput.New()
	path.Placeholder = "/path/to/file.lua (optional, overrides source)"
	path.CharLimit = 256
	return scriptsModel{svc: svc, table: t, loadName: name, loadSource: src, loadPath: path}
}

func (m scriptsModel) refresh() tea.Cmd {
	if m.svc == nil {
		return nil
	}
	svc := m.svc
	return func() tea.Msg {
		ctx, cancel := callCtx()
		defer cancel()
		resp, err := svc.ListScripts(ctx, &pb.ListScriptsRequest{})
		return scriptsListMsg{scripts: resp.GetScripts(), err: err}
	}
}

func (m scriptsModel) selectedName() string {
	if len(m.scripts) == 0 {
		return ""
	}
	row := m.table.SelectedRow()
	if len(row) == 0 {
		return ""
	}
	return row[0]
}

// wantsTab reports whether this tab should capture tab/shift+tab for field
// navigation: true only while the load form is open.
func (m scriptsModel) wantsTab() bool { return m.loadForm }

func (m scriptsModel) Update(msg tea.Msg) (scriptsModel, tea.Cmd) {
	// Confirmation overlay intercepts y/n/esc first.
	if m.confirm.active() {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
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

	// Load form has its own key handling.
	if m.loadForm {
		return m.updateLoadForm(msg)
	}

	switch msg := msg.(type) {
	case scriptsListMsg:
		m.err = ""
		if msg.err != nil {
			m.err = fmt.Sprintf("list scripts: %v", msg.err)
		} else {
			m.scripts = msg.scripts
			m.table.SetRows(scriptRows(msg.scripts))
		}
		return m, nil

	case scriptInfoMsg:
		if msg.err != nil {
			m.err = fmt.Sprintf("get info: %v", msg.err)
			m.detail = nil
		} else {
			m.detail = msg.resp
			m.err = ""
		}
		return m, nil

	case scriptValidateMsg:
		if msg.err != nil {
			m.err = fmt.Sprintf("validate: %v", msg.err)
			m.validate = nil
		} else {
			m.validate = msg.resp
			m.err = ""
		}
		return m, nil

	case scriptActionResultMsg:
		if msg.err != nil {
			m.err = fmt.Sprintf("%s %q: %v", msg.action, msg.name, msg.err)
			m.status = ""
		} else {
			m.err = ""
			m.status = fmt.Sprintf("%s %q ok", msg.action, msg.name)
		}
		return m, m.refresh()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	// Forward sizing/widget events to focused widgets.
	return m, nil
}

func (m scriptsModel) handleKey(msg tea.KeyMsg) (scriptsModel, tea.Cmd) {
	switch msg.String() {
	case "u":
		if name := m.selectedName(); name != "" {
			name := name
			m.confirm = m.confirm.ask(fmt.Sprintf("Unload script %q?", name), func() tea.Cmd {
				return m.unloadCmd(name)
			})
		}
	case "r":
		if name := m.selectedName(); name != "" {
			return m, m.reloadCmd(name)
		}
	case "i":
		if name := m.selectedName(); name != "" {
			return m, m.infoCmd(name)
		}
	case "v":
		if name := m.selectedName(); name != "" {
			return m, m.validateCmd(name)
		}
	case "L":
		m.loadForm = true
		m.loadFocus = 0
		m.loadName.Focus()
		m.loadPath.Blur()
		m.status = ""
		m.err = ""
	case "up", "down":
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		return m, cmd
	case "esc":
		m.detail = nil
		m.validate = nil
		m.status = ""
		m.err = ""
	}
	return m, nil
}

func (m scriptsModel) updateLoadForm(msg tea.Msg) (scriptsModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			m.loadForm = false
			return m, nil
		case "ctrl+s":
			return m.submitLoad()
		case "tab":
			m.loadFocus = (m.loadFocus + 1) % 3
			m.focusLoadField()
			return m, nil
		case "shift+tab":
			m.loadFocus = (m.loadFocus + 2) % 3
			m.focusLoadField()
			return m, nil
		}
	}
	// Route keystrokes to the focused field.
	var cmd tea.Cmd
	switch m.loadFocus {
	case 0:
		m.loadName, cmd = m.loadName.Update(msg)
	case 1:
		m.loadSource, cmd = m.loadSource.Update(msg)
	case 2:
		m.loadPath, cmd = m.loadPath.Update(msg)
	}
	return m, cmd
}

func (m *scriptsModel) focusLoadField() {
	m.loadName.Blur()
	m.loadSource.Blur()
	m.loadPath.Blur()
	switch m.loadFocus {
	case 0:
		m.loadName.Focus()
	case 1:
		m.loadSource.Focus()
	case 2:
		m.loadPath.Focus()
	}
}

func (m scriptsModel) submitLoad() (scriptsModel, tea.Cmd) {
	name := strings.TrimSpace(m.loadName.Value())
	if name == "" {
		m.err = "load: name is required"
		return m, nil
	}
	path := strings.TrimSpace(m.loadPath.Value())
	var source string
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			m.err = fmt.Sprintf("read %q: %v", path, err)
			return m, nil
		}
		source = string(b)
	} else {
		source = m.loadSource.Value()
	}
	if strings.TrimSpace(source) == "" {
		m.err = "load: provide source or a file path"
		return m, nil
	}
	// Reset the form, then issue the load.
	m.loadForm = false
	m.loadSource.Reset()
	m.loadName.SetValue("")
	m.loadPath.SetValue("")
	return m, m.loadCmd(name, source)
}

func (m scriptsModel) loadCmd(name, source string) tea.Cmd {
	svc := m.svc
	return func() tea.Msg {
		ctx, cancel := callCtx()
		defer cancel()
		_, err := svc.LoadScript(ctx, &pb.LoadScriptRequest{Name: name, Source: source})
		return scriptActionResultMsg{action: "load", name: name, err: err}
	}
}

func (m scriptsModel) unloadCmd(name string) tea.Cmd {
	svc := m.svc
	return func() tea.Msg {
		ctx, cancel := callCtx()
		defer cancel()
		_, err := svc.UnloadScript(ctx, &pb.UnloadScriptRequest{Name: name})
		return scriptActionResultMsg{action: "unload", name: name, err: err}
	}
}

func (m scriptsModel) reloadCmd(name string) tea.Cmd {
	svc := m.svc
	return func() tea.Msg {
		ctx, cancel := callCtx()
		defer cancel()
		_, err := svc.ReloadScript(ctx, &pb.ReloadScriptRequest{Name: name})
		return scriptActionResultMsg{action: "reload", name: name, err: err}
	}
}

func (m scriptsModel) infoCmd(name string) tea.Cmd {
	svc := m.svc
	return func() tea.Msg {
		ctx, cancel := callCtx()
		defer cancel()
		resp, err := svc.GetScriptInfo(ctx, &pb.GetScriptInfoRequest{Name: name})
		return scriptInfoMsg{resp: resp, err: err}
	}
}

func (m scriptsModel) validateCmd(name string) tea.Cmd {
	svc := m.svc
	return func() tea.Msg {
		ctx, cancel := callCtx()
		defer cancel()
		resp, err := svc.ValidateScript(ctx, &pb.ValidateScriptRequest{Name: name})
		return scriptValidateMsg{resp: resp, err: err}
	}
}

func (m scriptsModel) View(width, height int) string {
	var b strings.Builder
	b.WriteString(headerStyle.Width(70).Render(fmt.Sprintf("Scripts (%d loaded)", len(m.scripts))))
	b.WriteString("\n\n")
	if len(m.scripts) == 0 {
		b.WriteString(emptyStyle.Render("  No scripts loaded - press L to load one"))
	} else {
		b.WriteString(m.table.View())
	}

	if m.loadForm {
		b.WriteString("\n\n")
		b.WriteString(m.renderLoadForm(width))
	} else {
		b.WriteString("\n")
		b.WriteString(hintStyle.Render("  [L] load  [u] unload  [r] reload  [i] info  [v] validate  [↑/↓] select  [esc] clear"))
	}

	if m.detail != nil {
		b.WriteString("\n\n")
		b.WriteString(m.renderDetail())
	}
	if m.validate != nil {
		b.WriteString("\n\n")
		b.WriteString(m.renderValidate())
	}
	if m.status != "" {
		b.WriteString("\n")
		b.WriteString(successStyle.Render("  ✓ " + m.status))
	}
	if m.err != "" {
		b.WriteString("\n")
		b.WriteString(errorStyle.Render("  ⚠ " + m.err))
	}
	if m.confirm.active() {
		b.WriteString("\n\n")
		b.WriteString(renderConfirmBox(m.confirm.prompt, width))
	}
	return b.String()
}

func (m scriptsModel) renderLoadForm(width int) string {
	var b strings.Builder
	b.WriteString(headerStyle.Width(70).Render("Load Script"))
	b.WriteString("\n\n")
	nameLabel := "  Name:   "
	if m.loadFocus == 0 {
		nameLabel = "▸ Name:   "
	}
	b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("#888888")).Render(nameLabel))
	b.WriteString(m.loadName.View())
	b.WriteString("\n")
	srcLabel := "  Source: "
	if m.loadFocus == 1 {
		srcLabel = "▸ Source: "
	}
	b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("#888888")).Render(srcLabel))
	b.WriteString("\n")
	b.WriteString(m.loadSource.View())
	b.WriteString("\n")
	pathLabel := "  Path:   "
	if m.loadFocus == 2 {
		pathLabel = "▸ Path:   "
	}
	b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("#888888")).Render(pathLabel))
	b.WriteString(m.loadPath.View())
	b.WriteString("\n")
	b.WriteString(hintStyle.Render("  [tab] next field  [ctrl+s] load  [esc] cancel  (path overrides source)"))
	return b.String()
}

func (m scriptsModel) renderDetail() string {
	var b strings.Builder
	b.WriteString(headerStyle.Width(70).Render("Script Info"))
	b.WriteString("\n\n")
	info := m.detail.GetScript()
	b.WriteString(renderKeyValue("Name", info.GetName()))
	b.WriteString(renderKeyValue("Loaded", fmt.Sprintf("%v", info.GetLoaded())))
	if info.GetLoadedAt() != nil {
		b.WriteString(renderKeyValue("Loaded At", info.GetLoadedAt().AsTime().Format("2006-01-02 15:04:05")))
	}
	exports := info.GetExports()
	if len(exports) == 0 {
		b.WriteString(renderKeyValue("Exports", "-"))
	} else {
		b.WriteString(renderKeyValue("Exports", strings.Join(exports, ", ")))
	}
	return b.String()
}

func (m scriptsModel) renderValidate() string {
	var b strings.Builder
	b.WriteString(headerStyle.Width(70).Render("Validation"))
	b.WriteString("\n\n")
	if m.validate.GetValid() {
		b.WriteString("  ")
		b.WriteString(successStyle.Render("✓ valid"))
	} else {
		b.WriteString("  ")
		b.WriteString(errorStyle.Render("✗ invalid"))
	}
	for _, e := range m.validate.GetErrors() {
		b.WriteString("\n")
		b.WriteString(errorStyle.Render(fmt.Sprintf("  %d:%d %s", e.GetLine(), e.GetColumn(), e.GetMessage())))
	}
	for _, w := range m.validate.GetWarnings() {
		b.WriteString("\n")
		b.WriteString(warnStyle.Render("  " + w))
	}
	return b.String()
}

func scriptRows(scripts []*pb.ScriptInfo) []table.Row {
	rows := make([]table.Row, 0, len(scripts))
	for _, s := range scripts {
		loaded := "-"
		if s.GetLoadedAt() != nil {
			loaded = s.GetLoadedAt().AsTime().Format("15:04:05")
		}
		exports := "-"
		if e := s.GetExports(); len(e) > 0 {
			exports = truncate(strings.Join(e, ","), 28)
		}
		rows = append(rows, table.Row{
			s.GetName(),
			boolMark(s.GetLoaded()),
			exports,
			loaded,
		})
	}
	return rows
}

func boolMark(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
