package tui

import (
	"fmt"
	"os/exec"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/harnessed-ai/tmux-nudge/internal/collect"
	"github.com/harnessed-ai/tmux-nudge/internal/model"
	"github.com/harnessed-ai/tmux-nudge/internal/tmuxctl"
)

// Remote machines: their header rows, R to reconnect, and jumping into one of their
// panes (a local window attached over ssh).

const (
	localIcon  = "󰌢" // this computer
	remoteIcon = "󰒋" // a machine reached over ssh
)

var (
	// Fixed colours, clear of the state colours: this computer a deeper blue than busy
	// (75), remotes a redder orange than waiting (214).
	localColor  = lipgloss.Color("69")
	remoteColor = lipgloss.Color("208")
	localTag    = lipgloss.NewStyle().Foreground(localColor)
	localName   = lipgloss.NewStyle().Foreground(localColor).Bold(true)
	remoteTag   = lipgloss.NewStyle().Foreground(remoteColor)
	remoteName  = lipgloss.NewStyle().Foreground(remoteColor).Bold(true)
	trouble     = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true) // the ! of a machine that isn't answering
)

// remoteOf is the collector reading a remote machine.
func (m *uiModel) remoteOf(mc *model.Machine) *collect.Remote {
	if mc == nil || mc.Local {
		return nil
	}
	for _, c := range m.opts.Collectors {
		if r, ok := c.(*collect.Remote); ok && (r.Target.Host == mc.Host || r.Label == mc.Name) {
			return r
		}
	}
	return nil
}

// target is where tmux commands for a machine's panes run.
func (m *uiModel) target(mc *model.Machine) tmuxctl.Target {
	if mc == nil || mc.Local {
		return tmuxctl.Local
	}
	if r := m.remoteOf(mc); r != nil {
		return r.Target
	}
	return tmuxctl.SSH{Host: mc.Host}
}

// poke asks a remote machine for a fresh snapshot now, after changing something there,
// instead of waiting for its next poll.
func (m *uiModel) poke(mc *model.Machine) {
	if r := m.remoteOf(mc); r != nil {
		r.RetryNow()
		time.Sleep(150 * time.Millisecond) // usually enough for the answer to be in
	}
}

// machineOf is the machine of the cursor's row.
func (m *uiModel) machineOf() *model.Machine {
	if r, ok := m.current(); ok {
		return r.machine
	}
	return nil
}

// renderMachine draws a machine's header: icon and name, its connection state, and the
// same totals as the session rows.
//
//	󰌢 This computer                         [Busy: 2]
//	󰒋 mini · ssh                 [Waiting: 1 · Busy: 1]
//	󰒋 tower ! · login needed: press R to log in · last seen 5m ago
func (m *uiModel) renderMachine(r row, indent string) string {
	mc := r.machine
	var left string
	if mc.Local {
		left = " " + indent + m.fold(r) + localTag.Render(localIcon) + " " + localName.Render(mc.Name)
	} else {
		left = " " + indent + m.fold(r) + remoteTag.Render(remoteIcon) + " " + remoteName.Render(mc.Name)
	}
	if mc.Err != nil {
		reason, needsYou := collect.Problem(mc.Err)
		if reason != "connecting…" {
			left += " " + trouble.Render("!")
		}
		status := " · " + reason
		switch {
		case needsYou:
			status = stateStyle(model.StateBlocked).Render(status + ": press R to log in")
		case reason == "connecting…":
			status = dim.Render(status)
		default:
			status = errStyle.Render(status)
			if !mc.RetryAt.IsZero() {
				if wait := mc.RetryAt.Sub(m.now); wait > time.Second {
					status += dim.Render(" · retry in " + model.Ago(wait) + " (R now)")
				}
			}
		}
		if !mc.LastSeen.IsZero() {
			status += dim.Render(" · last seen " + lastSeen(mc, m.now))
		}
		return m.justify(left+status, "")
	}
	if !mc.Local {
		left += dim.Render(" · ssh")
	}
	var c model.Counts
	for _, p := range mc.Panes() {
		c.Add(p.State)
	}
	right := headerSummary(c, false)
	if lipgloss.Width(left)+lipgloss.Width(right)+3 > m.rowW {
		right = headerSummary(c, true)
	}
	return m.justify(left, right)
}

type reconnectedMsg struct {
	name string
	err  error
}

// reconnect (R) retries the cursor's machine now. When what's in the way needs you (a
// password, a key passphrase, a new host key), ssh runs right here in the popup so you
// can answer it; that login then carries every later background call (ControlMaster).
func (m *uiModel) reconnect() tea.Cmd {
	mc := m.machineOf()
	r := m.remoteOf(mc)
	if r == nil {
		m.refresh()
		m.status = "refreshed"
		return nil
	}
	if _, needsYou := collect.Problem(mc.Err); needsYou {
		args := r.Target.Command("true", false)
		cmd := exec.Command(args[0], args[1:]...)
		name := mc.Name
		return tea.ExecProcess(cmd, func(err error) tea.Msg {
			r.RetryNow()
			return reconnectedMsg{name, err}
		})
	}
	r.RetryNow()
	m.status = "reconnecting to " + mc.Name + "…"
	return nil
}

// jumpRemote opens the pane in a local window attached to the machine's tmux over ssh,
// reusing the window this machine had before (one per machine). That's tmux inside tmux:
// your prefix goes to this computer's tmux; press it twice to reach the remote one.
func (m *uiModel) jumpRemote(r row) bool {
	if r.machine.Err != nil {
		m.status = r.machine.Name + " isn't connected: R to reconnect"
		return false
	}
	ssh, ok := m.target(r.machine).(tmuxctl.SSH)
	if !ok {
		return false
	}
	attach := []string{"attach-session", "-t", r.session.ID}
	if r.window != nil {
		attach = append(attach, ";", "select-window", "-t", r.window.ID)
	}
	if r.pane != nil {
		attach = append(attach, ";", "select-pane", "-t", r.pane.ID)
	}
	cmd := ssh.Command("exec tmux "+tmuxctl.ShellJoin(attach), true)
	if err := tmuxctl.OpenRemoteWindow(ssh.Host, remoteIcon+" "+r.machine.Name, tmuxctl.ShellJoin(cmd)); err != nil {
		m.status = "jump failed: " + err.Error()
		return false
	}
	if r.pane != nil && m.opts.MarkSeen {
		_ = tmuxctl.MarkSeen(ssh, r.pane.ID)
	}
	return true
}

func remoteLabel(mc *model.Machine) string {
	if mc == nil || mc.Local {
		return ""
	}
	return fmt.Sprintf("%s › ", mc.Name)
}
