package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

func TestParseTools(t *testing.T) {
	tools := ParseTools("claude=:203 kiro=K mytool=☼:214 bogus", DefaultTools())
	if c := tools["claude"]; c.Icon != "✻" || c.Color != "203" || len(c.Spark) == 0 {
		t.Errorf("claude recolour kept icon+spark: %+v", c)
	}
	if k := tools["kiro"]; k.Icon != "K" || k.Color != "141" {
		t.Errorf("kiro re-icon kept colour: %+v", k)
	}
	if m := tools["mytool"]; m.Icon != "☼" || m.Color != "214" {
		t.Errorf("new tool: %+v", m)
	}
	if _, ok := tools["bogus"]; ok {
		t.Error("entry without = must be ignored")
	}
	if DefaultTools()["claude"].Color != "173" {
		t.Error("ParseTools must not mutate its base")
	}
}

// render returns the plain text of one pane row under a given style.
func render(st Style, p *model.Pane, frame int) string {
	m := newModel(Options{ShowSessions: "auto", ShowMachines: "off", ShowAll: true, Style: st})
	m.width, m.frame = 70, frame
	w := &model.Window{ID: "@1", Index: 1, Name: "api", Panes: []*model.Pane{p}}
	m.machines = []*model.Machine{{Name: "local", Local: true,
		Sessions: []*model.Session{{ID: "$1", Name: "s", Windows: []*model.Window{w}}}}}
	m.rebuild()
	m.View() // computes the tool column width
	return ansi.Strip(m.renderRow(m.rows[1]))
}

func TestPaneRowAllMarkers(t *testing.T) {
	p := &model.Pane{ID: "%1", Tool: "claude", State: model.StateDone, Name: "test"}
	st := DefaultStyle()
	st.UnseenBar, st.UnseenDot = true, true
	row := render(st, p, 0)
	for _, want := range []string{"▌", "✓", "✻", "test", "claude", "•"} {
		if !strings.Contains(row, want) {
			t.Errorf("row %q missing %q", row, want)
		}
	}
}

func TestPaneRowMarkersOff(t *testing.T) {
	st := Style{Busy: BusyOff, Tools: DefaultTools()}
	p := &model.Pane{ID: "%1", Tool: "claude", State: model.StateDone, Name: "test"}
	row := render(st, p, 0)
	for _, unwanted := range []string{"▌", "✻", "claude", "•"} {
		if strings.Contains(row, unwanted) {
			t.Errorf("row %q should not contain %q with everything off", row, unwanted)
		}
	}
}

func TestBusyStyles(t *testing.T) {
	p := &model.Pane{ID: "%0", Tool: "claude", State: model.StateWorking, Name: "w"} // offset 0
	cases := map[string]string{BusyWave: "▁▂▃", BusyTrack: "●∙∙", BusyPhases: "◐", BusyOrbit: "⠋", BusySpark: "·"}
	for style, want := range cases {
		st := DefaultStyle()
		st.Busy = style
		if row := render(st, p, 0); !strings.Contains(row, want) {
			t.Errorf("%s: row %q missing %q", style, row, want)
		}
	}
	st := DefaultStyle()
	st.Busy = BusyWave
	if a, b := render(st, p, 0), render(st, p, 1); a == b {
		t.Error("wave should advance between frames")
	}
}

func TestIdleRowHasNoUnseenMarkers(t *testing.T) {
	p := &model.Pane{ID: "%1", Tool: "kiro", State: model.StateIdle, Name: "quiet"}
	row := render(DefaultStyle(), p, 0)
	if strings.Contains(row, "▌") || strings.Contains(row, "•") {
		t.Errorf("idle row shows unseen marker: %q", row)
	}
	if !strings.Contains(row, "󰊠") || !strings.Contains(row, "kiro") {
		t.Errorf("kiro mark/column missing: %q", row)
	}
}

func TestPanesAnimateOutOfStep(t *testing.T) {
	a := &model.Pane{ID: "%0", Tool: "claude", State: model.StateWorking, Name: "w"}
	b := &model.Pane{ID: "%1", Tool: "claude", State: model.StateWorking, Name: "w"}
	if render(DefaultStyle(), a, 0) == render(DefaultStyle(), b, 0) {
		t.Error("different panes should be at different animation phases")
	}
}

func TestBarAndDotOffByDefault(t *testing.T) {
	p := &model.Pane{ID: "%1", Tool: "claude", State: model.StateDone, Name: "test"}
	row := render(DefaultStyle(), p, 0)
	if strings.Contains(row, "▌") {
		t.Errorf("margin bar should be off by default: %q", row)
	}
	if strings.Contains(row, "•") {
		t.Errorf("dot should be off by default (the blinking ✓ says it): %q", row)
	}
	if strings.Contains(row, "done") {
		t.Errorf("a done row needs no 'done' text next to its ✓: %q", row)
	}
}

func TestHeaderSummary(t *testing.T) {
	var c model.Counts
	for _, s := range []model.State{model.StateBlocked, model.StateError, model.StateWorking,
		model.StateWorking, model.StateDone, model.StateIdle, model.StateIdle} {
		c.Add(s)
	}
	if got, want := ansi.Strip(headerSummary(c, false)), "[Waiting: 2 · Busy: 2]"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
	if got, want := ansi.Strip(headerSummary(c, true)), "[●2 ◐2]"; got != want {
		t.Errorf("compact = %q, want %q", got, want)
	}
	var quiet model.Counts
	quiet.Add(model.StateIdle)
	quiet.Add(model.StateIdle)
	quiet.Add(model.StateDone)
	if got, want := ansi.Strip(headerSummary(quiet, false)), "[Done: 1 · Idle: 2]"; got != want {
		t.Errorf("quiet summary = %q, want %q", got, want)
	}
	if got, want := ansi.Strip(headerSummary(quiet, true)), "[✓1 ○2]"; got != want {
		t.Errorf("quiet compact = %q, want %q", got, want)
	}
	if got := headerSummary(model.Counts{}, false); got != "" {
		t.Errorf("no agents should give no summary (not even []), got %q", got)
	}
}

func TestHeaderRightAlignedAndCompactWhenNarrow(t *testing.T) {
	m := newModel(Options{ShowSessions: "auto", ShowAll: true, Style: DefaultStyle()})
	m.machines = []*model.Machine{{Name: "local", Local: true, Sessions: []*model.Session{{ID: "$1",
		Windows: []*model.Window{{ID: "@1", Panes: []*model.Pane{{ID: "%0", Tool: "claude", State: model.StateWorking}}}}}}}}
	m.width = 60
	h := ansi.Strip(m.header())
	if !strings.HasSuffix(h, "[Busy: 1]") || ansi.StringWidth(h) != 59 { // one-column right margin, like the rows
		t.Errorf("header not right-aligned to width 60: %q (%d)", h, ansi.StringWidth(h))
	}
	m.width = 10 // "[Busy: 1]" no longer fits
	if h := ansi.Strip(m.header()); !strings.Contains(h, "[◐1]") {
		t.Errorf("narrow header should be compact: %q", h)
	}
}

func TestHeaderQuietFallsBackToDoneIdle(t *testing.T) {
	m := newModel(Options{ShowSessions: "auto", ShowAll: true, Style: DefaultStyle()})
	m.width = 60
	panes := []*model.Pane{{ID: "%0", Tool: "claude", State: model.StateIdle}, {ID: "%1", Command: "zsh"}}
	m.machines = []*model.Machine{{Name: "local", Local: true, Sessions: []*model.Session{{ID: "$1",
		Windows: []*model.Window{{ID: "@1", Panes: panes}}}}}}
	if h := ansi.Strip(m.header()); !strings.HasSuffix(h, "[Idle: 1]") {
		t.Errorf("quiet header = %q, want [Idle: 1]", h)
	}
	m.machines[0].Sessions[0].Windows[0].Panes = append(panes, &model.Pane{ID: "%2", Tool: "kiro", State: model.StateWorking})
	if h := ansi.Strip(m.header()); strings.Contains(h, "agent") || !strings.HasSuffix(h, "[Busy: 1]") {
		t.Errorf("header = %q, want only [Busy: 1]", h)
	}
	m.machines[0].Sessions[0].Windows[0].Panes = []*model.Pane{{ID: "%1", Command: "zsh"}}
	if h := m.header(); strings.TrimSpace(ansi.Strip(h)) != "" {
		t.Errorf("no agents → blank header, got %q", ansi.Strip(h))
	}
}

func TestWindowSummary(t *testing.T) {
	cases := []struct {
		panes []*model.Pane
		want  string
	}{
		{[]*model.Pane{{Command: "zsh"}}, ""},
		{[]*model.Pane{{Tool: "claude", State: model.StateIdle}, {Command: "zsh"}}, "(1 agent)"},
		{[]*model.Pane{{Tool: "claude", State: model.StateWorking}, {Tool: "kiro", State: model.StateBlocked},
			{Tool: "codex", State: model.StateIdle}}, "(3 agents)"},
	}
	for _, c := range cases {
		if got := ansi.Strip(windowSummary(&model.Window{Panes: c.panes})); got != c.want {
			t.Errorf("windowSummary = %q, want %q", got, c.want)
		}
	}
}
