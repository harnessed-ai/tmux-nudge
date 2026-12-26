// Package tui is the interactive tree: machines → (sessions) → windows → panes.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"github.com/harnessed-ai/tmux-nudge/internal/collect"
	"github.com/harnessed-ai/tmux-nudge/internal/model"
	"github.com/harnessed-ai/tmux-nudge/internal/tmuxctl"
)

// Options configure the TUI.
type Options struct {
	Collectors   []collect.Collector
	ShowSessions string // on | off | auto
	ShowMachines string // on (default) | off | auto (only with other machines)
	SortBlocked  bool
	ShowAll      bool
	Interval     time.Duration
	CurrentPane  string // pane the user came from (highlighted, and the default cursor)
	Style        Style
	MarkSeen     bool   // jumping to a done pane marks it seen
	Start        string // where the cursor starts: StartCurrent (default) | StartAttention
	Preview      string // PreviewAuto (default) | PreviewBottom | PreviewRight | PreviewOff
}

// Preview layouts. Auto puts the preview beside the tree when the popup is wide enough
// (previewSideMin columns) and below it otherwise.
const (
	PreviewAuto   = "auto"
	PreviewBottom = "bottom"
	PreviewRight  = "right"
	PreviewOff    = "off"

	previewSideMin = 110
)

// stopGrace is how long a stopped agent gets to quit cleanly before it is force-stopped.
const stopGrace = 3 * time.Second

// Cursor start positions.
const (
	StartCurrent   = "current"
	StartAttention = "attention"
)

// Run starts the TUI and blocks until it exits.
func Run(o Options) error {
	if o.Interval <= 0 {
		o.Interval = time.Second
	}
	if o.Style.Tools == nil {
		o.Style.Tools = DefaultTools()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, c := range o.Collectors {
		if s, ok := c.(interface{ Start(context.Context) }); ok {
			s.Start(ctx) // remote machines poll in the background
		}
	}
	m := newModel(o)
	m.refresh()
	m.cursorToDefault()
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

type mode int

const (
	modeNormal mode = iota
	modeFilter
	modeRename
	modeConfirm
)

// pending is an action waiting for its y/n confirmation.
type pending struct {
	prompt string
	run    func() tea.Cmd
}

type uiModel struct {
	opts      Options
	machines  []*model.Machine
	errs      []string
	rows      []row
	cursor    int
	offset    int
	width     int
	height    int
	collapsed map[string]bool
	showAll   bool
	filter    string
	mode      mode
	input     string // filter/rename buffer
	status    string // transient message
	now       time.Time
	frame     int  // animation frame counter
	toolColW  int  // width of the tool column for the visible rows
	rowW      int  // width tree rows are laid out in (narrower with the preview beside)
	keepIndex bool // the cursor's row was just closed: stay at the same position

	confirm *pending

	previewOn    bool
	previewPane  string   // pane shown in the preview
	previewTitle string   // its label
	previewLines []string // its screen, bottom lines with colours
}

func newModel(o Options) *uiModel {
	return &uiModel{
		opts:      o,
		collapsed: map[string]bool{},
		showAll:   o.ShowAll,
		width:     80,
		height:    24,
		now:       time.Now(),
		machines:  make([]*model.Machine, len(o.Collectors)),
		previewOn: o.Preview != PreviewOff,
	}
}

type tickMsg time.Time

func tick(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

type animMsg struct{}

const animInterval = 120 * time.Millisecond

func animTick() tea.Cmd {
	return tea.Tick(animInterval, func(time.Time) tea.Msg { return animMsg{} })
}

func (m *uiModel) Init() tea.Cmd {
	if m.opts.Style.animated() {
		return tea.Batch(tick(m.opts.Interval), animTick())
	}
	return tick(m.opts.Interval)
}

// refresh collects every machine concurrently. A machine that fails keeps its last good
// tree (marked with the error) so a flaky ssh host doesn't blank out.
func (m *uiModel) refresh() {
	m.now = time.Now()
	var wg sync.WaitGroup
	results := make([]*model.Machine, len(m.opts.Collectors))
	errs := make([]error, len(m.opts.Collectors))
	for i, c := range m.opts.Collectors {
		wg.Add(1)
		go func(i int, c collect.Collector) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			results[i], errs[i] = c.Collect(ctx)
		}(i, c)
	}
	wg.Wait()
	m.errs = nil
	for i, c := range m.opts.Collectors {
		if errs[i] != nil {
			prev := m.machines[i]
			var re *collect.RemoteError
			isRemote := errors.As(errs[i], &re)
			if prev == nil && isRemote && re.Last != nil {
				prev = re.Last
			}
			if prev == nil {
				prev = &model.Machine{Name: c.Name()}
			}
			prev.Err = errs[i]
			if isRemote {
				prev.LastSeen, prev.RetryAt = re.LastSeen, re.RetryAt
				if r, ok := c.(*collect.Remote); ok {
					prev.Host = r.Target.Host
				}
			} else {
				// A remote's trouble is shown on its own row; the header is for this computer.
				m.errs = append(m.errs, fmt.Sprintf("%s: %v", c.Name(), errs[i]))
			}
			m.machines[i] = prev
			continue
		}
		m.machines[i] = results[i]
	}
	m.rebuild()
	m.updatePreview(true)
}

func (m *uiModel) rebuild() {
	var key string
	if m.cursor >= 0 && m.cursor < len(m.rows) {
		key = m.rows[m.cursor].key
	}
	m.rows = buildRows(m.machines, treeOpts{
		showMachines: m.opts.ShowMachines != "off" && (m.opts.ShowMachines != "auto" || len(m.machines) > 1),
		showSessions: m.opts.ShowSessions,
		showAll:      m.showAll,
		filter:       m.filter,
		collapsed:    m.collapsed,
		sortBlocked:  m.opts.SortBlocked,
	})
	found := false
	if key != "" {
		for i, r := range m.rows {
			if r.key == key {
				m.cursor, found = i, true
				break
			}
		}
	}
	// The cursor's row was just closed: stay where it was (clamp picks the row now there).
	if !found && m.keepIndex {
		found = true
	}
	m.keepIndex = false
	// The cursor's row was filtered or folded away: go to the first pane (the best match).
	if !found && key != "" {
		for i, r := range m.rows {
			if r.kind == rowPane {
				m.cursor = i
				break
			}
		}
	}
	m.clamp()
}

// cursorToDefault picks where the cursor starts.
//
// StartCurrent (default): the pane you opened the popup from, or its window row when
// that pane is hidden (e.g. a shell pane with non-agent panes hidden); `n` then walks
// the panes that need you. StartAttention: the most urgent pane first (blocked, error,
// done), falling back to the current pane.
func (m *uiModel) cursorToDefault() {
	if m.opts.Start == StartAttention && m.cursorToAttention() {
		return
	}
	if m.cursorToCurrent() {
		return
	}
	if m.opts.Start != StartAttention {
		m.cursorToAttention()
	}
}

func (m *uiModel) cursorToCurrent() bool {
	if m.opts.CurrentPane == "" {
		return false
	}
	for i, r := range m.rows {
		if r.kind == rowPane && r.pane.ID == m.opts.CurrentPane {
			m.cursor = i
			return true
		}
	}
	for i, r := range m.rows {
		if r.kind != rowWindow {
			continue
		}
		for _, p := range r.window.Panes {
			if p.ID == m.opts.CurrentPane {
				m.cursor = i
				return true
			}
		}
	}
	return false
}

func (m *uiModel) cursorToAttention() bool {
	for _, want := range []model.State{model.StateBlocked, model.StateError, model.StateDone} {
		for i, r := range m.rows {
			if r.kind == rowPane && r.pane.State == want {
				m.cursor = i
				return true
			}
		}
	}
	return false
}

func (m *uiModel) clamp() {
	if m.cursor >= len(m.rows) {
		m.cursor = len(m.rows) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	body := m.bodyHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+body {
		m.offset = m.cursor - body + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

// bodyHeight is the number of tree rows on screen.
func (m *uiModel) bodyHeight() int {
	h := m.height - 2 // header + footer
	if m.previewSide() == PreviewBottom {
		h -= m.previewHeight() + 1 // its title line
	}
	if h < 1 {
		h = 1
	}
	return h
}

// previewSide is where the preview goes right now: PreviewRight, PreviewBottom or "".
func (m *uiModel) previewSide() string {
	if !m.previewOn {
		return ""
	}
	switch m.opts.Preview {
	case PreviewRight, PreviewBottom:
		return m.opts.Preview
	}
	if m.width >= previewSideMin {
		return PreviewRight
	}
	return PreviewBottom
}

// previewHeight is the number of screen lines a bottom preview shows (below its title).
func (m *uiModel) previewHeight() int {
	area := m.height - 2
	h := area * 45 / 100
	if area-h-1 < 3 { // keep at least three tree rows
		h = area - 4
	}
	if h < 0 {
		h = 0
	}
	return h
}

// treeWidth is the width of the tree column.
func (m *uiModel) treeWidth() int {
	if m.previewSide() == PreviewRight {
		return m.width / 2
	}
	return m.width
}

func (m *uiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clamp()
	case tickMsg:
		m.refresh()
		return m, tick(m.opts.Interval)
	case reconnectedMsg:
		if msg.err != nil {
			m.status = "couldn't log in to " + msg.name + ": " + msg.err.Error()
		} else {
			m.status = "logged in to " + msg.name + ", reconnecting…"
		}
		return m, nil
	case stoppedMsg:
		if msg.err != nil {
			m.status = "could not stop " + msg.name + ": " + msg.err.Error()
		} else {
			m.status = "stopped " + msg.name
		}
		m.poke(msg.machine)
		m.refresh()
		return m, nil
	case animMsg:
		m.frame++
		return m, animTick()
	case tea.KeyMsg:
		switch m.mode {
		case modeFilter:
			return m.updateFilter(msg)
		case modeRename:
			return m.updateRename(msg)
		case modeConfirm:
			return m.updateConfirm(msg)
		}
		next, cmd := m.updateNormal(msg)
		m.updatePreview(false)
		return next, cmd
	}
	return m, nil
}

func (m *uiModel) updateNormal(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.status = ""
	switch k.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.filter != "" {
			m.filter = ""
			m.rebuild()
			return m, nil
		}
		return m, tea.Quit
	case "j", "down", "ctrl+n":
		m.cursor++
	case "k", "up", "ctrl+p":
		m.cursor--
	case "g", "home":
		m.cursor = 0
	case "G", "end":
		m.cursor = len(m.rows) - 1
	case "ctrl+d", "pgdown":
		m.cursor += m.bodyHeight() / 2
	case "ctrl+u", "pgup":
		m.cursor -= m.bodyHeight() / 2
	case "n", "tab":
		m.nextAttention(1)
	case "N", "shift+tab":
		m.nextAttention(-1)
	case "h", "left":
		m.collapse()
	case "l", "right":
		m.expand()
	case " ":
		if r, ok := m.current(); ok && r.kind != rowPane {
			m.collapsed[r.key] = !m.collapsed[r.key]
			m.rebuild()
		}
	case "a":
		m.showAll = !m.showAll
		m.rebuild()
	case "/":
		m.mode, m.input = modeFilter, m.filter
	case "r":
		if r, ok := m.current(); ok && r.kind == rowPane && r.machine.Err == nil {
			m.mode, m.input = modeRename, r.pane.NameManual
		}
	case "enter":
		if m.jump() {
			return m, tea.Quit
		}
	case "x":
		m.askClose()
	case "p":
		m.previewOn = !m.previewOn
		m.updatePreview(true)
	case "R":
		return m, m.reconnect()
	}
	m.clamp()
	return m, nil
}

func (m *uiModel) updateConfirm(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.confirm
	m.mode, m.confirm = modeNormal, nil
	if p == nil {
		return m, nil
	}
	if s := k.String(); s != "y" && s != "Y" {
		m.status = "cancelled"
		return m, nil
	}
	m.status = ""
	return m, p.run()
}

func (m *uiModel) updateFilter(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.Type {
	case tea.KeyEsc:
		m.mode, m.filter = modeNormal, ""
	case tea.KeyEnter:
		m.mode = modeNormal
	default:
		m.input = editBuffer(m.input, k)
		m.filter = m.input
	}
	m.rebuild()
	return m, nil
}

func (m *uiModel) updateRename(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
	case tea.KeyEnter:
		m.mode = modeNormal
		if r, ok := m.current(); ok && r.kind == rowPane {
			if err := tmuxctl.SetPaneOption(m.target(r.machine), r.pane.ID, "@agent_name_manual", strings.TrimSpace(m.input)); err != nil {
				m.status = "rename failed: " + err.Error()
			}
			m.poke(r.machine)
			m.refresh()
		}
	default:
		m.input = editBuffer(m.input, k)
	}
	return m, nil
}

func editBuffer(buf string, k tea.KeyMsg) string {
	switch k.Type {
	case tea.KeyBackspace:
		if r := []rune(buf); len(r) > 0 {
			return string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		return ""
	case tea.KeyCtrlW:
		t := strings.TrimRight(buf, " ")
		if i := strings.LastIndex(t, " "); i >= 0 {
			return t[:i+1]
		}
		return ""
	case tea.KeyRunes, tea.KeySpace:
		return buf + string(k.Runes)
	}
	return buf
}

func (m *uiModel) current() (row, bool) {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return row{}, false
	}
	return m.rows[m.cursor], true
}

func (m *uiModel) nextAttention(dir int) {
	n := len(m.rows)
	for i := 1; i <= n; i++ {
		j := ((m.cursor+dir*i)%n + n) % n
		if r := m.rows[j]; r.kind == rowPane && r.pane.State.Attention() {
			m.cursor = j
			return
		}
	}
	m.status = "nothing needs attention"
}

func (m *uiModel) collapse() {
	r, ok := m.current()
	if !ok {
		return
	}
	if r.kind != rowPane && !m.collapsed[r.key] {
		m.collapsed[r.key] = true
		m.rebuild()
		return
	}
	// Move to the parent row.
	for i := m.cursor - 1; i >= 0; i-- {
		if m.rows[i].depth < r.depth {
			m.cursor = i
			return
		}
	}
}

func (m *uiModel) expand() {
	r, ok := m.current()
	if !ok || r.kind == rowPane {
		return
	}
	if m.collapsed[r.key] {
		delete(m.collapsed, r.key)
		m.rebuild()
		return
	}
	if m.cursor+1 < len(m.rows) {
		m.cursor++
	}
}

func (m *uiModel) jump() bool {
	r, ok := m.current()
	if !ok || r.kind == rowMachine {
		return false
	}
	if !r.machine.Local {
		return m.jumpRemote(r)
	}
	var err error
	switch r.kind {
	case rowSession:
		err = tmuxctl.JumpTo(r.session.ID, "", "")
	case rowWindow:
		err = tmuxctl.JumpTo(r.session.ID, r.window.ID, "")
	case rowPane:
		err = tmuxctl.JumpTo(r.session.ID, r.window.ID, r.pane.ID)
		if err == nil && m.opts.MarkSeen {
			_ = tmuxctl.MarkSeen(tmuxctl.Local, r.pane.ID)
		}
	}
	if err != nil {
		m.status = "jump failed: " + err.Error()
		return false
	}
	return true
}

// ---- rendering ----

var (
	stateColor = map[model.State]lipgloss.Color{
		model.StateBlocked: lipgloss.Color("214"),
		model.StateError:   lipgloss.Color("196"),
		model.StateWorking: lipgloss.Color("75"),
		model.StateDone:    lipgloss.Color("78"),
		model.StateIdle:    lipgloss.Color("245"),
		model.StateNone:    lipgloss.Color("240"),
	}
	dim      = lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
	faint    = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
	bold     = lipgloss.NewStyle().Bold(true)
	errStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
)

func stateStyle(s model.State) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(stateColor[s])
}

func (m *uiModel) View() string {
	var b strings.Builder
	b.WriteString(m.header())
	b.WriteByte('\n')
	body := m.bodyHeight()
	m.toolColW = 0
	if m.opts.Style.ToolColumn {
		for _, r := range m.rows {
			if r.kind == rowPane && r.pane.IsAgent() {
				if w := lipgloss.Width(r.pane.Tool); w > m.toolColW {
					m.toolColW = w
				}
			}
		}
	}
	m.rowW = m.treeWidth()
	side := m.previewSide()
	var prev []string // the preview column, one entry per tree row (right layout)
	if side == PreviewRight {
		prev = m.previewBlock(body, m.width-m.rowW-2)
	}
	for i := m.offset; i < m.offset+body; i++ {
		line := ""
		if i < len(m.rows) {
			line = m.renderRow(m.rows[i])
			if r := m.rows[i]; r.kind != rowMachine && r.machine != nil && r.machine.Err != nil {
				line = faint.Render(ansi.Strip(line)) // last known, not live
			}
			if i == m.cursor {
				line = highlight(padRight(line, m.rowW))
			}
		} else if i == 0 && len(m.rows) == 0 {
			line = dim.Render("  no agents (press a to show all panes)")
		}
		if side == PreviewRight {
			line = padRight(truncateStyled(line, m.rowW), m.rowW) + "\x1b[0m" + faint.Render("│") + " " + prev[i-m.offset]
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if side == PreviewBottom {
		for _, l := range m.previewBlock(m.previewHeight()+1, m.width-1) {
			b.WriteString(" " + l + "\n")
		}
	}
	b.WriteString(m.footer())
	return b.String()
}

func (m *uiModel) header() string {
	var c model.Counts
	for _, mc := range m.machines {
		if mc == nil || mc.Err != nil {
			continue // a machine that isn't answering only has stale counts
		}
		for _, p := range mc.Panes() {
			c.Add(p.State)
		}
	}
	// The row is always drawn (blank only with no agents) so the tree below never shifts.
	left := ""
	if len(m.errs) > 0 {
		left = " " + errStyle.Render(truncate(strings.Join(m.errs, "; "), m.width/2))
	}
	right := headerSummary(c, false)
	if lipgloss.Width(left)+lipgloss.Width(right)+3 > m.width {
		right = headerSummary(c, true) // too narrow for words
	}
	return justifyW(left, right, m.width)
}

// agentCount phrases a count: "no agents", "1 agent", "4 agents".
func agentCount(n int) string {
	switch n {
	case 0:
		return "no agents"
	case 1:
		return "1 agent"
	}
	return fmt.Sprintf("%d agents", n)
}

// headerSummary is the right-aligned total, zero counts omitted. While anything is
// waiting (blocked or errored) or busy it shows those: "[Waiting: 1 · Busy: 2]". When
// all is quiet it falls back to the calmer states: "[Done: 1 · Idle: 2]". Compact form:
// "[●1 ◐2]" / "[✓1 ○2]". Empty only when there are no agents.
func headerSummary(c model.Counts, compact bool) string {
	type group struct {
		label string
		state model.State // colour and compact glyph
		n     int
	}
	groups := []group{
		{"Waiting", model.StateBlocked, c[model.StateBlocked] + c[model.StateError]},
		{"Busy", model.StateWorking, c[model.StateWorking]},
	}
	if groups[0].n+groups[1].n == 0 {
		groups = []group{
			{"Done", model.StateDone, c[model.StateDone]},
			{"Idle", model.StateIdle, c[model.StateIdle]},
		}
	}
	var parts []string
	for _, g := range groups {
		if g.n == 0 {
			continue
		}
		if compact {
			parts = append(parts, stateStyle(g.state).Render(fmt.Sprintf("%s%d", g.state.Glyph(), g.n)))
		} else {
			parts = append(parts, dim.Render(g.label+": ")+stateStyle(g.state).Render(fmt.Sprint(g.n)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	sep := dim.Render(" · ")
	if compact {
		sep = " "
	}
	return dim.Render("[") + strings.Join(parts, sep) + dim.Render("]")
}

func (m *uiModel) footer() string {
	switch m.mode {
	case modeFilter:
		return " / " + m.input + "█"
	case modeRename:
		return " rename: " + m.input + "█  " + dim.Render("(enter save · empty resets · esc cancel)")
	case modeConfirm:
		if m.confirm != nil {
			return " " + stateStyle(model.StateBlocked).Render(truncate(m.confirm.prompt, m.width-10)) + dim.Render(" y/n")
		}
	}
	if m.status != "" {
		return " " + m.status
	}
	help := "enter jump · n next · x close · p preview · / filter · r rename · a all · h/l fold · q quit"
	if len(m.machines) > 1 {
		help = "enter jump · n next · x close · p preview · R reconnect · / filter · r rename · a all · q quit"
	}
	if m.filter != "" {
		help = "filter: " + m.filter + " (esc clears) · " + help
	}
	return dim.Render(" " + truncate(help, m.width-1))
}

func (m *uiModel) renderRow(r row) string {
	indent := strings.Repeat("  ", r.depth)
	switch r.kind {
	case rowMachine:
		return m.renderMachine(r, indent)
	case rowSession:
		label := r.session.Name
		if r.session.Attached && r.machine.Local {
			label = bold.Render(label)
		}
		if !r.machine.Local { // which machine, even when its header has scrolled away
			label += remoteTag.Render(" @" + r.machine.Name)
		}
		left := " " + indent + m.fold(r) + label
		c := sessionCounts(r.session)
		right := headerSummary(c, false)
		if lipgloss.Width(left)+lipgloss.Width(right)+3 > m.rowW {
			right = headerSummary(c, true)
		}
		return m.justify(left, right)
	case rowWindow:
		label := r.window.Label()
		if r.window.Active && r.session.Attached {
			label = bold.Render(label)
		}
		if sum := windowSummary(r.window); sum != "" {
			label += " " + sum
		}
		return m.justify(m.gutter(r.window.NeedsYou())+indent+m.fold(r)+label, "")
	}
	return m.renderPane(r, indent)
}

func (m *uiModel) renderPane(r row, indent string) string {
	p := r.pane
	if !p.IsAgent() {
		return m.renderPlain(r, indent)
	}
	st := m.opts.Style
	tool := st.tool(p.Tool)
	attention := needsYou(p.State)
	working := p.State == model.StateWorking
	f := m.frame + paneOffset(p.ID) // panes animate out of step, not in lockstep

	// state glyph (animated for busy styles that live in the glyph slot; breathes when unseen)
	glyph := p.State.Glyph()
	if working {
		switch st.Busy {
		case BusyPhases:
			glyph = frame(phaseFrames, f, 2)
		case BusyOrbit:
			glyph = frame(orbitFrames, f, 1)
		case BusySpark:
			if !st.ToolMark {
				glyph = frame(phaseFrames, f, 2)
			}
		}
	}
	gstyle := stateStyle(p.State)
	if attention && st.UnseenBreathe && (f/4)%2 == 1 {
		gstyle = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
	}
	left := m.gutter(p.State) + indent + gstyle.Render(glyph) + " "

	// tool mark (B)
	if st.ToolMark {
		icon := tool.Icon
		mstyle := lipgloss.NewStyle().Foreground(tool.Color)
		if working && st.Busy == BusySpark {
			if len(tool.Spark) > 0 {
				icon = frame(tool.Spark, f, 2)
			} else if (f/3)%2 == 1 {
				mstyle = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
			}
		}
		left += mstyle.Render(icon) + " "
	}

	// name: tinted (D), bold when it needs you or is where you came from
	nstyle := lipgloss.NewStyle()
	if st.ToolTint {
		nstyle = nstyle.Foreground(tool.Color)
	}
	if p.ID == m.opts.CurrentPane || (attention && (st.UnseenBar || st.UnseenBreathe || st.UnseenDot)) {
		nstyle = nstyle.Bold(true)
	}
	left += nstyle.Render(p.DisplayName())

	detail := p.Activity
	switch p.State {
	case model.StateBlocked:
		if detail == "" {
			detail = "waiting"
		} else {
			detail = "waiting · " + detail
		}
	case model.StateDone:
		detail = "" // the blinking ✓ says it
	case model.StateError:
		if detail == "" {
			detail = "error"
		}
	case model.StateIdle:
		detail = ""
	}
	if detail != "" {
		left += "  " + dim.Render(detail)
	}

	// right side: [busy meter] [tool column (C)] [age] [unseen dot]
	var right []string
	if working && (st.Busy == BusyWave || st.Busy == BusyTrack) {
		frames := waveFrames
		if st.Busy == BusyTrack {
			frames = trackFrames
		}
		right = append(right, stateStyle(model.StateWorking).Render(frame(frames, f, 1)))
	}
	if st.ToolColumn && m.toolColW > 0 {
		name := p.Tool
		right = append(right, lipgloss.NewStyle().Foreground(tool.Color).Faint(true).Render(padRight(name, m.toolColW)))
	}
	age := ""
	if !p.Since.IsZero() {
		age = model.Ago(m.now.Sub(p.Since))
	}
	right = append(right, dim.Render(fmt.Sprintf("%3s", age)))
	if st.UnseenDot {
		if attention {
			right = append(right, stateStyle(p.State).Render("•"))
		} else {
			right = append(right, " ")
		}
	}
	return m.justify(left, strings.Join(right, " "))
}

// paneOffset is a stable per-pane animation phase derived from the pane id ("%13" → 13*3).
func paneOffset(id string) int {
	n := 0
	for _, r := range id {
		if r >= '0' && r <= '9' {
			n = n*10 + int(r-'0')
		}
	}
	return n * 3
}

// gutter is the row's first cell: a ▌ in the state's colour when it needs you.
func (m *uiModel) gutter(s model.State) string {
	if m.opts.Style.UnseenBar && needsYou(s) {
		return stateStyle(s).Render("▌")
	}
	return " "
}

func (m *uiModel) fold(r row) string {
	if m.collapsed[r.key] {
		return dim.Render("▸ ")
	}
	return dim.Render("▾ ")
}

// windowSummary follows the window's name: the number of agents in brackets, e.g.
// "(3 agents)". Empty for windows without agents. The state symbols stay on the pane rows.
func windowSummary(w *model.Window) string {
	n := 0
	for _, p := range w.Panes {
		if p.IsAgent() {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return dim.Render("(" + agentCount(n) + ")")
}

// sessionCounts tallies every agent pane in the session by state.
func sessionCounts(s *model.Session) model.Counts {
	var c model.Counts
	for _, w := range s.Windows {
		for _, p := range w.Panes {
			c.Add(p.State)
		}
	}
	return c
}

// justify lays out left and right on one tree row (m.rowW wide).
func (m *uiModel) justify(left, right string) string {
	return justifyW(left, right, m.rowW)
}

// justifyW lays out left and right on one line of width, truncating left if needed.
func justifyW(left, right string, width int) string {
	rw := lipgloss.Width(right)
	avail := width - rw - 2
	if avail < 10 {
		avail = 10
	}
	if lipgloss.Width(left) > avail {
		left = truncateStyled(left, avail)
	}
	if right == "" {
		return left
	}
	gap := width - lipgloss.Width(left) - rw - 1
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func lastSeen(mc *model.Machine, now time.Time) string {
	if mc.LastSeen.IsZero() {
		return "never"
	}
	return model.Ago(now.Sub(mc.LastSeen)) + " ago"
}

// highlight paints the cursor row's background. Inner styles reset attributes (and with
// them the background) after each coloured span, so the background is re-applied after
// every reset rather than wrapped around the line once.
func highlight(s string) string {
	const bg = "\x1b[48;5;237m"
	r := strings.NewReplacer("\x1b[0m", "\x1b[0m"+bg, "\x1b[m", "\x1b[m"+bg, "\x1b[49m", bg)
	return bg + r.Replace(s) + "\x1b[0m"
}

func padRight(s string, w int) string {
	if gap := w - lipgloss.Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

func truncate(s string, w int) string {
	if w <= 1 {
		return ""
	}
	return runewidth.Truncate(s, w, "…")
}

// truncateStyled truncates a string that may contain ANSI styling.
func truncateStyled(s string, w int) string {
	return ansi.Truncate(s, w, "…")
}
