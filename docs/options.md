# Options

Set these in your tmux config, **before** the plugin loads. The values shown are the defaults.
The overview's own options are in [overview.md](overview.md#options).

## Labels and colours

```tmux
set -g @nudge-color-needs-input colour214   # orange
set -g @nudge-color-done        colour46    # green
set -g @nudge-color-error       colour196   # red
set -g @nudge-interval          0.5         # blink speed, seconds per phase

set -g @nudge-border-color on       # colour the window's pane borders while it nudges
set -g @nudge-label-line   agents   # agents: windows with agents always keep a label row, so
                                    #   panes never resize | nudging: only while one nudges
set -g @nudge-window-blink on       # blink the window's entry in the status bar
set -g @nudge-window-style filled   # filled: a block in the state's colour | text: coloured text
set -g @nudge-dim          colour238   # with "text" only: the entry's colour between blinks
```

Labels are built from the agent, like `● waiting · e2e-suite · Bash: npm test`. To use fixed
text instead:

```tmux
set -g @nudge-label-needs-input "● needs you"
set -g @nudge-label-done        "✓ done"
set -g @nudge-label-error       "✗ error"
```

## Keys and other sessions

```tmux
set -g @nudge-jump-key  g    # prefix + key: next pane that needs you | off
set -g @nudge-watch-key a    # prefix + key: the overview | off
set -g @nudge-elsewhere on   # on: a chip for other sessions, in front of your status-right
                             # manual: you place #{E:@nudge_elsewhere} yourself | off
```

The default keys aren't bound if you already use them. Setting an option binds that key even
if it's taken.

## When a label clears

```tmux
set -g @agent-seen-on focus   # focus: when you look at the pane
                              # prompt: when you reply, or run the next command in it
```

With `set -g focus-events on`, a pane left open behind another app doesn't count as looked at.
Without it, tmux can't tell, so the label clears. This option is shared with other plugins that
use the same agent hook. The older `@nudge-clear-mode focus|interaction` works when it isn't set.

## Shell commands

```tmux
set -g @nudge-min-seconds 15   # ignore commands shorter than this
```

`NUDGE_MIN_SECONDS` in your shell's environment overrides it.

## Mac notifications and sounds

```tmux
set -g @nudge-alert off      # on: show a notification
set -g @nudge-sound off      # on: play a sound
set -g @nudge-alert-on "done waiting error"   # which states, for both
set -g @nudge-sound-done    Glass   # a name from /System/Library/Sounds or
set -g @nudge-sound-waiting Ping    # ~/Library/Sounds, or a file
set -g @nudge-sound-error   Basso
```

You get one alert per change of state, and none while the pane is on screen in a focused
terminal. Alerts are for agents on this machine; shell commands only get a label.

## Installing

```tmux
set -g @nudge-auto-install on   # off: don't edit any config or download anything on load
set -g @nudge-watch        on   # off: no overview popup, key or download
```

With auto-install off, the overview is still built or downloaded the first time you open it.
