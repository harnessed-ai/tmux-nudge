package model

import (
	"testing"
	"time"
)

func TestParseState(t *testing.T) {
	cases := map[string]State{
		"": StateNone, "bogus": StateNone,
		"idle": StateIdle, "done": StateDone, "working": StateWorking, "busy": StateWorking,
		"error": StateError, "blocked": StateBlocked, "needs-input": StateBlocked, " Blocked ": StateBlocked,
	}
	for in, want := range cases {
		if got := ParseState(in); got != want {
			t.Errorf("ParseState(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestRollupPicksMostUrgent(t *testing.T) {
	w := &Window{Panes: []*Pane{{State: StateIdle}, {State: StateWorking}, {State: StateNone}}}
	if got := w.Rollup(); got != StateWorking {
		t.Fatalf("rollup = %v, want working", got)
	}
	w.Panes = append(w.Panes, &Pane{State: StateBlocked}, &Pane{State: StateError})
	if got := w.Rollup(); got != StateBlocked {
		t.Fatalf("rollup = %v, want blocked", got)
	}
	if got := (&Window{}).Rollup(); got != StateNone {
		t.Fatalf("empty rollup = %v", got)
	}
}

func TestCountsSummaryOrder(t *testing.T) {
	var c Counts
	for _, s := range []State{StateIdle, StateIdle, StateBlocked, StateWorking, StateNone} {
		c.Add(s)
	}
	if got, want := c.Summary(), "●1 ◐1 ○2"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

func TestDisplayNamePriority(t *testing.T) {
	p := &Pane{Tool: "claude", Path: "/Users/x/proj", Title: "✳ Fix login bug", AutoName: "fix-login"}
	steps := []struct {
		apply func()
		want  string
	}{
		{func() {}, "Fix login bug"},                  // cleaned title
		{func() { p.Title = "" }, "fix-login"},        // agent auto-name
		{func() { p.AutoName = "" }, "claude · proj"}, // tool · dir
		{func() { p.FallbackName = "from-file" }, "from-file"},
		{func() { p.Name = "test" }, "test"},       // /rename via hook
		{func() { p.NameManual = "mine" }, "mine"}, // manual wins
	}
	for i, s := range steps {
		s.apply()
		if got := p.DisplayName(); got != s.want {
			t.Fatalf("step %d: DisplayName = %q, want %q", i, got, s.want)
		}
	}
}

func TestDisplayNameNonAgent(t *testing.T) {
	p := &Pane{ID: "%4", Command: "vim", Title: "some title"}
	if got := p.DisplayName(); got != "vim" {
		t.Fatalf("got %q", got)
	}
}

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"✳ Fix login": "Fix login",
		"⠂ Fix login": "Fix login",
		"  ":          "",
		"✳":           "",
		"Plain title": "Plain title",
	} {
		if got := CleanTitle(in); got != want {
			t.Errorf("CleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAgo(t *testing.T) {
	for d, want := range map[time.Duration]string{
		5 * time.Second: "5s", 3 * time.Minute: "3m", 5 * time.Hour: "5h", 72 * time.Hour: "3d", -time.Second: "0s",
	} {
		if got := Ago(d); got != want {
			t.Errorf("Ago(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestWindowNeedsYou(t *testing.T) {
	w := &Window{Panes: []*Pane{{State: StateWorking}, {State: StateDone}}}
	if got := w.NeedsYou(); got != StateDone {
		t.Fatalf("NeedsYou = %v, want done (working sibling must not hide it)", got)
	}
	w.Panes = append(w.Panes, &Pane{State: StateBlocked})
	if got := w.NeedsYou(); got != StateBlocked {
		t.Fatalf("NeedsYou = %v, want blocked", got)
	}
	if got := (&Window{Panes: []*Pane{{State: StateIdle}}}).NeedsYou(); got != StateNone {
		t.Fatalf("NeedsYou = %v, want none", got)
	}
}
