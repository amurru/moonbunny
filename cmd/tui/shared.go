package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"google.golang.org/protobuf/types/known/durationpb"
)

// callCtx returns a context with the standard TUI gRPC timeout. Every RPC
// issued from a tab goes through this so a hung server never freezes the UI.
func callCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

// renderKeyValue renders a "  label: value" line. Moved here from main.go so
// every tab can reuse it.
func renderKeyValue(key, value string) string {
	if value == "" {
		value = "-"
	}
	return fmt.Sprintf("  %s %s\n", labelStyle.Render(key+":"), valueStyle.Render(value))
}

// formatDuration renders a *durationpb.Duration as a human duration.
func formatDuration(d *durationpb.Duration) string {
	if d == nil {
		return "-"
	}
	dur := d.AsDuration()
	switch {
	case dur <= 0:
		return "0s"
	case dur < time.Second:
		return fmt.Sprintf("%dms", dur.Milliseconds())
	case dur < time.Minute:
		return fmt.Sprintf("%.2fs", dur.Seconds())
	default:
		return fmt.Sprintf("%dm %ds", int(dur.Minutes()), int(dur.Seconds())%60)
	}
}

// confirmState is a reusable yes/no overlay. A tab holds one of these; when
// active, it intercepts y/n/esc and renders an overlay via renderConfirmBox.
// The action closure captures whatever data the confirmed action needs (e.g.
// the selected script name) and returns the tea.Cmd that performs the gRPC call.
type confirmState struct {
	prompt string
	action func() tea.Cmd
}

func (c confirmState) active() bool { return c.action != nil }

func (c confirmState) ask(prompt string, action func() tea.Cmd) confirmState {
	return confirmState{prompt: prompt, action: action}
}

func (c confirmState) accept() (confirmState, tea.Cmd) {
	if c.action == nil {
		return c, nil
	}
	cmd := c.action()
	return confirmState{}, cmd
}

func (c confirmState) dismiss() confirmState { return confirmState{} }

// renderConfirmBox renders a bordered confirmation overlay.
func renderConfirmBox(prompt string, width int) string {
	w := width
	if w < 40 {
		w = 40
	}
	if w > 70 {
		w = 70
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#7D56F4")).
		Padding(0, 1).
		Width(w)
	body := fmt.Sprintf("%s\n\n  %s  %s",
		warnStyle.Render("⚠ "+prompt),
		successStyle.Render("[y] yes"),
		errorStyle.Render("[n] no"))
	return box.Render(body)
}

// truncate keeps s to at most n runes, appending "…" if shortened.
func truncate(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// joinArgs splits a comma-separated arg string into a slice, trimming spaces
// and dropping empties. Used by the Execution tab to turn "a, b, c" into args.
func joinArgs(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
