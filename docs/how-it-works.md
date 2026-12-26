# How it works

Agents and shells report what they're doing; nudge draws it.

| Source | How it reports |
|---|---|
| Claude Code, Codex, OpenCode, Kiro CLI | one shared hook, `agent-hook.sh`, on their lifecycle events |
| Shell commands | `shell/nudge.sh`, loaded by your `~/.zshrc` or `~/.bashrc` |
| Anything else | the `nudge` command |

## What it draws

- **A label on the pane's border.** It says what happened and to whom, and blinks.
- **The window's borders** take the state's colour. The active pane keeps its own.
- **The window's entry in the status bar** blinks, unless you're on that window. With several
  panes, it shows the most urgent: waiting, then error, then done.
- **A chip for other sessions** in front of your `status-right`, such as `● infra:2 build +1`:
  the most urgent one elsewhere, and how many more there are.

Windows with an agent keep a label row all the time, because adding and removing it would
resize the panes. Other windows get one only while something in them is flagged.

A small daemon does the blinking and clears labels when you look. It starts with the first
label and stops after the last.

nudge keeps your `pane-border-format` and `status-right` and adds to them. It uses tmux hooks at
fixed positions, `[4242]` and `[4243]`, so yours aren't touched. `nudge uninstall` puts
everything back.

## The agent hook

`agent-hook.sh` writes each agent's state to tmux pane options (`@agent_state` and others).
The labels, the overview and the Mac alerts all read those. The full list is in
[overview.md](overview.md#how-it-works-the-agent_-contract).

| Agent state | When | Label |
|---|---|---|
| `blocked` | a permission prompt or question | waiting |
| `done` | the turn finished | done |
| `error` | the turn failed | error |
| `working`, `idle` | it's busy, or you've seen it | none |

The hook lives at one fixed path, `~/.local/share/harnessed-ai/agent-hook.sh` (or under
`$XDG_DATA_HOME`), and every agent's config points there. Other plugins, such as
[tmux-ai-sessions-restore](https://github.com/harnessed-ai/tmux-ai-sessions-restore), share it,
so each event runs one hook. It's never replaced by an older version, and it's removed with the
last plugin that uses it.

**Codex with two sessions in one folder.** Codex runs its sessions in a shared background
server, so the hook finds the pane by folder. With two sessions in one folder it can't tell
them apart, and records nothing for the new one. For exact tracking:

```sh
alias codex='codex --no-daemon'
```

## Other agents and scripts

From a script or build, flag a pane yourself:

```sh
nudge on -t %5 -s done    # needs-input | done | error; without -t, the current pane
nudge off -t %5
```

From another agent's hooks (aider, gemini-cli and so on), when it runs inside tmux:

```sh
nudge hook needs-input    # or: done | error | clear
```

It finds the pane from `$TMUX_PANE`, ignores anything the agent passes to it, and never fails,
so it can't block the agent. To show up in the overview as well, set
[the pane options](overview.md#how-it-works-the-agent_-contract) instead.

## The command line

`nudge` is `bin/nudge` in the plugin's folder. It isn't added to your `PATH`; for short commands,
add an alias:

```sh
alias nudge=~/.tmux/plugins/tmux-nudge/bin/nudge
```

| Command | Does |
|---|---|
| `nudge on` / `off` / `status` | flag a pane, clear it, list flagged panes |
| `nudge next` | go to the next pane that needs you (`prefix + g`) |
| `nudge watch` | the overview (`prefix + a`); also `status`, `list`, `machine add <host>` |
| `nudge alert-test [state]` | try the Mac notification and sound |
| `nudge install` / `uninstall` | connect or disconnect your shell and agents |
| `nudge init` | set up the drawing again, without reloading tmux |
| `nudge hook <state>` | for other agents, above |
| `nudge shell-init` | print the line for your shell's startup file |
| `nudge claude-config`, `codex-config`, `kiro-config` | print the hooks, to add them by hand |
