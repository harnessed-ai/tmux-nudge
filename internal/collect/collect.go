// Package collect reads tmux servers into model.Machine trees.
//
// All agent state lives in tmux pane options (the @agent_* contract), so reading a
// machine is a single `tmux list-panes -a -F …`. That is what makes remote machines
// cheap later: the same command over ssh.
package collect

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

// Collector produces a snapshot of one machine.
type Collector interface {
	Name() string
	Collect(ctx context.Context) (*model.Machine, error)
}

// sep separates fields. tmux passes \x1f through unescaped, and it can't appear in
// window names, titles or paths in practice (unlike tabs, which can).
const sep = "\x1f"

// fields is the list-panes format, in parse order.
var fields = []string{
	"#{session_id}",
	"#{session_name}",
	"#{session_attached}",
	"#{window_id}",
	"#{window_index}",
	"#{window_name}",
	"#{window_active}",
	"#{pane_id}",
	"#{pane_index}",
	"#{pane_active}",
	"#{pane_pid}",
	"#{pane_current_command}",
	"#{pane_current_path}",
	"#{pane_title}",
	"#{@agent_tool}",
	"#{@agent_state}",
	"#{@agent_state_since}",
	"#{@agent_name}",
	"#{@agent_name_manual}",
	"#{@agent_activity}",
	"#{@agent_session_id}",
	"#{@agent_pid}",
	"#{@nudge_state}", // tmux-nudge, until it adopts @agent_state
	"#{host}",
	"#{host_short}",
	"#{pane_left}", // layout, for the window preview
	"#{pane_top}",
	"#{pane_width}",
	"#{pane_height}",
	"#{window_width}",
	"#{window_height}",
	"#{window_zoomed_flag}",
}

// Format is the -F argument for list-panes.
var Format = strings.Join(fields, sep)

// Parse turns list-panes output into a machine tree, keeping tmux's order.
func Parse(out []byte, machine string, local bool) (*model.Machine, error) {
	m := &model.Machine{Name: machine, Local: local}
	sessions := map[string]*model.Session{}
	windows := map[string]*model.Window{}

	for _, line := range bytes.Split(out, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		f := strings.Split(string(line), sep)
		if len(f) != len(fields) {
			return nil, fmt.Errorf("unexpected list-panes line (%d fields, want %d)", len(f), len(fields))
		}
		get := func(i int) string { return f[i] }

		sid := get(0)
		s := sessions[sid]
		if s == nil {
			s = &model.Session{ID: sid, Name: get(1), Attached: get(2) != "0" && get(2) != ""}
			sessions[sid] = s
			m.Sessions = append(m.Sessions, s)
		}
		// A window linked into several sessions appears once per session.
		wkey := sid + "/" + get(3)
		w := windows[wkey]
		if w == nil {
			w = &model.Window{ID: get(3), Index: atoi(get(4)), Name: get(5), Active: get(6) == "1",
				Width: atoi(get(29)), Height: atoi(get(30)), Zoomed: get(31) == "1"}
			windows[wkey] = w
			s.Windows = append(s.Windows, w)
		}

		p := &model.Pane{
			ID:         get(7),
			Index:      atoi(get(8)),
			Active:     get(9) == "1",
			PID:        atoi(get(10)),
			Command:    get(11),
			Path:       get(12),
			Title:      get(13),
			Tool:       get(14),
			State:      model.ParseState(get(15)),
			Name:       get(17),
			NameManual: get(18),
			Activity:   get(19),
			SessionID:  get(20),
			AgentPID:   atoi(get(21)),
			Left:       atoi(get(25)),
			Top:        atoi(get(26)),
			Width:      atoi(get(27)),
			Height:     atoi(get(28)),
		}
		if p.State == model.StateNone {
			p.State = model.ParseState(get(22))
		}
		if secs, err := strconv.ParseInt(get(16), 10, 64); err == nil && secs > 0 {
			p.Since = time.Unix(secs, 0)
		}
		// tmux defaults a pane's title to the hostname, and shells set "user@host: path";
		// neither says anything about the agent.
		if hostTitle(p.Title, get(23), get(24)) {
			p.Title = ""
		}
		w.Panes = append(w.Panes, p)
	}
	m.LastSeen = time.Now()
	return m, nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// Local reads the tmux server this process talks to ($TMUX, or the default socket).
type Local struct {
	// Enrich runs over each snapshot (e.g. Claude session files). Optional.
	Enrich []func(*model.Machine)
	// Alive reports whether a pid is still running; used to drop stale @agent_* state
	// left behind by an agent that exited without its end hook. Defaults to ProcessAlive.
	Alive func(pid int) bool
}

func (l *Local) Name() string { return "This computer" }

func (l *Local) Collect(ctx context.Context) (*model.Machine, error) {
	out, err := exec.CommandContext(ctx, "tmux", "list-panes", "-a", "-F", Format).Output()
	if err != nil {
		return nil, fmt.Errorf("tmux list-panes: %w", err)
	}
	m, err := Parse(out, l.Name(), true)
	if err != nil {
		return nil, err
	}
	alive := l.Alive
	if alive == nil {
		alive = ProcessAlive
	}
	DropDead(m, alive)
	for _, e := range l.Enrich {
		e(m)
	}
	return m, nil
}

// DropDead clears agent state from panes whose recorded agent process has exited
// (the agent crashed or was killed, so its end hook never ran). The manual name is kept.
func DropDead(m *model.Machine, alive func(int) bool) {
	for _, p := range m.Panes() {
		if p.AgentPID > 0 && !alive(p.AgentPID) {
			manual := p.NameManual
			*p = model.Pane{
				ID: p.ID, Index: p.Index, Active: p.Active, PID: p.PID,
				Command: p.Command, Path: p.Path, Title: p.Title,
				Left: p.Left, Top: p.Top, Width: p.Width, Height: p.Height,
			}
			p.NameManual = manual
		}
	}
}

func hostTitle(title, host, hostShort string) bool {
	if title == "" {
		return false
	}
	for _, h := range []string{host, hostShort} {
		if h != "" && strings.Contains(title, h) {
			return true
		}
	}
	return false
}
