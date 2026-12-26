package tui

import (
	"strings"
	"testing"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

func TestShortenPath(t *testing.T) {
	const p = "~/workspace/harnessed/plugins/tmux-nudge"
	for _, c := range []struct {
		width int
		want  string
	}{
		{80, p},
		{34, "~/workspace/…/plugins/tmux-nudge"},
		{30, "~/…/plugins/tmux-nudge"}, // the nearest folders win over the first ones
		{14, "~/…/tmux-nudge"},
		{13, "…/tmux-nudge"},
		{8, "…x-nudge"},
		{4, ""},
	} {
		if got := shortenPath(p, c.width); got != c.want {
			t.Errorf("shortenPath(%d) = %q, want %q", c.width, got, c.want)
		}
	}
}

func TestWindowLabel(t *testing.T) {
	if got := (&model.Window{Index: 1}).Label(); got != "1" {
		t.Errorf("unnamed window = %q", got)
	}
	if got := (&model.Window{Index: 2, Name: "web"}).Label(); got != "2:web" {
		t.Errorf("named window = %q", got)
	}
}

func TestDrawLayoutSideBySide(t *testing.T) {
	w := &model.Window{Width: 81, Height: 20, Panes: []*model.Pane{
		{ID: "%1", Command: "zsh", Left: 0, Top: 0, Width: 40, Height: 20, Active: true},
		{ID: "%2", Tool: "claude", State: model.StateBlocked, Name: "fix", Left: 41, Top: 0, Width: 40, Height: 20},
	}}
	lines := drawLayout(w, 21, 7, Style{Tools: DefaultTools(), ToolMark: true})
	got := make([]string, len(lines))
	for i, l := range lines {
		got[i] = stripANSI(l)
	}
	if got[0] != "┌─────────┬─────────┐" || got[6] != "└─────────┴─────────┘" {
		t.Fatalf("borders:\n%s", strings.Join(got, "\n"))
	}
	if !strings.Contains(got[3], "❯ zsh") || !strings.Contains(got[3], "✻ fix") {
		t.Fatalf("labels:\n%s", strings.Join(got, "\n"))
	}
}
