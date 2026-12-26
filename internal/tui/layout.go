package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

// The window preview: the window's pane layout, scaled to the preview area. Each pane is
// a box labelled like its tree row; agent panes are drawn in their state's colour, and
// shared borders join (├ ┤ ┬ ┴ ┼). No pane content, just where everything is.

// Edge bits of a box-drawing cell.
const (
	edgeUp = 1 << iota
	edgeDown
	edgeLeft
	edgeRight
)

var boxRune = map[int]rune{
	edgeUp: '│', edgeDown: '│', edgeUp | edgeDown: '│',
	edgeLeft: '─', edgeRight: '─', edgeLeft | edgeRight: '─',
	edgeDown | edgeRight: '┌', edgeDown | edgeLeft: '┐', edgeUp | edgeRight: '└', edgeUp | edgeLeft: '┘',
	edgeUp | edgeDown | edgeRight: '├', edgeUp | edgeDown | edgeLeft: '┤',
	edgeDown | edgeLeft | edgeRight: '┬', edgeUp | edgeLeft | edgeRight: '┴',
	edgeUp | edgeDown | edgeLeft | edgeRight: '┼',
}

type cell struct {
	edges int
	ch    rune           // label text (0: none)
	style lipgloss.Style // colour of this cell
	set   bool           // style assigned
}

type rect struct{ l, t, r, b int } // inclusive border cells

// layoutBlock renders n lines of width w: a title line, then the layout.
func (m *uiModel) layoutBlock(r row, n, w int) []string {
	out := make([]string, n)
	win := r.window
	title := fmt.Sprintf("%s (%d panes)", win.Label(), len(win.Panes))
	if len(win.Panes) == 1 {
		title = win.Label() + " (1 pane)"
	}
	if win.Zoomed {
		title += " · zoomed"
	}
	head := faint.Render("── ") + dim.Render(truncate(title, w-4)) + " "
	out[0] = head + faint.Render(strings.Repeat("─", max(0, w-ansi.StringWidth(head))))
	for i, l := range drawLayout(win, w, n-1, m.opts.Style) {
		out[i+1] = l
	}
	return out
}

// drawLayout draws the window's panes into a W×H grid of box-drawing characters.
func drawLayout(win *model.Window, W, H int, st Style) []string {
	if W < 3 || H < 2 || win.Width <= 0 || win.Height <= 0 {
		return nil
	}
	grid := make([][]cell, H)
	for y := range grid {
		grid[y] = make([]cell, W)
	}
	// Window coordinates [0, size] onto cells [0, W-1] / [0, H-1].
	sx := func(x int) int { return clampInt(int(float64(x)*float64(W-1)/float64(win.Width)+0.5), 0, W-1) }
	sy := func(y int) int { return clampInt(int(float64(y)*float64(H-1)/float64(win.Height)+0.5), 0, H-1) }

	panes := visiblePanes(win)
	// Plain panes first, then agents from calm to urgent: a shared border takes the
	// colour of the most urgent pane beside it.
	order := make([]*model.Pane, 0, len(panes))
	for _, p := range panes {
		if !p.IsAgent() {
			order = append(order, p)
		}
	}
	for s := model.StateNone; s <= model.StateBlocked; s++ {
		for _, p := range panes {
			if p.IsAgent() && p.State == s {
				order = append(order, p)
			}
		}
	}

	for _, p := range order {
		var b rect
		if win.Zoomed {
			b = rect{0, 0, W - 1, H - 1}
		} else {
			// A pane's border sits just outside it (tmux draws one-cell borders between
			// panes), so neighbours share an edge.
			b = rect{sx(max(p.Left-1, 0)), sy(max(p.Top-1, 0)),
				sx(min(p.Left+p.Width, win.Width)), sy(min(p.Top+p.Height, win.Height))}
		}
		bs := plainDim
		if p.IsAgent() {
			bs = stateStyle(p.State)
		}
		box(grid, b, bs)
		label(grid, b, p, st)
	}

	lines := make([]string, H)
	for y, row := range grid {
		var sb strings.Builder
		var run strings.Builder
		var cur lipgloss.Style
		curSet := false
		flush := func() {
			if run.Len() == 0 {
				return
			}
			if curSet {
				sb.WriteString(cur.Render(run.String()))
			} else {
				sb.WriteString(run.String())
			}
			run.Reset()
		}
		for _, c := range row {
			ch := ' '
			if c.ch != 0 {
				ch = c.ch
			} else if c.edges != 0 {
				ch = boxRune[c.edges]
			}
			if c.set != curSet || (c.set && c.style.GetForeground() != cur.GetForeground()) || (c.set && c.style.GetBold() != cur.GetBold()) {
				flush()
				cur, curSet = c.style, c.set
			}
			run.WriteRune(ch)
		}
		flush()
		lines[y] = sb.String()
	}
	return lines
}

// visiblePanes is every pane, or only the active one when the window is zoomed.
func visiblePanes(win *model.Window) []*model.Pane {
	if !win.Zoomed {
		return win.Panes
	}
	for _, p := range win.Panes {
		if p.Active {
			return []*model.Pane{p}
		}
	}
	return win.Panes
}

func box(grid [][]cell, b rect, s lipgloss.Style) {
	if b.r <= b.l || b.b <= b.t {
		return
	}
	mark := func(x, y, e int) {
		grid[y][x].edges |= e
		grid[y][x].style, grid[y][x].set = s, true
	}
	for x := b.l; x <= b.r; x++ {
		e := 0
		if x > b.l {
			e |= edgeLeft
		}
		if x < b.r {
			e |= edgeRight
		}
		mark(x, b.t, e)
		mark(x, b.b, e)
	}
	for y := b.t; y <= b.b; y++ {
		e := 0
		if y > b.t {
			e |= edgeUp
		}
		if y < b.b {
			e |= edgeDown
		}
		mark(b.l, y, e)
		mark(b.r, y, e)
	}
}

// label centres the pane's tree-row label ("✻ fifo", "❯ zsh") inside its box, cut to fit,
// or leaves it out when the box has no room.
func label(grid [][]cell, b rect, p *model.Pane, st Style) {
	inner := b.r - b.l - 1
	if inner < 3 || b.b-b.t < 2 {
		return
	}
	mark, ms := plainMark, plainText
	ns := plainText
	if p.IsAgent() {
		t := st.tool(p.Tool)
		mark, ms = t.Icon, lipgloss.NewStyle().Foreground(t.Color)
		ns = lipgloss.NewStyle()
		if st.ToolTint {
			ns = ns.Foreground(t.Color)
		}
	}
	if p.Active {
		ns = ns.Bold(true)
	}
	text := []rune(truncate(mark+" "+p.DisplayName(), inner))
	y := b.t + (b.b-b.t)/2
	x := b.l + 1 + (inner-len(text))/2
	for i, r := range text {
		if x+i >= b.r {
			break
		}
		c := &grid[y][x+i]
		c.ch, c.set = r, true
		if i < len([]rune(mark)) {
			c.style = ms
		} else {
			c.style = ns
		}
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
