// Package tmuxctl holds the few tmux commands the overview issues.
package tmuxctl

import (
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Run executes `tmux args...` and returns trimmed stdout.
func Run(args ...string) (string, error) {
	out, err := exec.Command("tmux", args...).Output()
	return strings.TrimSpace(string(out)), err
}

// JumpTo switches the current client to the pane (or window, when pane is empty).
// session is a session id ($1), window a window id (@2), pane a pane id (%3).
func JumpTo(session, window, pane string) error {
	args := []string{"switch-client", "-t", session}
	if window != "" {
		args = append(args, ";", "select-window", "-t", window)
	}
	if pane != "" {
		args = append(args, ";", "select-pane", "-t", pane)
	}
	_, err := Run(args...)
	return err
}

// SetPaneOption sets (or, when value is empty, unsets) a pane user option.
func SetPaneOption(t Target, pane, name, value string) error {
	if value == "" {
		_, err := on(t, "set-option", "-p", "-u", "-t", pane, name)
		return err
	}
	_, err := on(t, "set-option", "-p", "-t", pane, name, value)
	return err
}

// MarkSeen turns a "done" pane into "idle" once the user has gone to it, and tells the
// other plugins (the @agent-on-change-* listeners). Same as `agent-hook.sh --seen`.
func MarkSeen(t Target, pane string) error {
	out, err := on(t, "display-message", "-p", "-t", pane, "#{@agent_state}\x1f#{@agent_tool}")
	state, tool, _ := strings.Cut(out, "\x1f")
	if err != nil || state != "done" {
		return err
	}
	if tool == "shell" { // a finished shell command, now seen: nothing left to show
		_, err = on(t, "set-option", "-p", "-u", "-t", pane, "@agent_tool", ";",
			"set-option", "-p", "-u", "-t", pane, "@agent_state", ";",
			"set-option", "-p", "-u", "-t", pane, "@agent_state_since", ";",
			"set-option", "-p", "-u", "-t", pane, "@agent_name")
	} else {
		_, err = on(t, "set-option", "-p", "-t", pane, "@agent_state", "idle", ";",
			"set-option", "-p", "-t", pane, "@agent_state_since", strconv.FormatInt(time.Now().Unix(), 10))
	}
	if err == nil {
		NotifyListeners(t, pane)
	}
	return err
}

// NotifyListeners runs every global @agent-on-change-* command with the pane id appended,
// in the background, the same way agent-hook.sh does after a state change.
func NotifyListeners(t Target, pane string) {
	out, err := on(t, "show-options", "-g")
	if err != nil {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		name, _, _ := strings.Cut(line, " ")
		if !strings.HasPrefix(name, "@agent-on-change") {
			continue
		}
		if cmd, err := on(t, "show-options", "-gqv", name); err == nil && cmd != "" {
			_, _ = on(t, "run-shell", "-b", cmd+" "+pane)
		}
	}
}

// CurrentPane is the pane the user was in when the popup opened.
// Inside display-popup, the client's active pane is still the one underneath.
func CurrentPane() string {
	out, _ := Run("display-message", "-p", "#{pane_id}")
	return out
}

// GlobalOption reads a global tmux option, returning def when unset.
func GlobalOption(name, def string) string {
	out, err := Run("show-option", "-gqv", name)
	if err != nil || out == "" {
		return def
	}
	return out
}

// Options reads several global/user options in one tmux call (a format with each
// option, \x1f-separated). Missing options come back as "".
func Options(names ...string) map[string]string {
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = "#{" + n + "}"
	}
	out, err := Run("display-message", "-p", strings.Join(parts, "\x1f"))
	vals := map[string]string{}
	if err != nil {
		return vals
	}
	f := strings.Split(out, "\x1f")
	for i, n := range names {
		if i < len(f) {
			vals[n] = f[i]
		}
	}
	return vals
}

// MarkSeenFocused marks done panes seen when an attached, focused client is showing
// them. Called from tmux hooks on any pane/window/session change and terminal focus-in.
func MarkSeenFocused() {
	out, err := Run("list-clients", "-F", "#{client_flags}\x1f#{pane_id}\x1f#{@agent_state}")
	if err != nil {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\x1f")
		if len(f) != 3 || f[2] != "done" {
			continue
		}
		if strings.Contains(f[0], "focused") {
			_ = MarkSeen(Local, f[1])
		}
	}
}
