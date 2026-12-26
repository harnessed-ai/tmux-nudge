package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

func TestSessionRowTotals(t *testing.T) {
	s := &model.Session{ID: "$1", Name: "infra", Windows: []*model.Window{
		{ID: "@1", Index: 1, Name: "a", Panes: []*model.Pane{
			{ID: "%1", Tool: "claude", State: model.StateBlocked},
			{ID: "%2", Tool: "claude", State: model.StateWorking},
		}},
		{ID: "@2", Index: 2, Name: "b", Panes: []*model.Pane{
			{ID: "%3", Tool: "codex", State: model.StateWorking},
			{ID: "%4"},
		}},
	}}
	m := newModel(Options{})
	m.width, m.rowW = 80, 80
	got := m.renderRow(row{kind: rowSession, session: s, machine: &model.Machine{Local: true}})
	if !strings.HasPrefix(stripANSI(got), " ▾ infra") || !strings.HasSuffix(stripANSI(got), "[Waiting: 1 · Busy: 2]") {
		t.Fatalf("session row = %q", stripANSI(got))
	}
}

func TestScreenLinesDropsTrailingBlanks(t *testing.T) {
	got := screenLines("one\n\x1b[1mtwo\x1b[0m\n   \n\x1b[0m\n\n")
	if len(got) != 2 || stripANSI(got[1]) != "two" {
		t.Fatalf("screenLines = %q", got)
	}
}

func TestPreviewBlockShowsBottom(t *testing.T) {
	m := newModel(Options{})
	m.previewTitle = "1:api.1  fix"
	m.previewLines = []string{"a", "b", "c", "d"}
	got := m.previewBlock(3, 40)
	if !strings.Contains(stripANSI(got[0]), "1:api.1  fix") || stripANSI(got[1]) != "c" || stripANSI(got[2]) != "d" {
		t.Fatalf("previewBlock = %q", got)
	}
}

func TestPreviewSide(t *testing.T) {
	for _, c := range []struct {
		setting string
		width   int
		on      bool
		want    string
	}{
		{PreviewAuto, 140, true, PreviewRight},
		{PreviewAuto, 90, true, PreviewBottom},
		{PreviewRight, 60, true, PreviewRight},
		{PreviewBottom, 200, true, PreviewBottom},
		{PreviewAuto, 140, false, ""},
	} {
		m := newModel(Options{Preview: c.setting})
		m.width, m.previewOn = c.width, c.on
		if got := m.previewSide(); got != c.want {
			t.Errorf("%s at %d (on=%v) = %q, want %q", c.setting, c.width, c.on, got, c.want)
		}
	}
}

func stripANSI(s string) string { return ansi.Strip(s) }
