#!/usr/bin/env bash
# tmux-nudge plugin entry point (TPM-compatible).
#
# Install with TPM:
#   set -g @plugin 'harnessed-ai/tmux-nudge'
# then press prefix + I. That's it — this sets up the renderer, the overview popup
# (prefix + a) and, on first load, wires the shell + AI agent integrations for you
# (idempotent, with backups). To skip the auto-wiring:  set -g @nudge-auto-install 'off'
CURRENT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Renderer + options (reads your @nudge-* config).
"$CURRENT_DIR/bin/nudge" init

# The overview popup (prefix + a) and its @nudge-watch-* options.
"$CURRENT_DIR/scripts/watch.sh" init

# Wire the integrations once. Backgrounded so tmux startup never blocks; a stamp
# file keeps it from re-running on every start. The stamp is versioned: bumping it makes
# existing installs re-run once (v2: move AI agents onto the shared agent-hook.sh;
# v3: the hook at its fixed path, plus Codex and OpenCode).
auto="$(tmux show -gv @nudge-auto-install 2>/dev/null || echo on)"
STAMP="$CURRENT_DIR/.nudge-installed-v3"
if [ "$auto" != "off" ]; then
  command -v jq >/dev/null 2>&1 ||
    tmux display-message "tmux-nudge: install jq to get alerts from AI agents, then reload tmux" 2>/dev/null || true
  if [ ! -f "$STAMP" ]; then
    tmux run-shell -b "'$CURRENT_DIR/bin/nudge' install >/dev/null 2>&1 && touch '$STAMP' || true"
  else
    # Already wired: just keep the shared agent hook current after plugin updates, and
    # pick up agent CLIs installed since. Changes nothing when it's already right.
    tmux run-shell -b "'$CURRENT_DIR/scripts/install-hooks.sh' >/dev/null 2>&1 || true"
  fi
fi
