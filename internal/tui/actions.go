package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/harnessed-ai/tmux-nudge/internal/collect"
	"github.com/harnessed-ai/tmux-nudge/internal/model"
	"github.com/harnessed-ai/tmux-nudge/internal/tmuxctl"
)

// ---- x: stop an agent, close a pane or a window (always after a y/n) ----

type stoppedMsg struct {
	name    string
	err     error
	machine *model.Machine
}

// askClose works out what `x` means for the cursor's row and asks to confirm it:
// an agent row stops the agent (its pane stays, back at the shell); any other pane row
// closes the pane; a window row closes the window. Sessions and machines: nothing.
func (m *uiModel) askClose() {
	r, ok := m.current()
	if !ok {
		return
	}
	if r.machine.Err != nil {
		m.status = r.machine.Name + " isn't connected: R to reconnect"
		return
	}
	t := m.target(r.machine)
	switch r.kind {
	case rowPane:
		p := r.pane
		where := paneLabel(r)
		if p.IsAgent() && p.Tool != "shell" && !r.machine.Local && p.AgentPID > 0 {
			// Another machine: stop the pid the agent recorded, over ssh.
			prompt := fmt.Sprintf("Stop %s “%s” in %s on %s?", toolName(p), p.DisplayName(), where, r.machine.Name)
			if p.AgentPID == p.PID {
				prompt += " Its pane closes too." + lastOf(r)
			}
			name := p.DisplayName()
			m.ask(prompt, func() tea.Cmd {
				m.status = "stopping " + name + "…"
				return func() tea.Msg {
					return stoppedMsg{name, tmuxctl.StopRemoteAgent(t, p.ID, p.AgentPID, stopGrace), r.machine}
				}
			})
			return
		}
		if p.IsAgent() && p.Tool != "shell" && r.machine.Local {
			if t, ok := tmuxctl.FindStopTarget(p.AgentPID, p.PID, p.Command, collect.ProcessAlive); ok {
				prompt := fmt.Sprintf("Stop %s “%s” in %s?", toolName(p), p.DisplayName(), where)
				if t.OwnsPane { // started as the pane's own command: no shell to return to
					prompt += " Its pane closes too." + lastOf(r)
				}
				name := p.DisplayName()
				m.ask(prompt, func() tea.Cmd {
					m.status = "stopping " + name + "…"
					return func() tea.Msg {
						return stoppedMsg{name, tmuxctl.StopAgent(p.ID, t, stopGrace, collect.ProcessAlive), nil}
					}
				})
				return
			}
		}
		what := p.Command
		if p.IsAgent() {
			what = p.DisplayName()
		}
		prompt := fmt.Sprintf("Close pane %s (%s)?", where, what)
		if !p.IsAgent() && p.Command != "" && !tmuxctl.IsShell(p.Command) {
			prompt = fmt.Sprintf("Close pane %s? %s is running in it.", where, p.Command)
		}
		prompt += lastOf(r)
		m.ask(prompt, func() tea.Cmd {
			m.closed(tmuxctl.KillPane(t, p.ID), "closed pane "+where, r.machine)
			return nil
		})
	case rowWindow:
		w := r.window
		n := 0
		for _, p := range w.Panes {
			if p.IsAgent() {
				n++
			}
		}
		label := w.Label()
		prompt := fmt.Sprintf("Close window %s (%s)?", label, agentCount(n))
		if len(r.session.Windows) == 1 {
			prompt += " Session " + r.session.Name + " ends too."
		}
		m.ask(prompt, func() tea.Cmd {
			m.closed(tmuxctl.KillWindow(t, w.ID), "closed window "+label, r.machine)
			return nil
		})
	default:
		m.status = "x closes panes and windows, not sessions"
	}
}

// lastOf warns when closing a pane takes its window (and maybe its session) with it.
func lastOf(r row) string {
	if len(r.window.Panes) > 1 {
		return ""
	}
	if len(r.session.Windows) == 1 {
		return " Session " + r.session.Name + " ends too."
	}
	return fmt.Sprintf(" Window %d:%s closes too.", r.window.Index, r.window.Name)
}

func (m *uiModel) ask(prompt string, run func() tea.Cmd) {
	m.mode, m.confirm = modeConfirm, &pending{prompt: prompt, run: run}
}

func (m *uiModel) closed(err error, ok string, mc *model.Machine) {
	if err != nil {
		m.status = "close failed: " + err.Error()
		return
	}
	m.status = ok
	m.keepIndex = true
	m.poke(mc)
	m.refresh()
}

// paneLabel is a pane's location as the user knows it: "2:web.1".
func paneLabel(r row) string {
	return fmt.Sprintf("%s.%d", r.window.Label(), r.pane.Index)
}

func toolName(p *model.Pane) string {
	if p.Tool != "" {
		return p.Tool
	}
	return "agent"
}

// ---- p: live preview of the selected pane ----

// previewTarget is the pane whose screen the preview captures: only pane rows have one.
// Window rows draw their layout instead (layoutBlock); sessions have no preview.
func previewTarget(r row) (string, string) {
	if r.machine == nil || r.machine.Err != nil || r.kind != rowPane {
		return "", ""
	}
	return r.pane.ID, remoteLabel(r.machine) + paneLabel(r) + "  " + r.pane.DisplayName()
}

// updatePreview re-captures the preview when the selected pane changed, or always
// with force (each refresh tick).
func (m *uiModel) updatePreview(force bool) {
	if !m.previewOn {
		m.previewPane, m.previewLines = "", nil
		return
	}
	var id, title string
	if r, ok := m.current(); ok {
		id, title = previewTarget(r)
	}
	if id == m.previewPane && !force {
		return
	}
	m.previewPane, m.previewTitle, m.previewLines = id, title, nil
	if id == "" {
		return
	}
	r, _ := m.current()
	out, err := tmuxctl.CapturePane(m.target(r.machine), id)
	if err != nil {
		return
	}
	m.previewLines = screenLines(out)
}

// screenLines splits a capture into lines and drops the blank ones at the bottom
// (an agent's screen is mostly empty below its prompt).
func screenLines(out string) []string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// previewBlock renders the preview as n lines of width w: a title line, then the bottom
// of the pane's screen. Colours are reset at each line end so they don't bleed.
func (m *uiModel) previewBlock(n, w int) []string {
	out := make([]string, n)
	if n == 0 || w < 4 {
		return out
	}
	if r, ok := m.current(); ok && r.kind == rowWindow {
		return m.layoutBlock(r, n, w)
	}
	if r, ok := m.current(); ok && r.kind != rowPane {
		return out // sessions (and machines): the tree already shows what's inside
	}
	title := m.previewTitle
	if title == "" {
		title = "no pane"
	}
	head := faint.Render("── ") + dim.Render(truncate(title, w-4)) + " "
	out[0] = head + faint.Render(strings.Repeat("─", max(0, w-ansi.StringWidth(head))))
	lines := m.previewLines
	if room := n - 1; len(lines) > room {
		lines = lines[len(lines)-room:]
	}
	for i, l := range lines {
		out[i+1] = ansi.Truncate(l, w, "") + "\x1b[0m"
	}
	return out
}
