package tui

import (
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// Plain (non-agent) pane rows: "· ❯ zsh  ~/workspace/…/tmux-nudge", in a quiet grey that
// stays readable. The ❯ sits in the tool-mark column so names line up with the agents'.
var (
	plainText = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	plainDim  = lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
)

const plainMark = "❯"

func (m *uiModel) renderPlain(r row, indent string) string {
	p := r.pane
	left := " " + indent + plainDim.Render("·") + " "
	if m.opts.Style.ToolMark {
		left += plainText.Render(plainMark) + " "
	}
	name := p.DisplayName()
	if p.ID == m.opts.CurrentPane {
		left += plainText.Bold(true).Render(name)
	} else {
		left += plainText.Render(name)
	}
	if p.Path != "" {
		avail := m.rowW - lipgloss.Width(left) - 3
		if path := shortenPath(homeRel(p.Path), avail); path != "" {
			left += "  " + plainDim.Render(path)
		}
	}
	return left
}

// homeRel writes paths under $HOME as ~/….
func homeRel(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if strings.HasPrefix(path, home+"/") {
		return "~" + path[len(home):]
	}
	return path
}

// shortenPath fits a path into width columns by cutting the middle, keeping its start
// and its last folder: ~/workspace/harnessed/plugins/tmux-nudge → ~/workspace/…/tmux-nudge.
// Folders are kept whole, from the end first, then from the start. Too narrow for even
// "…/last" (the last folder cut short): "".
func shortenPath(path string, width int) string {
	if runewidth.StringWidth(path) <= width {
		return path
	}
	if width < 6 {
		return ""
	}
	segs := strings.Split(path, "/")
	if len(segs) < 3 {
		return runewidth.Truncate(path, width, "…")
	}
	head, tail := 1, 1 // folders kept from the start / end
	fits := func(h, t int) bool {
		s := strings.Join(segs[:h], "/") + "/…/" + strings.Join(segs[len(segs)-t:], "/")
		return runewidth.StringWidth(s) <= width
	}
	if !fits(head, tail) {
		last := segs[len(segs)-1]
		if s := "…/" + last; runewidth.StringWidth(s) <= width {
			return s
		}
		return "…" + truncateLeft(last, width-1)
	}
	for {
		grew := false
		if head+tail < len(segs) && fits(head, tail+1) {
			tail++
			grew = true
		}
		if head+tail < len(segs) && fits(head+1, tail) {
			head++
			grew = true
		}
		if !grew {
			break
		}
	}
	if head+tail >= len(segs) {
		return path
	}
	return strings.Join(segs[:head], "/") + "/…/" + strings.Join(segs[len(segs)-tail:], "/")
}

// truncateLeft keeps the last width columns of s.
func truncateLeft(s string, width int) string {
	r := []rune(s)
	for i := range r {
		if runewidth.StringWidth(string(r[i:])) <= width {
			return string(r[i:])
		}
	}
	return ""
}
