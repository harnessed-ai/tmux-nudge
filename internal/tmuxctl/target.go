package tmuxctl

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Target is a tmux server to run commands on: this computer's, or one on an ssh host.
type Target interface {
	// Tmux runs `tmux args...` and returns its stdout. Errors carry stderr.
	Tmux(ctx context.Context, args ...string) (string, error)
	// Sh runs a /bin/sh script on the target's machine.
	Sh(ctx context.Context, script string) (string, error)
	// Remote is the ssh host, "" for this computer.
	Remote() string
}

// Local is this computer's tmux server (the one $TMUX names, else the default).
var Local Target = localTarget{}

type localTarget struct{}

func (localTarget) Remote() string { return "" }

func (localTarget) Tmux(ctx context.Context, args ...string) (string, error) {
	return run(exec.CommandContext(ctx, "tmux", args...))
}

func (localTarget) Sh(ctx context.Context, script string) (string, error) {
	return run(exec.CommandContext(ctx, "/bin/sh", "-c", script))
}

// SSH is a tmux server on another machine, reached with ssh. Every call shares one
// connection per host (ControlMaster), so polling every second stays cheap, and none of
// them can prompt (BatchMode): a login that needs you is done with Interactive instead.
type SSH struct {
	Host string   // ssh destination: a Host from ~/.ssh/config, or user@host
	Cmd  []string // the ssh program and any fixed arguments; default "ssh"
}

// remotePath makes tmux findable for non-interactive ssh commands, whose PATH is often
// minimal (Homebrew and /usr/local aren't in it on macOS).
const remotePath = `PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:$HOME/.local/bin"; `

func (s SSH) Remote() string { return s.Host }

func (s SSH) Tmux(ctx context.Context, args ...string) (string, error) {
	return s.Sh(ctx, "exec tmux "+ShellJoin(args))
}

func (s SSH) Sh(ctx context.Context, script string) (string, error) {
	args := append(s.base(), "-o", "BatchMode=yes", s.Host, "--", remotePath+script)
	return run(exec.CommandContext(ctx, args[0], args[1:]...))
}

// Command is the ssh command line that runs script on the host, for running it yourself
// (interactive logins, attaching in a terminal). tty asks ssh for one (-t).
func (s SSH) Command(script string, tty bool) []string {
	args := s.base()
	if tty {
		args = append(args, "-t")
	}
	if script == "" {
		return append(args, s.Host)
	}
	return append(args, s.Host, "--", remotePath+script)
}

// base is ssh with the connection-sharing options.
func (s SSH) base() []string {
	cmd := s.Cmd
	if len(cmd) == 0 {
		cmd = []string{"ssh"}
	}
	return append(append([]string{}, cmd...),
		"-o", "ControlMaster=auto",
		"-o", "ControlPath="+controlPath(),
		"-o", "ControlPersist=10m",
		"-o", "ConnectTimeout=5",
		"-o", "ServerAliveInterval=10",
		"-o", "ServerAliveCountMax=3",
	)
}

// controlPath is where the shared connections live. A short path: unix socket names are
// limited to ~104 bytes on macOS, and %C is a 40-character hash.
func controlPath() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if dir := filepath.Join(home, ".ssh"); isDir(dir) {
			return filepath.Join(dir, "nudge-%C")
		}
	}
	return "/tmp/nudge-%C"
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ShellJoin quotes args for a POSIX shell.
func ShellJoin(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = ShellQuote(a)
	}
	return strings.Join(q, " ")
}

// ShellQuote quotes one argument for a POSIX shell.
func ShellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			strings.ContainsRune("@%+=:,./_-", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Error is a failed command, with what it printed on stderr.
type Error struct {
	Err    error
	Stderr string
}

func (e *Error) Error() string {
	if e.Stderr != "" {
		return e.Stderr
	}
	return e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

func run(cmd *exec.Cmd) (string, error) {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return string(out), &Error{Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	return string(out), nil
}

// timeout is the default deadline for one command on a target.
const timeout = 8 * time.Second

// on runs `tmux args...` on t with the default deadline and trims the output.
func on(t Target, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := t.Tmux(ctx, args...)
	return strings.TrimSpace(out), err
}

// IsNoServer reports whether err means the target has no tmux server running (a
// reachable machine with nothing to show, not a failure).
func IsNoServer(err error) bool {
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	s := strings.ToLower(e.Stderr)
	return strings.Contains(s, "no server running") || strings.Contains(s, "error connecting to") ||
		strings.Contains(s, "no such file or directory") && strings.Contains(s, "tmux")
}

// OpenRemoteWindow shows a remote machine in a local window running cmd (ssh … tmux
// attach), and switches to it. Each machine keeps one such window, marked with the
// @nudge_watch_remote window option: a later jump re-runs it pointed at the new pane.
func OpenRemoteWindow(host, name, cmd string) error {
	out, _ := Run("list-windows", "-a", "-F", "#{window_id}\x1f#{@nudge_watch_remote}")
	for _, line := range strings.Split(out, "\n") {
		id, h, _ := strings.Cut(line, "\x1f")
		if h == host && id != "" {
			_, err := Run("respawn-pane", "-k", "-t", id, cmd, ";", "switch-client", "-t", id)
			return err
		}
	}
	id, err := Run("new-window", "-P", "-F", "#{window_id}", "-n", name, cmd)
	if err != nil {
		return err
	}
	_, err = Run("set-option", "-w", "-t", id, "@nudge_watch_remote", host)
	return err
}
