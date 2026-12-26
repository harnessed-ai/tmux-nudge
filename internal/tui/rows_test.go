package tui

import (
	"testing"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

func fixture() []*model.Machine {
	agent := func(id, name string, s model.State) *model.Pane {
		return &model.Pane{ID: id, Tool: "claude", State: s, Name: name}
	}
	plain := func(id string) *model.Pane { return &model.Pane{ID: id, Command: "zsh"} }
	return []*model.Machine{{
		Name: "This computer", Local: true,
		Sessions: []*model.Session{
			{ID: "$1", Name: "main", Windows: []*model.Window{
				{ID: "@1", Index: 1, Name: "api", Panes: []*model.Pane{agent("%1", "test", model.StateIdle), plain("%2")}},
				{ID: "@2", Index: 2, Name: "shells", Panes: []*model.Pane{plain("%3")}},
				{ID: "@3", Index: 3, Name: "web", Panes: []*model.Pane{agent("%4", "refactor", model.StateBlocked)}},
			}},
		},
	}}
}

func kinds(rows []row) (out []string) {
	for _, r := range rows {
		switch r.kind {
		case rowSession:
			out = append(out, "S:"+r.session.Name)
		case rowWindow:
			out = append(out, "W:"+r.window.Name)
		case rowPane:
			out = append(out, "P:"+r.pane.ID)
		}
	}
	return
}

func eq(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("rows = %v, want %v", got, want)
		}
	}
}

func TestBuildRowsShowAll(t *testing.T) {
	rows := buildRows(fixture(), treeOpts{showSessions: "auto", showAll: true, collapsed: map[string]bool{}})
	eq(t, kinds(rows), "W:api", "P:%1", "P:%2", "W:shells", "P:%3", "W:web", "P:%4")
	if rows[1].depth != 1 || rows[0].depth != 0 {
		t.Fatalf("depths: %d %d", rows[0].depth, rows[1].depth)
	}
}

func TestBuildRowsAgentsOnly(t *testing.T) {
	rows := buildRows(fixture(), treeOpts{showSessions: "auto", collapsed: map[string]bool{}})
	eq(t, kinds(rows), "W:api", "P:%1", "W:web", "P:%4")
}

func TestBuildRowsSessionsAndCollapse(t *testing.T) {
	collapsed := map[string]bool{"m:This computer/s:$1/w:@1": true}
	rows := buildRows(fixture(), treeOpts{showSessions: "on", showAll: true, collapsed: collapsed})
	eq(t, kinds(rows), "S:main", "W:api", "W:shells", "P:%3", "W:web", "P:%4")
	if rows[1].depth != 1 || rows[3].depth != 2 {
		t.Fatalf("session level should indent windows and panes")
	}
}

func TestBuildRowsFilter(t *testing.T) {
	rows := buildRows(fixture(), treeOpts{showSessions: "auto", showAll: true, filter: "REFAC", collapsed: map[string]bool{}})
	eq(t, kinds(rows), "W:web", "P:%4")
	// matching a window name keeps all its panes
	rows = buildRows(fixture(), treeOpts{showSessions: "auto", showAll: true, filter: "api", collapsed: map[string]bool{}})
	eq(t, kinds(rows), "W:api", "P:%1", "P:%2")
}

func TestBuildRowsSortAttention(t *testing.T) {
	rows := buildRows(fixture(), treeOpts{showSessions: "auto", sortBlocked: true, collapsed: map[string]bool{}})
	eq(t, kinds(rows), "W:web", "P:%4", "W:api", "P:%1")
}

func TestCursorStartsOnCurrentPane(t *testing.T) {
	m := newModel(Options{ShowSessions: "auto", ShowAll: true, CurrentPane: "%3"})
	m.machines = fixture()
	m.rebuild()
	m.cursorToDefault()
	if r, _ := m.current(); r.kind != rowPane || r.pane.ID != "%3" {
		t.Fatalf("cursor on %+v, want current pane %%3 despite blocked %%4", r)
	}
	// current pane hidden (agents only, %3 is a shell) → its window row
	m = newModel(Options{ShowSessions: "auto", ShowAll: false, CurrentPane: "%2"})
	m.machines = fixture()
	m.rebuild()
	m.cursorToDefault()
	if r, _ := m.current(); r.kind != rowWindow || r.window.ID != "@1" {
		t.Fatalf("cursor on %+v, want window @1 of hidden current pane", r)
	}
	// unknown current pane → most urgent
	m = newModel(Options{ShowSessions: "auto", ShowAll: true})
	m.machines = fixture()
	m.rebuild()
	m.cursorToDefault()
	if r, _ := m.current(); r.kind != rowPane || r.pane.ID != "%4" {
		t.Fatalf("cursor on %+v, want blocked %%4 as fallback", r)
	}
}

func TestCursorStartAttention(t *testing.T) {
	m := newModel(Options{ShowSessions: "auto", ShowAll: true, CurrentPane: "%3", Start: StartAttention})
	m.machines = fixture()
	m.rebuild()
	m.cursorToDefault()
	if r, _ := m.current(); r.kind != rowPane || r.pane.ID != "%4" {
		t.Fatalf("cursor on %+v, want blocked pane %%4", r)
	}
}

func TestFilterMovesCursorToFirstMatch(t *testing.T) {
	m := newModel(Options{ShowSessions: "auto", ShowAll: true})
	m.machines = fixture()
	m.rebuild()
	m.cursorToDefault() // on blocked %4
	m.filter = "test"
	m.rebuild()
	if r, _ := m.current(); r.kind != rowPane || r.pane.ID != "%1" {
		t.Fatalf("cursor on %+v, want first match %%1", r)
	}
}

func TestMachineHeaderShownByDefault(t *testing.T) {
	ms := []*model.Machine{{Name: "This computer", Local: true, Sessions: []*model.Session{{ID: "$1", Name: "s",
		Windows: []*model.Window{{ID: "@1", Name: "w", Panes: []*model.Pane{{ID: "%1", Tool: "claude", State: model.StateIdle}}}}}}}}
	for setting, want := range map[string]bool{"on": true, "": true, "auto": false, "off": false} {
		m := newModel(Options{ShowMachines: setting})
		m.machines = ms
		m.rebuild()
		if got := len(m.rows) > 0 && m.rows[0].kind == rowMachine; got != want {
			t.Errorf("ShowMachines %q with one machine: header %v, want %v", setting, got, want)
		}
	}
}
