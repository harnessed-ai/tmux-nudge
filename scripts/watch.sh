#!/usr/bin/env bash
# watch.sh — the overview popup: key binding, "seen" hooks, and running its binary.
#
#   watch.sh init             set it up (nudge.tmux runs this on load)
#   watch.sh uninstall        remove the key, hooks and status option
#   watch.sh run [command…]   what `nudge watch` runs; gets the binary first if it's missing
#
# Options (set before the plugin loads):
#   @nudge-watch                on | off: no popup, no key, no binary          (default: on)
#   @nudge-watch-key            prefix key that opens the popup, or off         (default: a,
#                               unless you already use that key for something else)
#   @nudge-watch-popup-width    popup width                                     (default: 70%)
#   @nudge-watch-popup-height   popup height                                    (default: 75%)
#   @nudge-watch-popup-title    popup border title                       (default: tmux-nudge)
#   @nudge-watch-seen-on        focus | jump | prompt: when a finished agent counts as
#                               looked at (default: @agent-seen-on, which defaults to focus)
# The options for how the popup looks are listed in docs/overview.md.
#
# Nothing here may break tmux startup: without the binary, nudge's alerts work as usual.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="$ROOT/bin/nudge-watch"
NUDGE="$ROOT/bin/nudge"
HOOK_IDX=4242 # fixed, so reloads replace our hooks and yours are untouched
SEEN_HOOKS="session-window-changed client-session-changed client-focus-in client-attached"

tmux() {
	if [ -n "${NUDGE_SOCKET:-}" ]; then command tmux -L "$NUDGE_SOCKET" "$@"
	else command tmux "$@"; fi
}

opt() {
	local v
	v="$(tmux show-option -gqv "$1" 2>/dev/null)"
	printf '%s' "${v:-$2}"
}

# What prefix + <key> does now, if anything. (Not `list-keys … <key>`: it prints nothing
# on some tmux versions, which would read as "free".)
binding() {
	tmux list-keys -T prefix 2>/dev/null |
		K="$1" awk '{ for (i = 1; i < NF; i++) if ($i == "prefix") { if ($(i + 1) == ENVIRON["K"]) print; break } }'
}
is_ours() { case "$1" in *nudge*" watch"*|*tmux-ai-watch*) return 0 ;; esac; return 1; }

unbind_ours() {
	local old
	old="$(opt @nudge_watch_bound_key "")"
	[ -n "$old" ] || return 0
	if is_ours "$(binding "$old")"; then tmux unbind-key "$old" 2>/dev/null; fi
	tmux set-option -gu @nudge_watch_bound_key 2>/dev/null
}

bind_popup() {
	local key chosen cur
	chosen="$(opt @nudge-watch-key "")"
	key="${chosen:-a}"
	[ "$key" = "$(opt @nudge_watch_bound_key "")" ] || unbind_ours
	[ "$key" != off ] || return 0
	cur="$(binding "$key")"
	# Never take over a key you use for something else, unless you asked for that key.
	if [ -z "$chosen" ] && [ -n "$cur" ] && ! is_ours "$cur"; then return 0; fi
	tmux bind-key "$key" display-popup -E \
		-w "$(opt @nudge-watch-popup-width 70%)" -h "$(opt @nudge-watch-popup-height 75%)" \
		-T " $(opt @nudge-watch-popup-title tmux-nudge) " "'$NUDGE' watch" 2>/dev/null || return 0
	tmux set-option -g @nudge_watch_bound_key "$key"
}

clear_seen_hooks() {
	local h
	for h in $SEEN_HOOKS; do tmux set-hook -gu "${h}[$HOOK_IDX]" 2>/dev/null; done
	tmux set-hook -gwu "window-pane-changed[$HOOK_IDX]" 2>/dev/null
}

# "Seen": with focus (the default), reaching a pane by any route marks its finished agent
# seen. jump: only jumping there from the popup. prompt: only your next prompt.
set_seen_hooks() {
	local seen_on cmd h
	seen_on="$(opt @nudge-watch-seen-on "$(opt @agent-seen-on focus)")"
	case "$seen_on" in
		focus|prompt) [ -n "$(opt @agent-seen-on "")" ] || tmux set-option -g @agent-seen-on "$seen_on" ;;
	esac
	if [ "$seen_on" != focus ]; then clear_seen_hooks; return 0; fi
	cmd="run-shell -b '[ ! -x \"$BIN\" ] || \"$BIN\" seen'"
	for h in $SEEN_HOOKS; do tmux set-hook -g "${h}[$HOOK_IDX]" "$cmd" 2>/dev/null; done
	tmux set-hook -gw "window-pane-changed[$HOOK_IDX]" "$cmd" 2>/dev/null
}

uninstall() {
	unbind_ours
	clear_seen_hooks
	tmux set-option -gu @nudge-watch-status 2>/dev/null
	return 0
}

init() {
	# Left behind on a running server by the separate tmux-ai-watch plugin this came from.
	tmux set-option -gu @agent-hook-provider-ai-watch 2>/dev/null
	if [ "$(opt @nudge-watch on)" = off ]; then uninstall; return 0; fi
	bind_popup
	set_seen_hooks
	# For status lines: #{E:@nudge-watch-status} → "●1 ◐2 ○3"
	tmux set-option -g @nudge-watch-status "#('$NUDGE' watch status)"
	# Build or download the binary when it's missing or out of date, without holding up
	# tmux. If that fails, opening the popup tries again and shows why. With
	# @nudge-auto-install off nothing is fetched until you open the popup.
	[ "$(opt @nudge-auto-install on)" != off ] || return 0
	tmux run-shell -b "'$ROOT/scripts/install-watch.sh' >/dev/null 2>&1 || true"
}

run() {
	if [ ! -x "$BIN" ]; then
		case "${1:-}" in status|seen) return 0 ;; esac # run by tmux: stay quiet
		echo "Getting the overview ready (first run only)…" >&2
		if ! "$ROOT/scripts/install-watch.sh" >&2; then
			if [ $# -eq 0 ] && [ -t 0 ]; then printf '\nPress any key to close.' >&2; read -rsn1; fi
			return 1
		fi
	fi
	exec "$BIN" "$@"
}

cmd="${1:-}"; shift 2>/dev/null || true
case "$cmd" in
	init) init ;;
	uninstall) uninstall ;;
	run) run "$@" ;;
	*) echo "usage: watch.sh {init | uninstall | run [command…]}" >&2; exit 2 ;;
esac
