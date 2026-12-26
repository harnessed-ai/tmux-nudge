package collect

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

// line builds one list-panes line from a field map keyed by format names.
func line(kv map[string]string) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		parts[i] = kv[strings.TrimSuffix(strings.TrimPrefix(f, "#{"), "}")]
	}
	return strings.Join(parts, sep)
}

func pane(sess, sid, win, wid, widx, id string, extra map[string]string) string {
	kv := map[string]string{
		"session_id": sid, "session_name": sess, "session_attached": "1",
		"window_id": wid, "window_index": widx, "window_name": win, "window_active": "1",
		"pane_id": id, "pane_index": "0", "pane_active": "1", "pane_pid": "100",
		"pane_current_command": "zsh", "pane_current_path": "/tmp/proj", "pane_title": "myhost.local",
		"host": "myhost.local", "host_short": "myhost",
	}
	for k, v := range extra {
		kv[k] = v
	}
	return line(kv)
}

func TestParseGroupsAndFields(t *testing.T) {
	out := strings.Join([]string{
		pane("main", "$1", "api", "@1", "1", "%1", map[string]string{
			"@agent_tool": "claude", "@agent_state": "blocked", "@agent_name": "test",
			"@agent_state_since": "1700000000", "@agent_activity": "Bash: rm -rf build",
			"@agent_pid": "4242", "pane_title": "✳ something",
		}),
		pane("main", "$1", "api", "@1", "1", "%2", map[string]string{"pane_title": "me@myhost: ~/proj"}),
		pane("main", "$1", "web", "@2", "2", "%3", map[string]string{"@nudge_state": "needs-input"}),
		pane("other", "$2", "x", "@3", "1", "%4", nil),
	}, "\n") + "\n"

	m, err := Parse([]byte(out), "local", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Sessions) != 2 || len(m.Sessions[0].Windows) != 2 || len(m.Sessions[0].Windows[0].Panes) != 2 {
		t.Fatalf("bad grouping: %+v", m.Sessions)
	}
	p := m.Sessions[0].Windows[0].Panes[0]
	if p.Tool != "claude" || p.State != model.StateBlocked || p.Name != "test" || p.AgentPID != 4242 ||
		p.Activity != "Bash: rm -rf build" || p.Since.Unix() != 1700000000 {
		t.Fatalf("bad agent pane: %+v", p)
	}
	if got := p.DisplayName(); got != "test" {
		t.Fatalf("display name = %q", got)
	}
	plain := m.Sessions[0].Windows[0].Panes[1]
	if plain.IsAgent() || plain.Title != "" {
		t.Fatalf("plain pane should be non-agent with hostname title dropped: %+v", plain)
	}
	if got := m.Sessions[0].Windows[1].Panes[0].State; got != model.StateBlocked {
		t.Fatalf("nudge_state fallback = %v", got)
	}
}

func TestParseRejectsWrongFieldCount(t *testing.T) {
	if _, err := Parse([]byte("a"+sep+"b\n"), "local", true); err == nil {
		t.Fatal("expected error")
	}
}

func TestDropDead(t *testing.T) {
	out := pane("main", "$1", "api", "@1", "1", "%1", map[string]string{
		"@agent_tool": "claude", "@agent_state": "working", "@agent_pid": "999", "@agent_name_manual": "keep",
	})
	m, _ := Parse([]byte(out), "local", true)
	DropDead(m, func(int) bool { return false })
	p := m.Panes()[0]
	if p.IsAgent() || p.NameManual != "keep" {
		t.Fatalf("dead agent not cleared correctly: %+v", p)
	}
}

func TestClaudeEnricher(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// %1: renamed by the user, no hooks yet. %2: hooks already reported state (kept).
	// %3: dead process (ignored). %4: same pane id but another tmux session (ignored).
	write("1.json", `{"pid":1,"sessionId":"s1","tmux":"main:@1.%1","name":"test","nameSource":"user","status":"busy","kind":"interactive"}`)
	write("2.json", `{"pid":2,"tmux":"main:@1.%2","name":"auto-name","nameSource":"auto","status":"idle"}`)
	write("3.json", `{"pid":3,"tmux":"main:@2.%3","name":"x","nameSource":"user","status":"busy"}`)
	write("4.json", `{"pid":4,"tmux":"elsewhere:@9.%4","name":"y","nameSource":"user","status":"busy"}`)
	write("junk.json", `not json`)

	out := strings.Join([]string{
		pane("main", "$1", "api", "@1", "1", "%1", nil),
		pane("main", "$1", "api", "@1", "1", "%2", map[string]string{"@agent_tool": "claude", "@agent_state": "done"}),
		pane("main", "$1", "web", "@2", "2", "%3", nil),
		pane("main", "$1", "web", "@2", "2", "%4", nil),
	}, "\n")
	m, err := Parse([]byte(out), "local", true)
	if err != nil {
		t.Fatal(err)
	}
	ClaudeEnricher(dir, func(pid int) bool { return pid != 3 })(m)

	ps := m.Panes()
	if p := ps[0]; p.Tool != "claude" || p.State != model.StateWorking || p.DisplayName() != "test" || p.SessionID != "s1" {
		t.Errorf("%%1 not enriched: %+v (name %q)", p, p.DisplayName())
	}
	if p := ps[1]; p.State != model.StateDone || p.AutoName != "auto-name" || p.FallbackName != "" {
		t.Errorf("%%2: hook state must win, auto name only as AutoName: %+v", p)
	}
	if ps[2].IsAgent() {
		t.Errorf("%%3: dead claude must be ignored: %+v", ps[2])
	}
	if ps[3].IsAgent() {
		t.Errorf("%%4: other tmux session must be ignored: %+v", ps[3])
	}
}

func TestSplitTmuxRef(t *testing.T) {
	for in, want := range map[string][2]string{
		"ghostty:@2.%13":   {"ghostty", "%13"},
		"my:sess:@10.%200": {"my:sess", "%200"},
		"garbage":          {"", ""},
	} {
		s, p := splitTmuxRef(in)
		if s != want[0] || p != want[1] {
			t.Errorf("splitTmuxRef(%q) = %q, %q; want %q", in, s, p, want)
		}
	}
}

func TestReconcileState(t *testing.T) {
	base := time.Unix(1_000_000, 0)
	ms := func(d time.Duration) int64 { return base.Add(d).UnixMilli() }
	cases := []struct {
		name   string
		state  model.State
		status string
		at     int64
		want   model.State
	}{
		{"interrupted while working → idle", model.StateWorking, "idle", ms(5 * time.Second), model.StateIdle},
		{"denied permission → idle", model.StateBlocked, "idle", ms(5 * time.Second), model.StateIdle},
		{"missed permission hook → blocked", model.StateWorking, "waiting", ms(5 * time.Second), model.StateBlocked},
		{"done is more precise than idle", model.StateDone, "idle", ms(5 * time.Second), model.StateDone},
		{"stale file ignored", model.StateBlocked, "idle", ms(-5 * time.Second), model.StateBlocked},
		{"same second ignored", model.StateBlocked, "idle", ms(500 * time.Millisecond), model.StateBlocked},
		{"no hook state: fill", model.StateNone, "busy", ms(0), model.StateWorking},
		{"hooks went quiet (parked) → busy", model.StateIdle, "busy", ms(5 * time.Second), model.StateWorking},
		{"busy again after done → working", model.StateDone, "busy", ms(5 * time.Second), model.StateWorking},
		{"waiting while hooks quiet → blocked", model.StateIdle, "waiting", ms(5 * time.Second), model.StateBlocked},
		{"stale busy ignored", model.StateDone, "busy", ms(-5 * time.Second), model.StateDone},
	}
	for _, c := range cases {
		p := &model.Pane{State: c.state, Since: base, Activity: "x"}
		reconcileState(p, claudeSession{Status: c.status, StatusAt: c.at})
		if p.State != c.want {
			t.Errorf("%s: got %v, want %v", c.name, p.State, c.want)
		}
	}
}

func TestClaudeEnricherParkedSession(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// %7's front-end parked its conversation as job j1: its own status is frozen at busy
	// from long ago; the job's session (kind bg, no pane) says idle, just now.
	now := time.Now()
	write("10.json", fmt.Sprintf(`{"pid":10,"sessionId":"old","tmux":"main:@1.%%7","kind":"interactive","status":"busy","statusUpdatedAt":%d,"parkedJobId":"j1"}`, now.Add(-72*time.Hour).UnixMilli()))
	write("11.json", fmt.Sprintf(`{"pid":11,"sessionId":"live","kind":"bg","jobId":"j1","status":"waiting","statusUpdatedAt":%d}`, now.UnixMilli()))
	// %8: parked job gone (its bg session exited): the frozen status must not be used.
	write("12.json", fmt.Sprintf(`{"pid":12,"tmux":"main:@1.%%8","kind":"interactive","status":"busy","statusUpdatedAt":%d,"parkedJobId":"gone"}`, now.UnixMilli()))

	stale := strconv.FormatInt(now.Add(-72*time.Hour).Unix(), 10)
	out := strings.Join([]string{
		pane("main", "$1", "api", "@1", "1", "%7", map[string]string{"@agent_tool": "claude", "@agent_state": "idle", "@agent_state_since": stale}),
		pane("main", "$1", "api", "@1", "1", "%8", map[string]string{"@agent_tool": "claude", "@agent_state": "idle", "@agent_state_since": stale}),
	}, "\n")
	m, err := Parse([]byte(out), "local", true)
	if err != nil {
		t.Fatal(err)
	}
	ClaudeEnricher(dir, func(int) bool { return true })(m)
	ps := m.Panes()
	if ps[0].State != model.StateBlocked || ps[0].AgentPID == 11 {
		t.Errorf("%%7 must take the job's live status (waiting), pid stays the front-end's: %+v", ps[0])
	}
	if ps[1].State != model.StateIdle {
		t.Errorf("%%8: a parked front-end whose job is gone keeps its hook state: %+v", ps[1])
	}
}
