package tui

import (
	"strings"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

type rowKind int

const (
	rowMachine rowKind = iota
	rowSession
	rowWindow
	rowPane
)

// row is one visible line of the tree.
type row struct {
	kind    rowKind
	depth   int
	key     string // stable identity across refreshes (for cursor and collapse)
	machine *model.Machine
	session *model.Session
	window  *model.Window
	pane    *model.Pane
}

// treeOpts controls which rows are built.
type treeOpts struct {
	showMachines bool            // machine headers (󰌢 This computer, 󰒋 mini …)
	showSessions string          // "on" | "off" | "auto" (auto: when >1 session)
	showAll      bool            // include non-agent panes (dimmed) and agentless windows
	filter       string          // case-insensitive substring
	collapsed    map[string]bool // keys of collapsed rows
	sortBlocked  bool            // windows with attention first
}

func buildRows(machines []*model.Machine, o treeOpts) []row {
	var rows []row
	filter := strings.ToLower(strings.TrimSpace(o.filter))
	for _, m := range machines {
		mkey := "m:" + m.Name
		depth := 0
		if o.showMachines {
			rows = append(rows, row{kind: rowMachine, key: mkey, machine: m})
			depth = 1
			if o.collapsed[mkey] {
				continue
			}
		}
		showSess := o.showSessions == "on" || (o.showSessions == "auto" && len(m.Sessions) > 1)
		for _, s := range m.Sessions {
			skey := mkey + "/s:" + s.ID
			sdepth := depth
			var sessRows []row
			for _, w := range sortedWindows(s.Windows, o.sortBlocked) {
				wkey := skey + "/w:" + w.ID
				if !o.showAll && !w.HasAgents() {
					continue
				}
				var paneRows []row
				winMatch := filter != "" && (strings.Contains(strings.ToLower(w.Name), filter) ||
					strings.Contains(strings.ToLower(s.Name), filter))
				for _, p := range w.Panes {
					if !o.showAll && !p.IsAgent() {
						continue
					}
					if filter != "" && !winMatch && !paneMatches(p, filter) {
						continue
					}
					paneRows = append(paneRows, row{kind: rowPane, key: wkey + "/p:" + p.ID,
						machine: m, session: s, window: w, pane: p})
				}
				if filter != "" && len(paneRows) == 0 && !winMatch {
					continue
				}
				wdepth := sdepth
				if showSess {
					wdepth++
				}
				sessRows = append(sessRows, row{kind: rowWindow, depth: wdepth, key: wkey,
					machine: m, session: s, window: w})
				if !o.collapsed[wkey] {
					for i := range paneRows {
						paneRows[i].depth = wdepth + 1
					}
					sessRows = append(sessRows, paneRows...)
				}
			}
			if len(sessRows) == 0 {
				continue
			}
			if showSess {
				rows = append(rows, row{kind: rowSession, depth: sdepth, key: skey, machine: m, session: s})
				if o.collapsed[skey] {
					continue
				}
			}
			rows = append(rows, sessRows...)
		}
	}
	return rows
}

func paneMatches(p *model.Pane, filter string) bool {
	for _, s := range []string{p.DisplayName(), p.Command, p.Tool, p.Activity, p.Path} {
		if strings.Contains(strings.ToLower(s), filter) {
			return true
		}
	}
	return false
}

// sortedWindows keeps tmux index order, or (sortBlocked) moves windows that need
// attention to the front, most urgent first, stable otherwise.
func sortedWindows(ws []*model.Window, sortBlocked bool) []*model.Window {
	if !sortBlocked {
		return ws
	}
	out := make([]*model.Window, 0, len(ws))
	for s := model.StateBlocked; s >= model.StateNone; s-- {
		for _, w := range ws {
			r := w.Rollup()
			if !r.Attention() {
				r = model.StateNone
			}
			if r == s {
				out = append(out, w)
			}
		}
	}
	return out
}
