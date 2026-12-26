package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
)

// Tool is how one agent CLI is drawn: its mark and colour, and (for the "spark" busy
// style) the frames its mark cycles through while working.
type Tool struct {
	Icon  string
	Color lipgloss.Color
	Spark []string
}

// DefaultTools are our own marks for the common agent CLIs. They are nods, not logos:
// ✻ is the asterisk Claude Code animates while thinking, the ghost is Kiro's mascot, the
// hexagon nods to Codex, the sparkle to Gemini. Override with @nudge-watch-tools.
func DefaultTools() map[string]Tool {
	return map[string]Tool{
		"claude":   {Icon: "✻", Color: "173", Spark: []string{"·", "✢", "✳", "✶", "✻", "✶", "✳", "✢"}},
		"kiro":     {Icon: "󰊠", Color: "141"},
		"codex":    {Icon: "⌬", Color: "252"},
		"gemini":   {Icon: "✦", Color: "75", Spark: []string{"✧", "✦", "✶", "✦"}},
		"opencode": {Icon: "◈", Color: "180"},
		"aider":    {Icon: "▲", Color: "78"},
		"cursor":   {Icon: "⬡", Color: "250"},
		"shell":    {Icon: "$", Color: "245"},
	}
}

var unknownTool = Tool{Icon: "◇", Color: "245"}

// ParseTools applies overrides like "claude=✻:173 kiro=K:#a78bfa myagent=☼:214" on top of
// base. Either part may be empty ("claude=:203" recolours, "kiro=G" re-icons).
func ParseTools(spec string, base map[string]Tool) map[string]Tool {
	out := map[string]Tool{}
	for k, v := range base {
		out[k] = v
	}
	for _, f := range strings.Fields(spec) {
		name, val, ok := strings.Cut(f, "=")
		if !ok || name == "" {
			continue
		}
		name = strings.ToLower(name)
		t, known := out[name]
		if !known {
			t = unknownTool
		}
		icon, color, hasColor := strings.Cut(val, ":")
		if icon != "" {
			t.Icon = icon
			t.Spark = nil // custom icon: spark falls back to a pulse of that icon
		}
		if hasColor && color != "" {
			t.Color = lipgloss.Color(color)
		}
		out[name] = t
	}
	return out
}

// Busy animation styles.
const (
	BusyWave   = "wave"   // ▁▂▃ meter beside the age (3 cells)
	BusyPhases = "phases" // the ◐ glyph rotates ◐◓◑◒
	BusyOrbit  = "orbit"  // braille spinner in the glyph slot
	BusyTrack  = "track"  // ●∙∙ bouncing dot beside the age (3 cells)
	BusySpark  = "spark"  // the tool mark animates in its own rhythm
	BusyOff    = "off"
)

// Style is every visual switch for rows.
type Style struct {
	ToolMark   bool // B: tool mark next to the state glyph
	ToolColumn bool // C: tool name column on the right
	ToolTint   bool // D: name drawn in the tool's colour

	UnseenBar     bool // ▌ in the left margin of rows (and their window) that need you
	UnseenBreathe bool // state glyph pulses bright/dim
	UnseenDot     bool // • after the age

	Busy  string
	Tools map[string]Tool
}

// DefaultStyle turns everything on except the margin bar and the unseen dot (the blinking
// state glyph already says a row needs you), with the wave busy animation.
func DefaultStyle() Style {
	return Style{
		ToolMark: true, ToolColumn: true, ToolTint: true,
		UnseenBar: false, UnseenBreathe: true, UnseenDot: false,
		Busy:  BusyWave,
		Tools: DefaultTools(),
	}
}

func (s Style) tool(name string) Tool {
	if t, ok := s.Tools[strings.ToLower(name)]; ok {
		return t
	}
	return unknownTool
}

// animated reports whether the view needs the fast animation tick.
func (s Style) animated() bool {
	return (s.Busy != "" && s.Busy != BusyOff) || s.UnseenBreathe
}

// Animation frames. The tick is animInterval; each style advances at its own pace.
var (
	phaseFrames = []string{"◐", "◓", "◑", "◒"}
	orbitFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	waveFrames  = []string{"▁▂▃", "▂▃▅", "▃▅▆", "▅▆▅", "▆▅▃", "▅▃▂", "▃▂▁", "▂▁▂"}
	trackFrames = []string{"●∙∙", "∙●∙", "∙∙●", "∙●∙"}
)

func frame(frames []string, f, every int) string {
	return frames[(f/every)%len(frames)]
}

// needsYou is the "you haven't dealt with this yet" set that the unseen indicators mark.
func needsYou(s model.State) bool { return s.Attention() }
