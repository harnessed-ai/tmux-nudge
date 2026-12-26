# tmux-nudge

A tmux plugin that **nudges you when a pane needs a human** — by blinking a label
on the pane and its entry in the status bar. Anything can nudge you: a finished
shell script, an idle build, or an AI coding agent waiting for your response.

![tmux-nudge demo](./demo.gif)

- **Blinking labels** on the pane that needs you, and a chip for other sessions.
- **`prefix + g`** jumps to the next pane that needs you, in any session.
- **`prefix + a`** opens an [overview](#the-overview) of every agent: working, waiting,
  done or idle.
- **[Mac notifications and sounds](#mac-notifications-and-sounds)** when an agent responds
  while you're elsewhere (optional).

Works with Claude Code, Codex, OpenCode, Kiro CLI, and anything that can run a command.

## Why

Existing tools split the problem in two and solve neither completely:

- **Generic completion notifiers** (`monitor-silence`, `tmux-notify`, `noti`,
  `undistract-me`) only know "the process stopped." They can't tell *done* from
  *waiting for input*, and modern AI-agent TUIs redraw constantly, so silence/
  activity monitoring misfires on them.
- **AI-agent indicators** (e.g. `tmux-agent-indicator`) read agent hooks and get
  precise state, but are AI-only, use **static** border colours, and can't style
  individual (non-active) panes independently.

`tmux-nudge` unifies both behind **one renderer**: pluggable trigger sources feed
a single "make this pane demand attention" engine, so the visual treatment is
identical no matter what triggered it — shell, script, or AI.

## How it works

Pluggable **trigger sources** feed one **renderer**, so the signal is identical
no matter what flagged the pane:

| Trigger          | Source                                   | Covers                                 |
| ---------------- | ---------------------------------------- | -------------------------------------- |
| AI agents        | the shared `agent-hook.sh` (Claude Code, Codex, OpenCode, Kiro) → `nudge sync` | AI agents (waiting / done / error) |
| Other harnesses  | `nudge hook` (aider, …)                   | AI agents (needs-input / done / error) |
| Shell completion | `shell/nudge.sh` precmd (zsh/bash)        | any long-running command               |
| Manual / scripts | `nudge on`                                | anything                               |

A flagged pane is marked two ways, both **per-pane** (no shared-border ambiguity):

- a **blinking label chip** on the pane's own border row saying what happened and to
  whom: `● waiting · fifo · Bash: npm test`, `✓ done · fifo`, `✗ error · npm test` (the
  agent's name, or the command for a finished shell command). It's filled in the state's
  colour behind black text, blinking to the same text in that colour
- the window's **pane borders** turn the state's colour while it has a nudging pane;
  your active pane keeps its own border colour, so you still see where you are
- the pane's **window entry** in the status bar **blinks as a filled block** in the
  state's colour, readable on any status-bar colour — but only while that window is
  **not** the one you're currently on. A window with several nudging panes shows the
  most urgent (waiting, then error, then done)

A small daemon animates the blink and **auto-clears** any flagged pane the moment
you view it (mouse, keyboard, or window switch alike). It starts on the first
nudge and exits when none remain.

Windows with an agent in them keep their **label row** (tmux's `pane-border-status top`)
all the time, showing your normal `pane-border-format` until something nudges. Turning
it on only for a nudge would take a row from the top panes and give it back afterwards,
resizing them and making agent TUIs redraw. Windows without agents get no extra row.

### Other sessions

The blinking only shows the session you're looking at. When something in **another
tmux session** needs you, the status bar shows a chip for it, in front of your own
`status-right`:

```
 1:zsh  2:claude                    ● infra:2 build +1   ghostty
```

That's the most urgent one elsewhere (session `infra`, window `2:build`), coloured by
its state (waiting before done, oldest first), and `+1` more elsewhere. Each session
sees the chip for the *other* sessions, so it disappears once you're there.

**`prefix + g`** jumps to the next pane that needs you, in any session, in the same
order: waiting first, then done, oldest first. Press it again to move on; with nothing
left it says "No agents need you".

## The overview

**`prefix + a`** opens a popup listing every agent pane by window and session: its state,
which tool it is, the session's name, what it's doing and for how long, with a live preview.
Enter jumps to a pane, `n` steps through the ones that need you, `r` renames, and `x` stops
an agent (after a y/n).

![The overview popup](./docs/overview.png)

It can also show agents in tmux on **other machines** over ssh
(`nudge watch machine add <host>`), and put counts in your status line:

```tmux
set -g status-right '#{E:@nudge-watch-status} %H:%M'    # → ●1 ◐2 ○3
```

Looks, keys, options, other machines and the `@agent_*` contract behind it all are in
**[docs/overview.md](docs/overview.md)**.

The popup is a small Go program, built or downloaded when the plugin loads. Everything else
works without it. `prefix + a` isn't bound if you already use that key.

## Mac notifications and sounds

Get a macOS notification, a sound, or both when an AI agent finishes, needs you or fails.
Both are off until you turn them on:

```tmux
set -g focus-events on     # lets nudge know when you're in another app
set -g @nudge-alert on     # notification: "● fifo needs you — in main › 2:api · Bash: npm test"
set -g @nudge-sound on     # sound: Glass (done), Ping (waiting), Basso (error)
```

Try it with `nudge alert-test`. If nothing appears, allow notifications for *Script Editor*
or *terminal-notifier* in System Settings → Notifications, and check that no Focus is on.

- You get one alert per change of state, and none while the pane is on screen in a focused
  terminal. Without `focus-events on`, on screen always counts as looking.
- **Click to jump to the pane:** install
  [terminal-notifier](https://github.com/julienXX/terminal-notifier)
  (`brew install terminal-notifier`), allow it in System Settings → Notifications, and nudge
  uses it. Without it, notifications still appear, but clicking one can't take you to the
  pane. If macOS never asks for permission, copy the app to where macOS looks for it, open
  it once, and click Allow:

  ```sh
  mkdir -p ~/Applications
  cp -R "$(brew --prefix terminal-notifier)/terminal-notifier.app" ~/Applications/
  open ~/Applications/terminal-notifier.app --args -title nudge -message "permission check"
  ```
- **A Focus mutes banners** but not nudge's sound. To let them through, add Script Editor (or
  terminal-notifier) to that Focus's allowed apps.
- `@nudge-alert-on` picks the states, and `@nudge-sound-done`, `-waiting` and `-error` the
  sounds: a name from `/System/Library/Sounds` or `~/Library/Sounds`, or a file.
- Agents only: finished shell commands blink but don't alert. Agents on other machines
  don't alert yet.

## Status

Working end to end on tmux 3.6b: engine + renderer, the shared agent hook (Claude
Code, Codex, OpenCode, Kiro), the generic shell trigger, and safe
install/uninstall. The tests run on isolated tmux servers with a scratch home folder, so
they never touch your setup:

```sh
go test ./...              # the overview popup
tests/contract_test.sh     # labels, chip, jump key, install and uninstall
tests/watch_test.sh        # the popup's key, hooks, options and binary
tests/alert_test.sh        # Mac notifications and sounds, with fake notifiers
tests/hook_test.sh         # the shared agent hook; also opencode_adapter_test, remote_test
```

### Try it live (isolated — won't touch your real session)

```sh
# from a PLAIN terminal (not inside tmux):
experiments/try-engine.sh
# … watch the flagged pane's label blink and its window entry blink; C-b d, then:
tmux -L nudgedemo kill-server
```

### CLI

```sh
nudge init                      # set up the renderer (done by nudge.tmux); saves your config
nudge install                   # wire shell + Claude + Kiro integrations (idempotent, backups)
nudge uninstall                 # fully reverse init; restores your config
nudge on  [-t pane] [-s state]  # state: needs-input | done | error
nudge off [-t pane]
nudge sync -t pane              # redraw a pane from its shared @agent_state
nudge elsewhere                 # recompute every session's "elsewhere" chip
nudge next [-c client] [-p pane]  # jump to the next pane that needs you (prefix + g)
nudge status
nudge watch [command]           # the overview (prefix + a); status, list, machine add <host>…
nudge alert-test [state]        # try the Mac notification and sound: done | waiting | error
```

`init` is non-destructive: it saves your `pane-border-format` and composes with
it (non-nudging panes keep your look), and puts the chip in front of your
`status-right` (raising `status-right-length` to 80 if it was shorter). Auto-clear is
daemon-driven; the only tmux hooks it adds keep the chip current when sessions and
windows come, go or get renamed, at a fixed index (`[4243]`) so your own hooks are
untouched. `uninstall` restores your formats, `status-right` and its length exactly,
removes those hooks, the popup's (`[4242]`) and the key bindings (and strips any focus hooks left by older
versions, leaving your own untouched).

## Install

Pick **one** of the two routes below. Either way, on first load tmux-nudge sets
up the renderer **and auto-wires the shell + Claude Code + Kiro CLI
integrations** for whatever you have installed — idempotently, backing up each
file it edits (`*.nudge-bak-*`, `*.agent-hook-bak-*`), appending to your existing
hooks rather than overwriting them. The agent hooks need `jq`. The overview popup needs
tmux ≥ 3.3 and is built with Go if you have it, or downloaded if you don't.

### Option A — TPM (recommended)

With [TPM](https://github.com/tmux-plugins/tpm), add one line and press `prefix + I`:

```tmux
set -g @plugin 'harnessed-ai/tmux-nudge'
```

TPM clones it to `~/.tmux/plugins/tmux-nudge`. Update later with `prefix + U`.

### Option B — local clone (for hacking on it)

Clone anywhere and load it from your tmux config like any other `run-shell` plugin:

```sh
git clone https://github.com/harnessed-ai/tmux-nudge ~/src/tmux-nudge
```
```tmux
run-shell '~/src/tmux-nudge/nudge.tmux'
```

Your edits are live — no reinstall.

### Auto-wiring controls

```tmux
set -g @nudge-auto-install off   # skip the auto-wiring entirely
```
```sh
nudge install                    # run the wiring manually, any time
```

### Switching between the two (seamless)

All the integration paths (Claude/Kiro hooks, the `~/.zshrc` source line) point
at whichever checkout loaded them. When you switch routes, `nudge install`
**repairs those paths automatically** on the new checkout's first load — no
manual editing of your Claude/Kiro/shell config. You only need to:

1. Remove the **other** load line from your tmux config (delete the `run-shell`
   line if moving to `@plugin`, or vice-versa) so it isn't loaded twice.
2. Reload tmux. The new checkout's auto-install repoints everything to itself.

(Removing the old checkout folder is then safe.)

## Configuration

Everything is customisable via tmux options — set them in your tmux config
**before** tmux-nudge loads. Defaults match the out-of-box look:

```tmux
# colours (the "on" phase of the blink)
set -g @nudge-color-needs-input colour214   # orange
set -g @nudge-color-done        colour46    # green
set -g @nudge-color-error       colour196   # red
set -g @nudge-dim               colour238   # the "off" phase — pick one that
                                            # contrasts with your background,
                                            # or the blink can be invisible

# labels shown on the pane's border row. Unset, each is built from the agent:
#   ● waiting · <name> · <what it's waiting on>   ✓ done · <name>   ✗ error · <name>
# Set one to use your own fixed text instead.
# set -g @nudge-label-needs-input "● needs you"
# set -g @nudge-label-done        "✓ done"
# set -g @nudge-label-error       "✗ error"

set -g @nudge-interval     0.5   # blink speed, seconds per phase
set -g @nudge-window-blink on    # blink the window's status-bar entry (off to disable)
set -g @nudge-window-style filled  # filled: a block in the state's colour behind black
                                   # text | text: the entry's text in that colour
set -g @nudge-border-color on      # colour the window's pane borders while it nudges
set -g @nudge-label-line   agents  # agents: label row always on in windows with agents
                                   # (no resizing) | nudging: only while a pane nudges
set -g @nudge-min-seconds  15    # shell trigger: only nudge for commands longer than this

# other sessions (see "Other sessions")
set -g @nudge-elsewhere    on    # on: chip in front of status-right | manual: you place
                                 # #{E:@nudge_elsewhere} yourself | off: no chip
set -g @nudge-jump-key     g     # prefix + key jumps to the next pane needing you (off: none)

# the overview (more in docs/overview.md)
set -g @nudge-watch        on    # off: no popup, key or binary
set -g @nudge-watch-key    a     # prefix + key opens it (off: none). Setting this binds the
                                 # key even if you already use it for something else

# Mac notifications and sounds (see "Mac notifications and sounds")
set -g @nudge-alert        off   # on: show a notification
set -g @nudge-sound        off   # on: play a sound
set -g @nudge-alert-on     "done waiting error"   # which states, for both
set -g @nudge-sound-done    Glass   # a macOS sound name, or a file
set -g @nudge-sound-waiting Ping
set -g @nudge-sound-error   Basso

# when a nudge clears (a shared setting, so every plugin using the agent hook agrees):
#   focus  — as soon as you look at (focus) the pane   [default]
#   prompt — only when you engage the pane (your next prompt / shell command),
#            so switching to a window with several nudges shows them all
#            until you handle each
set -g @agent-seen-on focus
# (the older `@nudge-clear-mode focus|interaction` still works when this isn't set)
```

Any option can also be overridden per-invocation with the matching `NUDGE_*`
env var. Changing `@nudge-dim` takes effect after a reload (`nudge init` or a
tmux config reload), since it's baked into the border format at init.

## AI harness integration

**Claude Code, Codex, OpenCode and Kiro CLI** report through the shared harnessed-ai
hook, `agent-hook.sh`, which writes the pane's `@agent_state` (OpenCode has no shell
hooks, so a small plugin translates its events; Kiro has no "waiting" event). nudge doesn't
install hooks of its own: it registers as a listener (`@agent-on-change-nudge`)
and redraws the pane whenever that state changes.

| Agent state | When | Nudge |
| --- | --- | --- |
| waiting (`blocked`) | a permission prompt or question | `needs-input` (orange) |
| `done` | the agent finished a turn | `done` (green) |
| `error` | the turn failed | `error` (red) |
| busy / idle | working, or you replied | cleared |

The overview popup reads the same state. So can other tmux plugins, such as
[tmux-ai-sessions-restore](https://github.com/harnessed-ai/tmux-ai-sessions-restore),
which ships an identical copy of the hook. With several
installed, each agent event still runs **one** hook: it's installed at one fixed
path (`${XDG_DATA_HOME:-~/.local/share}/harnessed-ai/agent-hook.sh`), registered once
per event, never replaced by an older version, and only removed when the last plugin
using it is uninstalled. When you look at
a finished agent, it's marked seen in the shared state (`agent-hook.sh --seen`),
so every plugin clears it together. A waiting agent's
label is dismissed when you look at it, but the agent stays *waiting* until you
answer.

**Codex ignores a new hook until you approve it once:** run `codex`, open `/hooks`,
and approve. The fixed path means that approval survives later updates.
Codex (0.169+) normally runs sessions in a shared background server, so the hook finds
the pane by matching the session's folder to a pane running Codex; with two Codex
sessions in one folder it can't tell which. For exact tracking run
`alias codex='codex --no-daemon'`.

Upgrading from an older tmux-nudge: the first load after the update re-runs the
installer once, which removes the old `nudge hook …` entries from Claude Code and
Kiro and registers the shared hook. If you once pasted a Codex
`notify = [… nudge hook …]` line into `~/.codex/config.toml`, remove it (the
installer points it out). `nudge claude-config` / `nudge codex-config` /
`nudge kiro-config` print the equivalent config for manual setup.

**Other harnesses** (aider, gemini-cli, …) can still drive nudge directly with the
harness-neutral command:

```sh
nudge hook <needs-input|done|error|clear>
```

It finds the agent's pane from `$TMUX_PANE`, ignores any payload the harness
appends (JSON on stdin or argv), and **never exits non-zero**. This applies to CLI
harnesses running **inside tmux**; a GUI IDE not in a tmux pane is out of scope.

## Any long-running command (generic)

Not just AI — get nudged when *any* foreground command finishes (builds, tests,
`ssh`, scripts). Enable the shell integration in `~/.zshrc` or `~/.bashrc`:

```sh
eval "$(/path/to/tmux-nudge/bin/nudge shell-init)"
# or: source /path/to/tmux-nudge/shell/nudge.sh
```

When a command runs longer than `$NUDGE_MIN_SECONDS` (default 15) it nudges its
pane on completion — **success → done (green), failure → error (red)** — but
only if you've **switched away** from that pane, so it never nags a pane you're
watching. Focus the pane to clear it.

It also publishes the finished command in the shared state (`@agent_tool shell`,
named after the command), so the overview shows it too. It's
cleared once you've looked at it or start the next command.

### Feasibility spikes

Throwaway demos from early feasibility work:
[`experiments/blink-spike.sh`](experiments/blink-spike.sh) (per-pane border
colour — since dropped, as it colours the shared divider) and
[`experiments/label-spike.sh`](experiments/label-spike.sh) (single-pane label —
the approach that shipped).

## License

MIT
