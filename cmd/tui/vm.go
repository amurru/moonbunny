package main

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	pb "shodow/moonbunny/proto"
)

// vmModel powers tab 6 (Lua VM): live pool + execution stats. Control RPCs
// (ResizePool, CleanupIdleVMs) are server-deferred/Unimplemented, so this tab
// is read-only-but-live by design.
type vmModel struct {
	svc  pb.StatusServiceClient
	vm   *pb.VMStatsResponse
	exec *pb.ExecutionStatsResponse
	err  string
}

type vmStatsMsg struct {
	vm   *pb.VMStatsResponse
	exec *pb.ExecutionStatsResponse
	err  error
}

func newVMModel(svc pb.StatusServiceClient) vmModel {
	return vmModel{svc: svc}
}

func (m vmModel) refresh() tea.Cmd {
	if m.svc == nil {
		return nil
	}
	svc := m.svc
	return func() tea.Msg {
		ctx, cancel := callCtx()
		defer cancel()
		vm, vmErr := svc.GetVMStats(ctx, &pb.VMStatsRequest{})
		exec, execErr := svc.GetExecutionStats(ctx, &pb.ExecutionStatsRequest{})
		var err error
		if vmErr != nil {
			err = vmErr
		} else if execErr != nil {
			err = execErr
		}
		return vmStatsMsg{vm: vm, exec: exec, err: err}
	}
}

// wantsTab is false: the VM tab is read-only and has no navigable fields.
func (m vmModel) wantsTab() bool { return false }

func (m vmModel) Update(msg tea.Msg) (vmModel, tea.Cmd) {
	switch msg := msg.(type) {
	case vmStatsMsg:
		if msg.err != nil {
			m.err = fmt.Sprintf("vm stats: %v", msg.err)
		} else {
			m.vm = msg.vm
			m.exec = msg.exec
			m.err = ""
		}
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "esc" {
			m.err = ""
		}
	}
	return m, nil
}

func (m vmModel) View(width, height int) string {
	var b strings.Builder

	b.WriteString(headerStyle.Width(70).Render("Lua VM Pool"))
	b.WriteString("\n\n")
	if m.vm != nil {
		b.WriteString(renderKeyValue("Pool Size", fmt.Sprintf("%d", m.vm.GetPoolSize())))
		b.WriteString(renderKeyValue("Available", fmt.Sprintf("%d", m.vm.GetAvailable())))
		b.WriteString(renderKeyValue("In Use", fmt.Sprintf("%d", m.vm.GetInUse())))
		b.WriteString(renderKeyValue("Avg Acquire", formatDuration(m.vm.GetAvgAcquireTime())))
		b.WriteString(renderKeyValue("Avg Execution", formatDuration(m.vm.GetAvgExecutionTime())))
		b.WriteString(renderKeyValue("Max Execution", formatDuration(m.vm.GetMaxExecutionTime())))
		b.WriteString(renderKeyValue("Total Acquisitions", fmt.Sprintf("%d", m.vm.GetTotalAcquisitions())))
		b.WriteString(renderKeyValue("Total Releases", fmt.Sprintf("%d", m.vm.GetTotalReleases())))
	} else {
		b.WriteString(emptyStyle.Render("  No VM stats available"))
	}

	b.WriteString("\n")
	b.WriteString(headerStyle.Width(70).Render("Execution Stats"))
	b.WriteString("\n\n")
	if m.exec != nil {
		b.WriteString(renderKeyValue("Total Executions", fmt.Sprintf("%d", m.exec.GetTotalExecutions())))
		b.WriteString(renderKeyValue("Successful", fmt.Sprintf("%d", m.exec.GetSuccessful())))
		b.WriteString(renderKeyValue("Failed", fmt.Sprintf("%d", m.exec.GetFailed())))
		b.WriteString(renderKeyValue("Cancelled", fmt.Sprintf("%d", m.exec.GetCancelled())))
		b.WriteString(renderKeyValue("Timeout", fmt.Sprintf("%d", m.exec.GetTimeout())))
		b.WriteString(renderKeyValue("Avg Time", formatDuration(m.exec.GetAvgExecutionTime())))
		b.WriteString(renderKeyValue("p50 / p95 / p99",
			fmt.Sprintf("%s / %s / %s",
				formatDuration(m.exec.GetP50ExecutionTime()),
				formatDuration(m.exec.GetP95ExecutionTime()),
				formatDuration(m.exec.GetP99ExecutionTime()))))
		if scripts := m.exec.GetScriptsExecuted(); len(scripts) > 0 {
			b.WriteString(renderKeyValue("Top Scripts", topScripts(scripts)))
		}
	} else {
		b.WriteString(emptyStyle.Render("  No execution stats available"))
	}

	b.WriteString("\n")
	b.WriteString(hintStyle.Render("  Pool resize / cleanup RPCs are server-deferred (Unimplemented). Cancelling runs lives in the Executions tab."))

	if m.err != "" {
		b.WriteString("\n\n")
		b.WriteString(errorStyle.Render("  ⚠ " + m.err))
	}
	return b.String()
}

// topScripts returns a compact "name(count), ..." string of the most-run scripts.
func topScripts(counts map[string]int64) string {
	type kv struct {
		name  string
		count int64
	}
	list := make([]kv, 0, len(counts))
	for name, count := range counts {
		list = append(list, kv{name, count})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].count > list[j].count })
	parts := make([]string, 0, len(list))
	for _, e := range list {
		parts = append(parts, fmt.Sprintf("%s(%d)", truncate(e.name, 20), e.count))
	}
	out := strings.Join(parts, ", ")
	return truncate(out, 60)
}
