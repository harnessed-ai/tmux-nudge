package collect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

// claudeSession is the subset of Claude Code's per-process file
// (~/.claude/sessions/<pid>.json) we use. The file is undocumented, so every field is
// optional and anything unexpected is ignored: this enricher only fills gaps the
// @agent_* hooks left (panes started before the hooks were installed, or that haven't
// fired a hook yet) and supplies the session's name.
type claudeSession struct {
	PID        int    `json:"pid"`
	SessionID  string `json:"sessionId"`
	Tmux       string `json:"tmux"` // "<session name>:@<window>.%<pane>"
	Name       string `json:"name"`
	NameSource string `json:"nameSource"`      // "derived" (dir-based), "auto" (summary), or user-set
	Status     string `json:"status"`          // "busy" | "waiting" (permission dialog) | "idle"
	StatusAt   int64  `json:"statusUpdatedAt"` // epoch ms
	Kind       string `json:"kind"`            // "interactive" | "bg" | …
	// Claude Code can move a running conversation into its background host ("park" it as
	// a job). The front-end left in the pane then records the job it parked, and its own
	// status freezes; the job's session (kind "bg", no pane) carries the live status.
	ParkedJob string `json:"parkedJobId"`
	JobID     string `json:"jobId"`
}

// ClaudeSessionsDir is where Claude Code keeps its per-process session files.
func ClaudeSessionsDir() string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".claude")
	}
	return filepath.Join(dir, "sessions")
}

// ClaudeEnricher returns an enricher that reads Claude Code session files from dir.
func ClaudeEnricher(dir string, alive func(int) bool) func(*model.Machine) {
	if alive == nil {
		alive = ProcessAlive
	}
	return func(m *model.Machine) {
		byPane := readClaudeSessions(dir, alive)
		if len(byPane) == 0 {
			return
		}
		for _, s := range m.Sessions {
			for _, w := range s.Windows {
				for _, p := range w.Panes {
					cs, ok := byPane[p.ID]
					if !ok || (cs.session != "" && cs.session != s.Name) {
						continue
					}
					applyClaude(p, cs.claudeSession)
				}
			}
		}
	}
}

type paneClaude struct {
	claudeSession
	session string // tmux session name from the file, to reject pane-id collisions
}

func readClaudeSessions(dir string, alive func(int) bool) map[string]paneClaude {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	var all []claudeSession
	jobs := map[string]claudeSession{} // live background sessions by job id
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var cs claudeSession
		if json.Unmarshal(b, &cs) != nil {
			continue
		}
		if cs.PID > 0 && !alive(cs.PID) {
			continue // stale file from a Claude that exited
		}
		if cs.JobID != "" {
			jobs[cs.JobID] = cs
		}
		all = append(all, cs)
	}
	out := map[string]paneClaude{}
	for _, cs := range all {
		if cs.Tmux == "" || (cs.Kind != "" && cs.Kind != "interactive") {
			continue
		}
		if cs.ParkedJob != "" {
			// Parked: the pane's front-end shows the job, so the job's status is the pane's.
			// With the job gone its frozen status means nothing, so leave the state alone.
			if job, ok := jobs[cs.ParkedJob]; ok {
				cs.Status, cs.StatusAt, cs.SessionID = job.Status, job.StatusAt, job.SessionID
			} else {
				cs.Status, cs.StatusAt = "", 0
			}
		}
		sess, pane := splitTmuxRef(cs.Tmux)
		if pane == "" {
			continue
		}
		out[pane] = paneClaude{claudeSession: cs, session: sess}
	}
	return out
}

// splitTmuxRef splits "<session>:@<window>.%<pane>" into the session name and "%<pane>".
func splitTmuxRef(ref string) (session, pane string) {
	i := strings.LastIndex(ref, ".%")
	if i < 0 {
		return "", ""
	}
	pane = ref[i+1:]
	head := ref[:i]
	if j := strings.LastIndex(head, ":@"); j >= 0 {
		session = head[:j]
	}
	return session, pane
}

func applyClaude(p *model.Pane, cs claudeSession) {
	if p.Tool == "" {
		p.Tool = "claude"
	}
	reconcileState(p, cs)
	if p.SessionID == "" {
		p.SessionID = cs.SessionID
	}
	if p.AgentPID == 0 {
		p.AgentPID = cs.PID
	}
	switch cs.NameSource {
	case "derived", "":
		// "<dir>-<hash>": no better than our own tool · dir fallback.
	case "auto":
		p.AutoName = cs.Name
	default: // set by the user (/rename)
		p.FallbackName = cs.Name
	}
}

// reconcileState merges Claude's own status into the hook-reported state.
//
// Hooks give the detail (done vs idle, activity), but they can miss changes: Claude fires
// no hook when a turn is interrupted (Esc, or denying a permission), and a session parked
// in Claude's background host runs its hooks outside tmux. So when Claude's status file is
// newer than our last state change it wins either way: idle corrects a stale working or
// waiting, busy or waiting corrects a stale idle or done. It also fills panes no hook has
// reported for yet.
func reconcileState(p *model.Pane, cs claudeSession) {
	file := model.ParseState(cs.Status)
	if file == model.StateNone {
		return
	}
	var at time.Time
	if cs.StatusAt > 0 {
		at = time.UnixMilli(cs.StatusAt)
	}
	if p.State == model.StateNone {
		p.State, p.Since = file, at
		return
	}
	// Our state_since has 1s resolution; only trust the file when it is strictly newer.
	if at.IsZero() || !at.After(p.Since.Add(time.Second)) {
		return
	}
	quiet := p.State == model.StateIdle || p.State == model.StateDone
	switch {
	case file == model.StateIdle && (p.State == model.StateWorking || p.State == model.StateBlocked):
		p.State, p.Since, p.Activity = model.StateIdle, at, ""
	case file == model.StateBlocked && (p.State == model.StateWorking || quiet):
		p.State, p.Since = model.StateBlocked, at
	case file == model.StateWorking && quiet:
		p.State, p.Since, p.Activity = model.StateWorking, at, ""
	}
}
