# tmux-nudge

**Know which tmux pane needs you.**

Run several AI agents in tmux and stop checking on them. When one finishes or asks for
permission, its pane gets a blinking label, and `prefix + g` takes you there.

<img src="docs/hero.gif" width="800" alt="Two AI agents side by side in tmux. One asks for permission and its pane gets a blinking orange 'waiting' label. Pressing prefix + g jumps to it; pressing it again jumps to an agent that finished in another session.">

Add this to your tmux config and press `prefix + I` ([TPM](https://github.com/tmux-plugins/tpm)):

```tmux
set -g @plugin 'harnessed-ai/tmux-nudge'
```

Works with Claude Code, Codex, OpenCode, Kiro CLI and any long-running shell command.
[Requirements](#install) · [What it changes on your machine](#what-it-changes-on-your-machine) · [Uninstall](#uninstall)

## Daily use

| Key | Does |
|---|---|
| `prefix + g` | go to the next pane that needs you, in any session |
| `prefix + a` | open the overview of every agent |

If you already use one of these keys, nudge leaves yours alone; [pick another](#common-options).

| Label | Colour | Means |
|---|---|---|
| `● waiting` | orange | it needs your answer or permission |
| `✓ done` | green | it finished, and you haven't looked yet |
| `✗ error` | red | the turn or command failed |

A label clears when you look at the pane. A waiting agent still counts as waiting in the
overview until you answer it. When something needs you in another session, your status bar
shows which one.

## See every agent

<img src="docs/overview.png" width="800" alt="The overview popup: agents grouped by session and window with their state, current activity and time, and a preview of the selected agent's question.">

`prefix + a` shows every agent, what it's doing and for how long, with a live preview. Press
`n` for the next one that needs you, `Enter` to go there, or `x` to stop it. It can include
agents on other machines over ssh. [More about the overview](docs/overview.md).

## Mac notifications

<img src="docs/notification.png" width="344" alt="A macOS notification that reads: test agent needs you.">

Get a notification, a sound, or both when an agent needs you while you're looking elsewhere:

```tmux
set -g focus-events on    # so nudge knows when you're in another app
set -g @nudge-alert on
set -g @nudge-sound on    # Glass: done · Ping: waiting · Basso: error
```

To make a click take you to the pane, `brew install terminal-notifier`.

<details>
<summary>Nothing appears?</summary>

Run `~/.tmux/plugins/tmux-nudge/bin/nudge alert-test`. It says which app sent the notification.

- **Permission:** allow that app (Script Editor or terminal-notifier) in System Settings →
  Notifications.
- **Focus:** a Focus hides banners but not nudge's sound. Add the app to that Focus's allowed
  apps.
- **terminal-notifier never asks for permission:** copy it to where macOS looks, open it once
  and click Allow:

  ```sh
  mkdir -p ~/Applications
  cp -R "$(brew --prefix terminal-notifier)/terminal-notifier.app" ~/Applications/
  open ~/Applications/terminal-notifier.app --args -title nudge -message "permission check"
  ```
</details>

## Install

**You need** macOS or Linux, tmux 3.3 or later (tested on 3.6 and 3.7), and `jq`. The
overview is a small Go program: it's built if you have Go, or downloaded if you don't.

1. Add the plugin line above and press `prefix + I`.
2. Open a new shell, so long-running commands are watched too.
3. **Codex only:** run `codex`, open `/hooks` and approve the hook. Codex ignores it until then.
4. Check that it works. Split your window, then flag the other pane:

   ```sh
   ~/.tmux/plugins/tmux-nudge/bin/nudge on -t '{last}' -s done
   ```

Agents that are already running show up after their next prompt or tool call. If TPM keeps
your plugins somewhere else, such as `~/.config/tmux/plugins`, use that path instead.

**To update,** press `prefix + U` in tmux and enter `tmux-nudge`.

<details>
<summary>Install without TPM</summary>

```sh
git clone https://github.com/harnessed-ai/tmux-nudge ~/src/tmux-nudge
```

```tmux
run-shell '~/src/tmux-nudge/nudge.tmux'
```

If you move between two copies, run `bin/nudge install` from the one you keep before you
delete the other.
</details>

## Supported agents

| | Done | Waiting | Error | Setup |
|---|---|---|---|---|
| Claude Code | yes | yes | yes | none |
| Codex | yes | yes | no | approve once in `/hooks` |
| OpenCode | yes | yes | yes | none |
| Kiro CLI | yes | **no** | no | none; default agent only |
| Shell commands | yes | no | yes | zsh, or bash 4.4+ |

A shell command is flagged when it ran for more than 15 seconds and you've left its pane.
[Connect another agent or script](docs/how-it-works.md#other-agents-and-scripts).

## Common options

Set these before the plugin loads. [All options](docs/options.md).

| Option | Default | |
|---|---|---|
| `@nudge-jump-key` | `g` | key that jumps to the next pane, or `off` |
| `@nudge-watch-key` | `a` | key that opens the overview, or `off` |
| `@nudge-alert`, `@nudge-sound` | `off` | Mac notification and sound |
| `@nudge-min-seconds` | `15` | how long a shell command runs before it counts |
| `@agent-seen-on` | `focus` | `prompt`: labels stay until you reply, not just look |

## What it changes on your machine

Installing connects nudge to the tools you have. It keeps your own settings and backs up each
existing file before changing it.

| Where | What | Undone by uninstall |
|---|---|---|
| `~/.zshrc`, `~/.bashrc` | one line that loads the shell trigger | yes |
| `~/.claude/settings.json`, `~/.codex/hooks.json` | hooks that report the agent's state | yes |
| `~/.kiro/agents/<default>.json` | the same hooks; the file is created if you have none | hooks yes, file no |
| `~/.config/opencode/plugins/` | a small plugin file | yes |
| `~/.local/share/harnessed-ai/` | the hook script they all run | yes |
| tmux, while it runs | border and status formats, two keys, hooks | yes |

**Network:** without Go, the overview is downloaded from this repo's GitHub release and
checked against the release's SHA-256 list. With Go, building it may fetch Go modules. Nudge
sends nothing about you or your agents anywhere.

To skip all of this, set `@nudge-auto-install off` before the first load. You can run
`bin/nudge install` yourself later.

## Uninstall

1. Inside tmux, run `~/.tmux/plugins/tmux-nudge/bin/nudge uninstall`.
2. Remove the plugin line from your tmux config.
3. Open new shells, then delete the plugin folder.

Backups stay next to the files they came from (`*.nudge-bak-*`, `*.agent-hook-bak-*`). The
shared hook also stays if
[tmux-ai-sessions-restore](https://github.com/harnessed-ai/tmux-ai-sessions-restore) uses it.

## More

[The overview](docs/overview.md) · [All options](docs/options.md) ·
[How it works, and the command line](docs/how-it-works.md) · [Contributing](CONTRIBUTING.md) ·
[MIT license](LICENSE)
