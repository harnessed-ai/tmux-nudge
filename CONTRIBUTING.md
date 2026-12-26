# Contributing

Load your checkout instead of the installed plugin, and your edits are live:

```tmux
run-shell '~/src/tmux-nudge/nudge.tmux'
```

To see the labels without touching your own tmux, run `experiments/try-engine.sh` from a
terminal outside tmux.

## Tests

They run on isolated tmux servers with a scratch home folder, so your setup is safe.

```sh
go test ./...                    # the overview
tests/contract_test.sh           # labels, other sessions, install and uninstall
tests/watch_test.sh              # startup, keys, downloads, shell line, uninstall
tests/shell_test.sh              # the shell trigger, in real zsh and bash
tests/alert_test.sh              # Mac alerts, with fake notifiers
tests/hook_test.sh               # the shared agent hook and its installer
tests/remote_test.sh             # other machines, with a fake ssh
tests/opencode_adapter_test.sh   # the OpenCode plugin (needs node)
```

## Recording the images

```sh
python3 -m venv .venv && .venv/bin/pip install pyte pillow fonttools
.venv/bin/python demo/record.py          # docs/hero.gif, docs/overview.gif, docs/overview.png
```

This needs ffmpeg and a Nerd Font. The agents in it are staged.

## Releasing

Update `VERSION`, commit, then push a matching tag (`v1.0.1`). GitHub Actions builds the
overview for macOS and Linux with a `SHA256SUMS` file. `scripts/install-watch.sh` downloads the
release named in `VERSION`, so push the tag together with the commit.

`agent-hook.sh`, `install-hooks.sh`, `uninstall-hooks.sh` and `agent-hook-opencode.js` are shared
with tmux-ai-sessions-restore. When the hook changes, raise the version on its second line.
