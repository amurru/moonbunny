package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/emptypb"

	pb "shodow/moonbunny/proto"
)

type tab int

const (
	tabDashboard tab = iota
	tabClients
	tabConfig
	tabScripts
	tabExecutions
	tabVM
)

var tabLabels = []string{"1 Dashboard", "2 Clients", "3 Config", "4 Scripts", "5 Executions", "6 VM"}

type serverData struct {
	health  *pb.HealthResponse
	stats   *pb.StatsResponse
	version *pb.VersionResponse
	clients *pb.ListClientsResponse
}

type tickMsg struct{}

type model struct {
	addr    string
	conn    *grpc.ClientConn
	status  pb.StatusServiceClient
	scripts pb.ScriptServiceClient
	exec    pb.ExecutionServiceClient

	width      int
	height     int
	activeTab  tab
	data       serverData
	err        error
	connected  bool
	loading    bool
	spinner    spinner.Model
	lastUpdate time.Time
	table      table.Model // clients table (tab 2)

	scriptsTab scriptsModel
	execTab    execModel
	vmTab      vmModel
}

func newModel(addr string) model {
	s := spinner.New()
	s.Spinner = spinner.MiniDot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4"))

	t := table.New(
		table.WithColumns([]table.Column{
			{Title: "ID", Width: 16},
			{Title: "Address", Width: 20},
			{Title: "User Agent", Width: 24},
			{Title: "Connected At", Width: 20},
			{Title: "Last Active", Width: 20},
			{Title: "Status", Width: 12},
		}),
		table.WithFocused(true),
		table.WithHeight(10),
	)

	return model{
		addr:      addr,
		activeTab: tabDashboard,
		spinner:   s,
		table:     t,
		loading:   true,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, m.connect(), tickCmd())
}

func tickCmd() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg {
		return tickMsg{}
	})
}

func (m model) connect() tea.Cmd {
	return func() tea.Msg {
		conn, err := grpc.NewClient(m.addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			return connectMsg{err: err}
		}
		return connectMsg{conn: conn}
	}
}

type connectMsg struct {
	conn *grpc.ClientConn
	err  error
}

type dataMsg struct {
	data serverData
	err  error
}

func (m model) fetchData() tea.Cmd {
	return func() tea.Msg {
		if m.status == nil {
			return dataMsg{err: fmt.Errorf("not connected")}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		var data serverData
		var errs []string

		health, err := m.status.GetHealth(ctx, &pb.HealthRequest{})
		if err != nil {
			errs = append(errs, fmt.Sprintf("health: %v", err))
		} else {
			data.health = health
		}

		stats, err := m.status.GetStats(ctx, &pb.StatsRequest{})
		if err != nil {
			errs = append(errs, fmt.Sprintf("stats: %v", err))
		} else {
			data.stats = stats
		}

		version, err := m.status.GetVersion(ctx, &emptypb.Empty{})
		if err != nil {
			errs = append(errs, fmt.Sprintf("version: %v", err))
		} else {
			data.version = version
		}

		clients, err := m.status.ListClients(ctx, &pb.ListClientsRequest{})
		if err != nil {
			errs = append(errs, fmt.Sprintf("clients: %v", err))
		} else {
			data.clients = clients
		}

		if len(errs) > 0 {
			return dataMsg{data: data, err: fmt.Errorf("partial fetch: %s", strings.Join(errs, "; "))}
		}
		return dataMsg{data: data}
	}
}

// refreshActive issues the active management tab's data-refresh command so its
// lists/stats stay live on each tick and immediately on tab switch.
func (m model) refreshActive() tea.Cmd {
	switch m.activeTab {
	case tabScripts:
		return m.scriptsTab.refresh()
	case tabExecutions:
		return m.execTab.refresh()
	case tabVM:
		return m.vmTab.refresh()
	}
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case connectMsg:
		if msg.err != nil {
			m.err = msg.err
			m.connected = false
			return m, tea.Quit
		}
		m.conn = msg.conn
		m.status = pb.NewStatusServiceClient(msg.conn)
		m.scripts = pb.NewScriptServiceClient(msg.conn)
		m.exec = pb.NewExecutionServiceClient(msg.conn)
		m.connected = true
		m.loading = false
		m.scriptsTab = newScriptsModel(m.scripts)
		m.execTab = newExecModel(m.exec, m.scripts)
		m.vmTab = newVMModel(m.status)
		return m, m.fetchData()

	case dataMsg:
		m.err = msg.err
		if msg.err == nil || msg.data.health != nil {
			m.data = msg.data
			m.connected = true
			m.lastUpdate = time.Now()
		}
		if msg.err != nil && msg.data.health == nil {
			m.connected = false
		}
		// Do not reschedule here: tickMsg is the single owner of the periodic
		// loop. Re-arming on every dataMsg doubled the pending-tick count each
		// cycle, causing exponential goroutine/RPC growth while connected.
		return m, nil

	case tickMsg:
		cmds := []tea.Cmd{tickCmd()}
		if m.connected {
			cmds = append(cmds, m.fetchData(), m.refreshActive())
		}
		return m, tea.Batch(cmds...)
	}

	// Route any other message (sub-model data msgs, widget events) to the
	// active management tab.
	return m.delegate(msg)
}

func (m model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q":
		if m.conn != nil {
			m.conn.Close()
		}
		return m, tea.Quit
	case "1", "2", "3", "4", "5", "6":
		var n int
		fmt.Sscanf(msg.String(), "%d", &n)
		m.activeTab = tab(n - 1)
		return m, m.refreshActive()
	case "tab", "shift+tab":
		// A sub-model in a text-input/field mode owns tab/shift+tab to move
		// between its fields. Only switch the top-level tab when nothing is
		// capturing field navigation - otherwise this handler swallows the key
		// before the form ever sees it.
		if m.activeWantsTab() {
			return m.delegate(msg)
		}
		if msg.String() == "tab" {
			m.activeTab = (m.activeTab + 1) % tab(len(tabLabels))
		} else {
			m.activeTab = (m.activeTab + tab(len(tabLabels)) - 1) % tab(len(tabLabels))
		}
		return m, m.refreshActive()
	}
	return m.delegate(msg)
}

// delegate forwards a message to the active management sub-model. Dashboard,
// Clients, and Config have no interactive state, so they ignore keys.
func (m model) delegate(msg tea.Msg) (model, tea.Cmd) {
	switch m.activeTab {
	case tabScripts:
		var cmd tea.Cmd
		m.scriptsTab, cmd = m.scriptsTab.Update(msg)
		return m, cmd
	case tabExecutions:
		var cmd tea.Cmd
		m.execTab, cmd = m.execTab.Update(msg)
		return m, cmd
	case tabVM:
		var cmd tea.Cmd
		m.vmTab, cmd = m.vmTab.Update(msg)
		return m, cmd
	}
	return m, nil
}

// activeWantsTab reports whether the active management tab is in a
// text-input/field mode that should receive tab/shift+tab to move between
// fields, instead of switching the top-level tab.
func (m model) activeWantsTab() bool {
	switch m.activeTab {
	case tabScripts:
		return m.scriptsTab.wantsTab()
	case tabExecutions:
		return m.execTab.wantsTab()
	case tabVM:
		return m.vmTab.wantsTab()
	}
	return false
}

func (m model) View() string {
	if m.loading {
		return fmt.Sprintf("\n  %s Connecting to %s...\n", m.spinner.View(), m.addr)
	}

	var b strings.Builder

	b.WriteString(m.renderHeader())
	b.WriteString("\n")
	b.WriteString(m.renderTabs())
	b.WriteString("\n\n")

	switch m.activeTab {
	case tabDashboard:
		b.WriteString(m.renderDashboard())
	case tabClients:
		b.WriteString(m.renderClients())
	case tabConfig:
		b.WriteString(m.renderConfig())
	case tabScripts:
		b.WriteString(m.scriptsTab.View(m.width, m.height))
	case tabExecutions:
		b.WriteString(m.execTab.View(m.width, m.height))
	case tabVM:
		b.WriteString(m.vmTab.View(m.width, m.height))
	}

	if m.err != nil {
		b.WriteString("\n")
		b.WriteString(errorStyle.Render(fmt.Sprintf("  ⚠ %s", m.err)))
	}

	b.WriteString("\n")
	b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("#555555")).Render("  [1-6] tabs  [tab] next  [q] quit"))

	return b.String()
}

func (m model) renderHeader() string {
	connStatus := disconnectedDot + " Disconnected"
	if m.connected {
		connStatus = connectedDot + " Connected"
	}

	title := titleStyle.Render(" moonbunny admin ")
	addr := lipgloss.NewStyle().Foreground(lipgloss.Color("#888888")).Render(m.addr)

	return lipgloss.JoinHorizontal(lipgloss.Top, title, "  ", addr, "  ", connStatus)
}

func (m model) renderTabs() string {
	var styled []string
	for i, t := range tabLabels {
		if tab(i) == m.activeTab {
			styled = append(styled, activeTabStyle.Render(t))
		} else {
			styled = append(styled, tabStyle.Render(t))
		}
	}
	return strings.Join(styled, " ")
}

func (m model) renderDashboard() string {
	var b strings.Builder

	b.WriteString(headerStyle.Width(60).Render("Server Health"))
	b.WriteString("\n\n")

	if m.data.health != nil {
		statusStr := m.data.health.GetStatus().String()
		statusColor := "#04B575"
		if strings.Contains(statusStr, "NOT_SERVING") || strings.Contains(statusStr, "UNKNOWN") {
			statusColor = "#FF6B6B"
		} else if strings.Contains(statusStr, "DEGRADED") {
			statusColor = "#FFD93D"
		}

		b.WriteString(renderKeyValue("Status", lipgloss.NewStyle().Foreground(lipgloss.Color(statusColor)).Bold(true).Render(statusStr)))
		b.WriteString(renderKeyValue("Version", m.data.health.GetVersion()))
		b.WriteString(renderKeyValue("Message", m.data.health.GetMessage()))

		if m.data.health.GetTimestamp() != nil {
			b.WriteString(renderKeyValue("Timestamp", m.data.health.GetTimestamp().AsTime().Format("2006-01-02 15:04:05")))
		}
	} else {
		b.WriteString(errorStyle.Render("  No health data available"))
	}

	b.WriteString("\n")
	b.WriteString(headerStyle.Width(60).Render("Server Statistics"))
	b.WriteString("\n\n")

	if m.data.stats != nil && m.data.stats.GetServer() != nil {
		s := m.data.stats.GetServer()
		b.WriteString(renderKeyValue("Uptime", formatUptime(s.GetUptime())))
		b.WriteString(renderKeyValue("Total Requests", fmt.Sprintf("%d", s.GetTotalRequests())))
		b.WriteString(renderKeyValue("Active Connections", fmt.Sprintf("%d", s.GetActiveConnections())))
		b.WriteString(renderKeyValue("Error Count", fmt.Sprintf("%d", s.GetErrorCount())))
		b.WriteString(renderKeyValue("CPU Usage", fmt.Sprintf("%.1f%%", s.GetCpuUsagePercent())))
		b.WriteString(renderKeyValue("Memory Used", fmt.Sprintf("%d MB", s.GetMemoryUsedMb())))
		b.WriteString(renderKeyValue("Goroutines", fmt.Sprintf("%d", s.GetGoroutines())))
	} else {
		b.WriteString(errorStyle.Render("  No server stats available"))
	}

	if m.data.stats != nil && m.data.stats.GetExecutions() != nil {
		b.WriteString("\n")
		b.WriteString(headerStyle.Width(60).Render("Execution Statistics"))
		b.WriteString("\n\n")

		e := m.data.stats.GetExecutions()
		b.WriteString(renderKeyValue("Total Executions", fmt.Sprintf("%d", e.GetTotalExecutions())))
		b.WriteString(renderKeyValue("Successful", fmt.Sprintf("%d", e.GetSuccessful())))
		b.WriteString(renderKeyValue("Failed", fmt.Sprintf("%d", e.GetFailed())))
		b.WriteString(renderKeyValue("Cancelled", fmt.Sprintf("%d", e.GetCancelled())))
		b.WriteString(renderKeyValue("Timeout", fmt.Sprintf("%d", e.GetTimeout())))
	}

	if m.data.stats != nil && m.data.stats.GetVm() != nil {
		b.WriteString("\n")
		b.WriteString(headerStyle.Width(60).Render("VM Pool"))
		b.WriteString("\n\n")

		v := m.data.stats.GetVm()
		b.WriteString(renderKeyValue("Pool Size", fmt.Sprintf("%d", v.GetPoolSize())))
		b.WriteString(renderKeyValue("Available", fmt.Sprintf("%d", v.GetAvailable())))
		b.WriteString(renderKeyValue("In Use", fmt.Sprintf("%d", v.GetInUse())))
		b.WriteString(renderKeyValue("Total Acquisitions", fmt.Sprintf("%d", v.GetTotalAcquisitions())))
		b.WriteString(renderKeyValue("Total Releases", fmt.Sprintf("%d", v.GetTotalReleases())))
	}

	if m.data.version != nil {
		b.WriteString("\n")
		b.WriteString(headerStyle.Width(60).Render("Build Info"))
		b.WriteString("\n\n")

		b.WriteString(renderKeyValue("Version", m.data.version.GetVersion()))
		b.WriteString(renderKeyValue("Git Commit", m.data.version.GetGitCommit()))
		b.WriteString(renderKeyValue("Build Date", m.data.version.GetBuildDate()))
		b.WriteString(renderKeyValue("Go Version", m.data.version.GetGoVersion()))
	}

	return b.String()
}

func (m model) renderClients() string {
	var b strings.Builder

	b.WriteString(headerStyle.Width(70).Render("Connected Clients"))
	b.WriteString("\n\n")

	if m.data.clients == nil || len(m.data.clients.GetClients()) == 0 {
		b.WriteString(emptyStyle.Render("  No clients connected"))
		return b.String()
	}

	rows := make([]table.Row, 0, len(m.data.clients.GetClients()))
	for _, c := range m.data.clients.GetClients() {
		status := "disconnected"
		if c.GetIsConnected() {
			status = "connected"
		}

		connectedAt := ""
		if c.GetConnectedAt() != nil {
			connectedAt = c.GetConnectedAt().AsTime().Format("15:04:05")
		}

		lastActive := ""
		if c.GetLastActive() != nil {
			lastActive = c.GetLastActive().AsTime().Format("15:04:05")
		}

		rows = append(rows, table.Row{
			c.GetId(),
			c.GetAddress(),
			c.GetUserAgent(),
			connectedAt,
			lastActive,
			status,
		})
	}

	m.table.SetRows(rows)
	b.WriteString(m.table.View())

	b.WriteString("\n")
	b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("#888888")).Render(fmt.Sprintf("  Total: %d clients", m.data.clients.GetTotalCount())))

	return b.String()
}

func (m model) renderConfig() string {
	var b strings.Builder

	b.WriteString(headerStyle.Width(60).Render("Server Configuration"))
	b.WriteString("\n\n")

	b.WriteString(renderKeyValue("gRPC Address", m.addr))

	if m.data.version != nil {
		b.WriteString(renderKeyValue("Server Version", m.data.version.GetVersion()))
	}

	if m.data.health != nil {
		b.WriteString(renderKeyValue("Health Status", m.data.health.GetStatus().String()))
		b.WriteString(renderKeyValue("Health Message", m.data.health.GetMessage()))
	}

	if m.data.stats != nil && m.data.stats.GetServer() != nil {
		s := m.data.stats.GetServer()
		b.WriteString(renderKeyValue("Max Memory", fmt.Sprintf("%d MB", s.GetMemoryUsedMb())))
		b.WriteString(renderKeyValue("Active Connections", fmt.Sprintf("%d", s.GetActiveConnections())))
	}

	if m.data.stats != nil && m.data.stats.GetVm() != nil {
		v := m.data.stats.GetVm()
		b.WriteString(renderKeyValue("VM Pool Size", fmt.Sprintf("%d", v.GetPoolSize())))
	}

	b.WriteString("\n")
	b.WriteString(headerStyle.Width(60).Render("Connection"))
	b.WriteString("\n\n")

	b.WriteString(renderKeyValue("Address", m.addr))
	b.WriteString(renderKeyValue("Status", connectedDot+" Connected"))
	b.WriteString(renderKeyValue("Last Update", m.lastUpdate.Format("15:04:05")))

	return b.String()
}

func formatUptime(ts interface{}) string {
	if ts == nil {
		return "unknown"
	}

	switch t := ts.(type) {
	case interface{ AsTime() time.Time }:
		d := time.Since(t.AsTime())
		if d < time.Minute {
			return fmt.Sprintf("%ds", int(d.Seconds()))
		}
		if d < time.Hour {
			return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
		}
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return "unknown"
}

func main() {
	addr := flag.String("addr", "localhost:50051", "gRPC server address")
	flag.Parse()

	p := tea.NewProgram(
		newModel(*addr),
		tea.WithAltScreen(),
	)

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
