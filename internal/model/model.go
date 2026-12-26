// Package model is the machine → session → window → pane tree the overview renders,
// plus the state ordering and name resolution that turn raw tmux data into rows.
package model

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// State is an agent pane's lifecycle state. Higher values need attention more urgently;
// rollups pick the maximum.
type State int

const (
	StateNone    State = iota // not an agent (or no state reported)
	StateIdle                 // waiting for a prompt, already seen
	StateDone                 // finished a turn you haven't looked at yet
	StateWorking              // busy
	StateError                // failed
	StateBlocked              // needs an answer (permission prompt, question)
)

// ParseState maps the @agent_state value to a State. Unknown values are StateNone.
// nudge's state names are accepted too so its @nudge_state can feed the view.
func ParseState(s string) State {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "idle":
		return StateIdle
	case "done":
		return StateDone
	case "working", "busy", "running":
		return StateWorking
	case "error":
		return StateError
	case "blocked", "needs-input", "waiting":
		return StateBlocked
	}
	return StateNone
}

func (s State) String() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateDone:
		return "done"
	case StateWorking:
		return "working"
	case StateError:
		return "error"
	case StateBlocked:
		return "blocked"
	}
	return ""
}

// Glyph is the single-cell marker drawn in front of a row.
func (s State) Glyph() string {
	switch s {
	case StateIdle:
		return "○"
	case StateDone:
		return "✓"
	case StateWorking:
		return "◐"
	case StateError:
		return "✗"
	case StateBlocked:
		return "●"
	}
	return "·"
}

// Attention reports whether the state should pull the user in (blocked, error, done).
func (s State) Attention() bool {
	return s == StateBlocked || s == StateError || s == StateDone
}

// Pane is one tmux pane, agent or not.
type Pane struct {
	ID      string // %13
	Index   int
	Active  bool // active pane of its window
	Command string
	Title   string
	Path    string
	PID     int

	// Position and size in its window, in cells (for the window layout preview).
	Left, Top, Width, Height int

	// From the @agent_* contract (empty when the pane is not an agent).
	Tool       string
	State      State
	Since      time.Time // zero when unknown
	Name       string    // @agent_name (hook-resolved, e.g. Claude /rename)
	NameManual string    // @agent_name_manual (set from the overview)
	Activity   string
	SessionID  string
	AgentPID   int

	// Filled by enrichers (e.g. Claude's own session files).
	FallbackName string // a name the agent itself reports, used after Name
	AutoName     string // agent's auto-generated name, used after the title
}

// IsAgent reports whether the pane carries any agent information.
func (p *Pane) IsAgent() bool { return p.Tool != "" || p.State != StateNone }

// DisplayName resolves the label shown for the pane:
// manual rename → hook name (e.g. /rename) → agent-reported name → cleaned pane title →
// agent auto-name → "tool · dir". Non-agent panes show their command.
func (p *Pane) DisplayName() string {
	for _, n := range []string{p.NameManual, p.Name, p.FallbackName} {
		if n = strings.TrimSpace(n); n != "" {
			return n
		}
	}
	if !p.IsAgent() {
		if p.Command != "" {
			return p.Command
		}
		return p.ID
	}
	if t := CleanTitle(p.Title); t != "" {
		return t
	}
	if n := strings.TrimSpace(p.AutoName); n != "" {
		return n
	}
	tool := p.Tool
	if tool == "" {
		tool = p.Command
	}
	if p.Path != "" {
		return tool + " · " + filepath.Base(p.Path)
	}
	return tool
}

// CleanTitle strips the spinner/status glyphs agents prefix to the terminal title
// ("✳ Fix login bug", "⠂ Fix login bug") and returns "" for titles that carry no
// information (empty or just the hostname tmux defaults to).
func CleanTitle(t string) string {
	t = strings.TrimLeftFunc(t, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r))
	})
	t = strings.TrimSpace(t)
	if t == "" {
		return ""
	}
	return t
}

// Window is a tmux window and its panes in index order.
type Window struct {
	ID     string // @2
	Index  int
	Name   string
	Active bool // active window of its session
	Panes  []*Pane

	Width, Height int  // in cells
	Zoomed        bool // a pane is zoomed (prefix + z): only it is visible
}

// Label is how the window is written: "2:web", or just "2" when it has no name.
func (w *Window) Label() string {
	if strings.TrimSpace(w.Name) == "" {
		return strconv.Itoa(w.Index)
	}
	return strconv.Itoa(w.Index) + ":" + w.Name
}

// Rollup is the most urgent state among the window's panes.
func (w *Window) Rollup() State {
	s := StateNone
	for _, p := range w.Panes {
		if p.State > s {
			s = p.State
		}
	}
	return s
}

// Counts tallies agent panes by state.
func (w *Window) Counts() Counts {
	var c Counts
	for _, p := range w.Panes {
		c.Add(p.State)
	}
	return c
}

// HasAgents reports whether any pane in the window is an agent.
func (w *Window) HasAgents() bool {
	for _, p := range w.Panes {
		if p.IsAgent() {
			return true
		}
	}
	return false
}

// Session is a tmux session (herdr's "space").
type Session struct {
	ID       string // $1
	Name     string
	Attached bool
	Windows  []*Window
}

// Machine is one tmux server: this computer, or (later) an ssh host.
type Machine struct {
	Name     string
	Local    bool
	Host     string // ssh destination of a remote machine ("" for this computer)
	Sessions []*Session
	Err      error     // last collection error; Sessions holds the last good data
	LastSeen time.Time // last successful collection
	RetryAt  time.Time // a failing remote's next connection attempt
}

// Panes returns every pane on the machine in tree order.
func (m *Machine) Panes() []*Pane {
	var out []*Pane
	for _, s := range m.Sessions {
		for _, w := range s.Windows {
			out = append(out, w.Panes...)
		}
	}
	return out
}

// Counts tallies agent panes by state.
type Counts [StateBlocked + 1]int

// Add counts one pane in state s (StateNone is ignored).
func (c *Counts) Add(s State) {
	if s != StateNone {
		c[s]++
	}
}

// Merge adds another tally.
func (c *Counts) Merge(o Counts) {
	for i := range c {
		c[i] += o[i]
	}
}

// Ordered returns the states with non-zero counts, most urgent first.
func (c Counts) Ordered() []State {
	var out []State
	for s := StateBlocked; s > StateNone; s-- {
		if c[s] > 0 {
			out = append(out, s)
		}
	}
	return out
}

// Summary is a compact "●1 ◐2 ○3" string (empty when there are no agents).
func (c Counts) Summary() string {
	var parts []string
	for _, s := range c.Ordered() {
		parts = append(parts, fmt.Sprintf("%s%d", s.Glyph(), c[s]))
	}
	return strings.Join(parts, " ")
}

// Ago renders a duration as a short age: 5s, 12m, 3h, 2d.
func Ago(d time.Duration) string {
	switch {
	case d < 0:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// NeedsYou is the most urgent state among panes that need attention
// (blocked > error > done), or StateNone. Unlike Rollup, a busy sibling doesn't hide a
// finished pane you haven't looked at.
func (w *Window) NeedsYou() State {
	best := StateNone
	rank := map[State]int{StateDone: 1, StateError: 2, StateBlocked: 3}
	for _, p := range w.Panes {
		if rank[p.State] > rank[best] {
			best = p.State
		}
	}
	return best
}
