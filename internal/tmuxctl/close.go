package tmuxctl

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// agentOptions are the pane options an agent's end hook clears (agent-hook.sh sessionend).
var agentOptions = []string{
	"@agent_tool", "@agent_state", "@agent_state_since", "@agent_name", "@agent_activity",
	"@agent_session_id", "@agent_pid",
}

// shells are commands that mean "the pane is at a prompt", not running anything.
var shells = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true, "ksh": true,
	"tcsh": true, "csh": true, "nu": true, "xonsh": true, "elvish": true, "login": true,
}

// IsShell reports whether a pane's current command is an interactive shell.
func IsShell(command string) bool {
	return shells[strings.TrimPrefix(filepath.Base(command), "-")]
}

// StopTarget is the process `StopAgent` signals.
type StopTarget struct {
	PID      int  // process to signal
	Group    bool // signal the whole process group (-PID)
	OwnsPane bool // the process is the pane's own command: the pane closes with it
	AgentPID bool // PID came from the agent's own record (@agent_pid / session file)
}

// FindStopTarget decides which process stopping a pane's agent means. agentPID is the
// pid the agent recorded (0 when unknown), panePID the pane's first process, command
// the pane's current command. ok is false when nothing is running to stop (the pane is
// at its shell prompt).
func FindStopTarget(agentPID, panePID int, command string, alive func(int) bool) (StopTarget, bool) {
	if agentPID > 0 && alive(agentPID) {
		return StopTarget{PID: agentPID, OwnsPane: agentPID == panePID, AgentPID: true}, true
	}
	if panePID <= 0 {
		return StopTarget{}, false
	}
	// No pid on record: stop whatever runs in the foreground of the pane's terminal.
	if pg := foregroundGroup(panePID); pg > 0 && pg != panePID {
		return StopTarget{PID: pg, Group: true}, true
	}
	if !IsShell(command) && alive(panePID) {
		return StopTarget{PID: panePID, OwnsPane: true}, true
	}
	return StopTarget{}, false
}

// foregroundGroup is the foreground process group of the terminal pid is attached to.
func foregroundGroup(pid int) int {
	out, err := exec.Command("ps", "-o", "tpgid=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// StopAgent asks the agent to quit (SIGTERM), waits up to grace for it to exit, then
// force-stops it (SIGKILL). Afterwards the pane's agent options are cleared — an agent
// stopped this way often never runs its end hook — and the other plugins are told.
// It blocks; run it off the UI goroutine.
func StopAgent(pane string, t StopTarget, grace time.Duration, alive func(int) bool) error {
	sig := func(s syscall.Signal) error {
		if t.Group {
			return syscall.Kill(-t.PID, s)
		}
		return syscall.Kill(t.PID, s)
	}
	if err := sig(syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	deadline := time.Now().Add(grace)
	for alive(t.PID) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if alive(t.PID) {
		_ = sig(syscall.SIGKILL)
		for i := 0; i < 10 && alive(t.PID); i++ {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if alive(t.PID) {
		return errors.New("still running after SIGKILL")
	}
	ClearAgent(Local, pane)
	return nil
}

// ClearAgent removes the agent options from a pane (if it still exists) and notifies
// the @agent-on-change-* listeners, exactly like the agent's own end hook.
func ClearAgent(t Target, pane string) {
	if _, err := on(t, "display-message", "-p", "-t", pane, "#{pane_id}"); err != nil {
		return // the pane closed with its agent
	}
	var args []string
	for i, o := range agentOptions {
		if i > 0 {
			args = append(args, ";")
		}
		args = append(args, "set-option", "-p", "-u", "-t", pane, o)
	}
	if _, err := on(t, args...); err == nil {
		NotifyListeners(t, pane)
	}
}

// KillPane closes a pane.
func KillPane(t Target, pane string) error {
	_, err := on(t, "kill-pane", "-t", pane)
	return err
}

// KillWindow closes a window.
func KillWindow(t Target, window string) error {
	_, err := on(t, "kill-window", "-t", window)
	return err
}

// CapturePane returns the visible screen of a pane with its colours (escape sequences).
func CapturePane(t Target, pane string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return t.Tmux(ctx, "capture-pane", "-e", "-p", "-t", pane)
}

// StopRemoteAgent stops an agent on another machine: SIGTERM to its recorded pid, SIGKILL
// if it hasn't quit after grace, then the pane's agent options are cleared, as StopAgent
// does locally. It blocks; run it off the UI goroutine.
func StopRemoteAgent(t Target, pane string, pid int, grace time.Duration) error {
	tries := int(grace / (100 * time.Millisecond))
	script := fmt.Sprintf(`p=%d; kill -TERM $p 2>/dev/null; i=0
while kill -0 $p 2>/dev/null && [ $i -lt %d ]; do sleep 0.1; i=$((i+1)); done
if kill -0 $p 2>/dev/null; then kill -KILL $p 2>/dev/null; sleep 0.5; fi
if kill -0 $p 2>/dev/null; then echo "still running after SIGKILL" >&2; exit 1; fi`, pid, tries)
	ctx, cancel := context.WithTimeout(context.Background(), grace+timeout)
	defer cancel()
	if _, err := t.Sh(ctx, script); err != nil {
		return err
	}
	ClearAgent(t, pane)
	return nil
}
