# The overview popup

**One view of every agent pane: which are working, which are idle, and which need you.**
Part of [tmux-nudge](../README.md): the blinking labels tell you something needs you, and
this shows you everything at once.

![The overview popup](./overview.gif)

`prefix + a` opens the overview as a popup over whatever you're doing:

* **Windows, with their panes underneath.** Each window row shows its agent count in
  brackets after its name (`1:api (2 agents)`). The state symbols stay on the agent rows;
  turn on `@nudge-watch-unseen-bar` to flag a folded window that needs you.
* **Each agent row** shows its state, which tool it is (✻ Claude, 󰊠 Kiro, ⌬ Codex…),
  the session's own name (your Claude `/rename`), what it's doing right now
  (`Bash: npm test`), and how long it has been in that state.
* **The header** sums up all windows. While anything is waiting or busy it shows
  `[Waiting: 1 · Busy: 2]` (*Waiting* counts blocked and errored agents). When all is
  quiet it shows `[Done: 1 · Idle: 2]` instead. Narrow popups use the compact `[●1 ◐2]`.
* **Session rows** (with more than one session, or `@nudge-watch-show-sessions on`) carry
  the same summary for just that session, e.g. `▾ infra  [Waiting: 1 · Busy: 2]`. The
  header stays the total across all sessions.
* **A live preview** of the selected pane: a colour snapshot of the bottom of its
  screen, refreshed with the tree. A window row shows the window's **layout** instead:
  its panes as boxes in their real arrangement, labelled like their rows, agent boxes in
  their state's colour (a zoomed window shows just the zoomed pane). Session rows have no
  preview. It sits beside the tree when the popup is at least 110 columns wide and
  below it otherwise (`@nudge-watch-preview`); `p` hides or shows it. It's read-only:
  Enter to type there.
* **Plain panes** (no agent) are quiet grey rows with a `❯` and their folder:
  `· ❯ zsh  ~/workspace/…/tmux-nudge`. Long folders are shortened in the middle,
  keeping the nearest ones, and dropped on very narrow popups.
* **`x` closes things**, always after a y/n:
  * on an agent row it **stops the agent** (SIGTERM, then SIGKILL if it hasn't quit after
    3 seconds). The pane stays, back at its shell, and becomes a plain pane;
  * on a plain pane row it **closes the pane**, so `x` twice stops an agent and then
    removes its pane;
  * on a window row it **closes the window**; the prompt says how many agents are in it.
  * Session rows: nothing. An agent started as the pane's own command (no shell
    underneath) takes its pane with it, and the prompt says so, as it does when closing
    a window's last pane or a session's last window.
* **The cursor starts on the pane you were in.** `n` walks the panes that need you, and
  Enter jumps there. (`set -g @nudge-watch-start attention` starts on the most urgent pane
  instead.)

| glyph | state | meaning |
|---|---|---|
| `●` | waiting | blocked on you: a permission dialog or a question |
| `✗` | error | the turn failed |
| `◐` | busy | working. Shows the current tool, e.g. `Bash: npm test` |
| `✓` | done | finished a turn you haven't looked at yet (looking at the pane marks it seen; see `@agent-seen-on`) |
| `○` | idle | ready for your next prompt (and you have seen it) |
| `·` | none | not an agent: `· ❯ command  folder` in grey (`a` hides these) |

## Look

![tmux-nudge overview popup](./overview.png)

Every element can be switched on or off by itself (all on by default except the margin bar):

| | option | what it does |
|---|---|---|
| **which agent** | `@nudge-watch-tool-mark` | a mark in the tool's colour: `✻` Claude, `󰊠` Kiro, `⌬` Codex, `✦` Gemini, `◈` OpenCode, `▲` Aider, `◇` anything else |
| | `@nudge-watch-tool-column` | the tool's name in a right-aligned column |
| | `@nudge-watch-tool-tint` | the pane's name drawn in the tool's colour |
| **waiting / unseen** | `@nudge-watch-unseen-bar` | `▌` in the left margin of the pane and its window (visible even when folded). **Off by default** |
| | `@nudge-watch-unseen-breathe` | the state glyph pulses bright and dim, like the pane labels |
| | `@nudge-watch-unseen-dot` | `•` after the age as well. **Off by default**: the blinking glyph already says it |
| **busy** | `@nudge-watch-busy` | `wave` (default) `▁▂▃` meter, `phases` (◐ rotates), `orbit` (braille spinner), `track` (bouncing dot), `spark` (the tool's own mark animates, e.g. Claude's `·✢✳✶✻`), or `off` |

The marks are our own nods, not logos. The Kiro ghost is a Nerd Font glyph; Ghostty and
most patched fonts include it. Symbols such as `⌬` come from your terminal's fallback font
when your main font lacks them. Change any mark or colour with `@nudge-watch-tools`:

```tmux
set -g @nudge-watch-tools "claude=:203 kiro=K myagent=☼:214"   # name=icon:colour, either part optional
```

These markers go on ● waiting, ✗ error and ✓ done. Waiting and error stay marked until
the agent moves on. **Done** means "finished, not looked at yet", and `@agent-seen-on`
decides when it becomes ○ idle, for the popup and the blinking labels alike;
`@nudge-watch-seen-on` overrides it for the popup only.

* `focus` (default): as soon as you look at the pane by any route (the popup, keys,
  mouse, or a window or session switch), using tmux hooks at index `[4242]`, so your own
  hooks are untouched. With `set -g focus-events on`, a turn that finishes while you're
  already watching that pane never shows as unseen, and returning to the terminal counts
  as looking.
* `prompt`: only your next prompt to that agent.
* `jump` (`@nudge-watch-seen-on` only): only jumping from the popup.

To try every style animated: `scripts/style-demo.sh`.

## Names

Panes show the name you gave the session, not a generic `claude`. If you `/rename test`
in Claude Code, the pane shows **test**. The name is resolved in this order:

1. A name you set in the overview with `r`.
2. The session name the agent reports. For Claude that's `/rename`, read from the
   transcript and from Claude's own session file, so it appears immediately.
3. The terminal title the agent sets, e.g. Claude's task summary.
4. `tool · directory`.

## How it works: the `@agent_*` contract

All agent state lives in **tmux pane options**, not in files:

```
@agent_tool  @agent_state  @agent_state_since  @agent_name  @agent_activity
@agent_session_id  @agent_pid  @agent_name_manual
```

* **Writers:** `agent-hook.sh` is registered on each agent CLI's lifecycle events:

  | CLI | Where | Busy · done · idle | Waiting (needs you) | Activity | Session name |
  |---|---|---|---|---|---|
  | Claude Code | `~/.claude/settings.json` | ✓ | ✓ | ✓ | ✓ `/rename` |
  | Codex | `~/.codex/hooks.json` | ✓ | ✓ approval prompts | ✓ | — |
  | OpenCode | a plugin in `~/.config/opencode/plugins/` (no shell hooks) | ✓ | ✓ permission prompts | ✓ | ✓ its session title |
  | Kiro CLI | your default `~/.kiro/agents/*.json` | ✓ | — (no such event) | ✓ | — |

  **Codex ignores a new hook until you approve it once:** run `codex`, open `/hooks`, and
  approve. Because the hook lives at a fixed path (below), that approval survives plugin
  updates.

  **Codex and its shared background server.** Codex (0.169+) normally runs every session
  inside one shared server, which also runs the hooks, so the hook can't take the pane from
  its environment. It finds it instead: the pane already showing that session, else the one
  pane running Codex in the session's folder. With two Codex sessions in the same folder it
  can't tell them apart and records nothing for the new one. For exact tracking, run Codex
  in the pane itself:
  ```sh
  alias codex='codex --no-daemon'
  ```
* **Shared with tmux-ai-sessions-restore.** Both plugins ship an identical copy of the hook
  and its installer, so either works alone, and with both installed each agent event still
  runs one hook (sessions-restore resumes Claude, Kiro and OpenCode from
  `@agent_session_id`, which is recorded on the first prompt):
  * the hook is installed at one fixed path,
    `${XDG_DATA_HOME:-~/.local/share}/harnessed-ai/agent-hook.sh`, and every CLI's config
    points there; a plugin replaces it only with a newer `agent-hook-version` (line 2 of the
    script), so an older plugin never downgrades it and the configs never change;
  * each loaded plugin advertises itself in `@agent-hook-provider-<plugin>`; uninstalling
    one leaves the hook alone while another still uses it, and the last one out removes it;
  * an up-to-date config is left untouched, so reloading tmux doesn't rewrite it.
* **Listeners.** When a pane's `@agent_state` changes, every global
  `@agent-on-change-<plugin>` command runs with the pane id appended. That's how
  nudge redraws its blinking label.
* **Seen.** `agent-hook.sh --seen <pane>` turns *done* into *idle* and notifies the
  listeners. A finished shell command (`@agent_tool shell`) is cleared instead.
* **Anything can join.** No list of supported agents is needed:
  ```sh
  tmux set -p @agent_state blocked      # from a script, a build, another agent…
  tmux set -p @agent_name "nightly build"
  ```
* **Reader:** the popup makes one `tmux list-panes -a` call per refresh, on each machine.
* **Claude Code without hooks.** Claude's own session files (`~/.claude/sessions/*.json`)
  fill gaps: panes started before the hooks were installed, `/rename` before the next
  prompt, and interrupted turns, for which Claude fires no hook. When the file's status is
  newer than the last hook, it wins in both directions (busy over a stale idle, idle over
  a stale busy). These files are undocumented, so this is best effort. Turn it off with
  `@nudge-watch-claude-sessions off`.
* **Claude sessions moved to Claude Code's background host** ("parked" as a job: the pane
  keeps only a front-end, and hooks run outside tmux). The shared hook (v7) finds the
  pane through the front-end's session file, which records the job it parked and its
  pane, and the popup takes the job's live status instead of the front-end's frozen one.
* State left behind by an agent that crashed is dropped once its pid is gone.

## Install

It comes with tmux-nudge; see [Install](../README.md#install). The popup is a small Go
program, `bin/nudge-watch`. When the plugin loads, it's built in the background if you have
Go, or downloaded from the latest release if you don't. If neither works, the alerts still
do, and opening the popup tries again and shows what went wrong. It needs tmux ≥ 3.3; a Nerd
Font is recommended for the Kiro mark.

Already-running agents show up after their next event, and Claude panes appear immediately
through their session files.

`prefix + a` is only bound if you don't already use that key. To pick another one, or turn
the popup off:

```tmux
set -g @nudge-watch-key o
set -g @nudge-watch off
```

## Other machines

Agents can run in tmux on other machines (a mini PC, a NAS, a server) and show up in the
same overview. Your laptop only looks: the agents live in the remote tmux, so they keep
working while the laptop sleeps or loses Wi-Fi, and their states (done, waiting) are
recorded there, so you see what you missed when you're back.

```sh
nudge watch machine add mini            # an ssh host (from ~/.ssh/config, or user@host)
nudge watch machine add root@10.0.0.5 nas   # with a label
nudge watch machine list                # does each one answer?
```

`machine add` logs in (it may ask for a password or key passphrase), checks the host has
`tmux` and `jq`, installs the shared agent hook there and registers it with the agent CLIs
it finds, and adds the host to `@nudge-watch-machines` for this tmux server. Put the line it
prints in your tmux.conf to keep it:

```tmux
set -g @nudge-watch-machines 'mini nas=root@10.0.0.5'
```

In the popup each machine gets a header row with its totals:

```
▾ 󰌢 This computer                              [Busy: 1]
  ▾ ghostty                                    [Busy: 1]
    …
▾ 󰒋 mini · ssh                     [Waiting: 1 · Busy: 1]
  ▾ build @mini                    [Waiting: 1 · Busy: 1]
    …
▾ 󰒋 nas ! · login needed: press R to log in · last seen 5m ago
▾ 󰒋 gone ! · connection refused · retry in 30s (R now)
```

* **Remote is marked:** this computer's header is blue (`󰌢`), a remote's is orange with a
  server icon (`󰒋`), and so is the `@mini` after each of its sessions (visible even when
  the header has scrolled away); the preview's title starts `mini › …`. A red `!` after
  a machine's name means it isn't answering.
* **Everything works there:** preview, the window layout, rename, `x` (stopping an agent
  sends it SIGTERM, then SIGKILL, over ssh), and Enter, which opens the pane in a local
  window running `ssh -t mini tmux attach …` (one window per machine, reused by later
  jumps). That is tmux inside tmux: your prefix goes to this computer's tmux, so press it
  twice to reach the remote one.
* **When a machine stops answering** its rows stay, dimmed (the last known state), and its
  header says why: `unreachable`, `connection refused`, `login needed`, `host key needs
  approval`, `tmux isn't installed there`. It retries on its own, waiting longer each time
  (1s, 2s, 4s … up to 2 minutes). **`R`** retries now; when the problem needs you (a
  password, a passphrase, a new host key), `R` runs ssh right in the popup so you can
  answer it, and that login then carries the background reads.
* **Cheap:** each machine is read with one `ssh host tmux list-panes …` per refresh, over
  one shared connection (`ControlMaster`, sockets in `~/.ssh/nudge-*`). Background reads never
  prompt (`BatchMode`); a slow or dead machine never holds up the popup.
* The header's `[…]` totals count machines that answer; the status line
  (`nudge watch status`) counts this computer only, so it never waits on ssh.

The remote needs tmux, `jq` and the shared agent hook (`machine add` installs it), not
this plugin. Installing tmux-ai-sessions-restore there too brings its agents back after
the remote reboots.

## Status line

```tmux
set -g status-right '#{E:@nudge-watch-status} %H:%M'    # → ●1 ◐2 ○3
```

## Options

| Option | Default | |
|---|---|---|
| `@nudge-watch` | `on` | `off`: no popup, key or binary |
| `@nudge-watch-key` | `a` | `prefix + key` opens the popup; `off` for no key. The default isn't bound if you already use `prefix + a` |
| `@nudge-watch-popup-width` / `-height` | `70%` / `75%` | popup size |
| `@nudge-watch-popup-title` | `tmux-nudge` | popup border title |
| `@nudge-watch-show-sessions` | `auto` | session level: `on`, `off`, `auto` (only with more than one session) |
| `@nudge-watch-show-all` | `on` | list non-agent panes, in grey |
| `@nudge-watch-sort` | `index` | `attention` puts windows that need you first |
| `@nudge-watch-interval` | `1s` | refresh rate while open |
| `@nudge-watch-claude-sessions` | `on` | read Claude's session files |
| `@nudge-watch-tool-mark` / `-tool-column` / `-tool-tint` | `on` | see [Look](#look) |
| `@nudge-watch-unseen-breathe` | `on` | see [Look](#look) |
| `@nudge-watch-unseen-dot` | `off` | see [Look](#look) |
| `@nudge-watch-unseen-bar` | `off` | see [Look](#look) |
| `@nudge-watch-busy` | `wave` | `wave` `phases` `orbit` `track` `spark` `off` |
| `@nudge-watch-tools` | | per-tool `name=icon:colour` overrides |
| `@agent-seen-on` | `focus` | `focus` `prompt`; for the popup and the pane labels |
| `@nudge-watch-seen-on` | | `focus` `jump` `prompt`; overrides `@agent-seen-on` here |
| `@nudge-watch-start` | `current` | cursor starts on your pane (`current`) or the most urgent one (`attention`) |
| `@nudge-watch-preview` | `auto` | live preview: `auto` (beside the tree at 110+ columns, else below), `right`, `bottom`, `off` (`p` still shows it) |
| `@nudge-watch-machines` | | other machines to show, ssh hosts: `'mini nas=root@10.0.0.5'` (see [Other machines](#other-machines)) |
| `@nudge-watch-ssh` | `ssh` | the ssh command |
| `@nudge-watch-show-machines` | `on` | the machine level (`󰌢 This computer`, `󰒋 mini`): `on`, `off`, `auto` (only with other machines) |

## Keys

`j/k` move · `enter` jump (and mark a `done` pane seen) · `n`/`N` next/previous pane needing
attention · `x` stop the agent / close the pane or window (asks y/n) · `p` show/hide the
preview · `R` reconnect the machine (logs in if it needs you) · `/` filter · `r` rename ·
`a` show/hide non-agent panes · `h/l` or `space` fold · `q`/`esc` quit

## CLI

```sh
nudge watch            # the tree (what the popup runs)
nudge watch status     # counts for the status line (--plain without tmux styles)
nudge watch list       # plain-text tree, for scripts and debugging
nudge watch seen       # mark done panes on focused clients seen (what the hooks run)
nudge watch machine add <host> [label]   # set up another machine (see Other machines)
nudge watch machine list                 # which machines answer
```

`nudge` is `bin/nudge` in the plugin's folder.

## Roadmap

* **Remote alerts:** a status-bar chip for agents waiting on other machines,
  and `prefix + g` reaching them.
* Gemini on the shared hook (sessions-restore captures it with its own hook).

## Development

```sh
go test ./...           # model, parser, Claude enricher, tree, styles
tests/watch_test.sh     # key, hooks, options, missing binary, uninstall
tests/alert_test.sh     # Mac notifications and sounds, with fake notifiers
tests/hook_test.sh      # agent-hook.sh + nudge watch end to end, on an isolated tmux server
tests/remote_test.sh    # other machines, with a fake ssh
tests/opencode_adapter_test.sh   # the OpenCode plugin, driven by Node with OpenCode's event shapes
scripts/install-watch.sh --force
scripts/style-demo.sh   # every row style, animated, in your terminal
```

The demo GIF and screenshot are recorded from a real tmux client on an isolated server
(`demo/`). Its screen is emulated with pyte and drawn in a Nerd Font, so the popup overlay
is exactly what tmux renders:

```sh
python3 -m venv .venv && .venv/bin/pip install pyte pillow fonttools
.venv/bin/python demo/record.py      # → docs/overview.gif, docs/overview.png
```
