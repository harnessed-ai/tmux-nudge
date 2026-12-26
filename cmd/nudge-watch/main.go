// nudge watch: one view of every agent pane — which are working, which are idle, and
// which need you — grouped by window.
//
//	nudge watch            interactive tree (bound to prefix+a in a popup)
//	nudge watch status     "●1 ◐2 ○3" for status-right  (--plain: no tmux styles)
//	nudge watch list       plain-text tree, for scripts and debugging
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/harnessed-ai/tmux-nudge/internal/collect"
	"github.com/harnessed-ai/tmux-nudge/internal/model"
	"github.com/harnessed-ai/tmux-nudge/internal/tmuxctl"
	"github.com/harnessed-ai/tmux-nudge/internal/tui"
)

var version = "dev"

func main() {
	cmd := "tui"
	args := os.Args[1:]
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "tui":
		err = runTUI()
	case "status":
		err = runStatus(args)
	case "list":
		err = runList()
	case "seen":
		// From tmux hooks: done panes shown on a focused client become idle.
		tmuxctl.MarkSeenFocused()
	case "machine", "machines":
		err = runMachine(args)
	case "version", "--version", "-v":
		fmt.Println(version)
	case "help", "--help", "-h":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "nudge watch:", err)
		os.Exit(1)
	}
}

const usage = `usage: nudge watch [command]

  tui       interactive tree of agent panes (default)
  status    state counts for the tmux status line (--plain for raw text)
  list      plain-text tree of every pane and its agent state
  seen      mark done panes on focused clients as seen (used by tmux hooks)
  machine add <host> [label]
            set up another machine (an ssh host) so its agents show up here
  machine list
            the machines in @nudge-watch-machines and whether they answer
  version   print the version
`

func collectors(remotes bool) []collect.Collector {
	local := &collect.Local{}
	if tmuxctl.GlobalOption("@nudge-watch-claude-sessions", "on") == "on" {
		local.Enrich = append(local.Enrich, collect.ClaudeEnricher(collect.ClaudeSessionsDir(), nil))
	}
	cs := []collect.Collector{local}
	if remotes {
		for _, r := range remoteMachines() {
			cs = append(cs, r)
		}
	}
	return cs
}

// optionNames are every tmux option the TUI reads, fetched in one call.
var optionNames = []string{
	"@nudge-watch-interval", "@nudge-watch-show-sessions", "@nudge-watch-sort", "@nudge-watch-show-all",
	"@nudge-watch-tool-mark", "@nudge-watch-tool-column", "@nudge-watch-tool-tint",
	"@nudge-watch-unseen-bar", "@nudge-watch-unseen-breathe", "@nudge-watch-unseen-dot",
	"@nudge-watch-busy", "@nudge-watch-tools", "@nudge-watch-seen-on", "@agent-seen-on", "@nudge-watch-start",
	"@nudge-watch-preview", "@nudge-watch-machines", "@nudge-watch-ssh", "@nudge-watch-show-machines",
}

func runTUI() error {
	o := tmuxctl.Options(optionNames...)
	get := func(name, def string) string {
		if v := o[name]; v != "" {
			return v
		}
		return def
	}
	on := func(name string) bool { return get(name, "on") != "off" }
	onIfSet := func(name string) bool { return get(name, "off") == "on" } // default off

	interval := time.Second
	if d, err := time.ParseDuration(get("@nudge-watch-interval", "1s")); err == nil && d > 0 {
		interval = d
	}
	style := tui.Style{
		ToolMark:      on("@nudge-watch-tool-mark"),
		ToolColumn:    on("@nudge-watch-tool-column"),
		ToolTint:      on("@nudge-watch-tool-tint"),
		UnseenBar:     onIfSet("@nudge-watch-unseen-bar"),
		UnseenBreathe: on("@nudge-watch-unseen-breathe"),
		UnseenDot:     onIfSet("@nudge-watch-unseen-dot"),
		Busy:          get("@nudge-watch-busy", tui.BusyWave),
		Tools:         tui.ParseTools(o["@nudge-watch-tools"], tui.DefaultTools()),
	}
	return tui.Run(tui.Options{
		Collectors:   collectors(true),
		ShowSessions: get("@nudge-watch-show-sessions", "auto"),
		ShowMachines: get("@nudge-watch-show-machines", "on"),
		SortBlocked:  get("@nudge-watch-sort", "index") == "attention",
		ShowAll:      on("@nudge-watch-show-all"),
		Interval:     interval,
		CurrentPane:  tmuxctl.CurrentPane(),
		Style:        style,
		MarkSeen:     get("@nudge-watch-seen-on", get("@agent-seen-on", "focus")) != "prompt",
		Start:        get("@nudge-watch-start", tui.StartCurrent),
		Preview:      previewLayout(get("@nudge-watch-preview", tui.PreviewAuto)),
	})
}

// previewLayout validates @nudge-watch-preview; anything unknown means auto.
func previewLayout(v string) string {
	switch v {
	case tui.PreviewBottom, tui.PreviewRight, tui.PreviewOff:
		return v
	}
	return tui.PreviewAuto
}

func snapshot(remotes bool) ([]*model.Machine, error) {
	var out []*model.Machine
	for _, c := range collectors(remotes) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		m, err := c.Collect(ctx)
		cancel()
		if err != nil {
			if _, remote := c.(*collect.Remote); remote {
				reason, _ := collect.Problem(err)
				out = append(out, &model.Machine{Name: c.Name(), Err: fmt.Errorf("%s", reason)})
				continue
			}
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// tmux style per state for the status line (matches the TUI palette).
var statusColour = map[model.State]string{
	model.StateBlocked: "colour214",
	model.StateError:   "colour196",
	model.StateWorking: "colour75",
	model.StateDone:    "colour78",
	model.StateIdle:    "colour245",
}

func runStatus(args []string) error {
	plain := len(args) > 0 && args[0] == "--plain"
	ms, err := snapshot(false) // the status line stays fast: this computer only
	if err != nil {
		return err
	}
	var c model.Counts
	for _, m := range ms {
		for _, p := range m.Panes() {
			c.Add(p.State)
		}
	}
	var parts []string
	for _, s := range c.Ordered() {
		txt := fmt.Sprintf("%s%d", s.Glyph(), c[s])
		if !plain {
			txt = "#[fg=" + statusColour[s] + "]" + txt + "#[default]"
		}
		parts = append(parts, txt)
	}
	fmt.Println(strings.Join(parts, " "))
	return nil
}

func runList() error {
	ms, err := snapshot(true)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, m := range ms {
		if m.Err != nil {
			fmt.Printf("%s  (%v)\n", m.Name, m.Err)
			continue
		}
		fmt.Println(m.Name)
		for _, s := range m.Sessions {
			fmt.Printf("  %s\n", s.Name)
			for _, w := range s.Windows {
				roll := ""
				if sum := w.Counts().Summary(); sum != "" {
					roll = "  " + sum
				}
				fmt.Printf("    %d:%s%s\n", w.Index, w.Name, roll)
				for _, p := range w.Panes {
					line := fmt.Sprintf("      %s %s %s", p.ID, p.State.Glyph(), p.DisplayName())
					if p.IsAgent() {
						line += "  [" + strings.TrimSpace(p.Tool+" "+p.State.String())
						if !p.Since.IsZero() {
							line += " " + model.Ago(now.Sub(p.Since))
						}
						line += "]"
						if p.Activity != "" {
							line += "  " + p.Activity
						}
					}
					fmt.Println(line)
				}
			}
		}
	}
	return nil
}
