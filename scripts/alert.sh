#!/usr/bin/env bash
# alert.sh — a macOS notification and/or sound when an AI agent finishes, needs you or fails.
#
#   alert.sh <pane> <done|waiting|error>   run by `nudge sync` when an agent's state changes
#   alert.sh --test [done|waiting|error]   send a sample now, whatever the options say
#
# Options (off by default):
#   @nudge-alert          on: show a notification
#   @nudge-sound          on: play a sound
#   @nudge-alert-on       which states, for both           (default: done waiting error)
#   @nudge-sound-done / -waiting / -error
#                         a macOS sound name or a file     (default: Glass / Ping / Basso)
#
# Quiet while the pane is on screen in a focused terminal. Whether the terminal is focused
# is only known with tmux's `focus-events on`; without it, on screen counts as looking.
#
# terminal-notifier is used when installed: clicking its notification jumps to the pane.
# Otherwise, or when macOS doesn't allow it to notify, osascript shows it instead, and a
# click can't do that.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# tmux servers started by an app may not have Homebrew's folders.
PATH="$PATH:/opt/homebrew/bin:/usr/local/bin"
US=$'\x1f'

tmux() {
	if [ -n "${NUDGE_SOCKET:-}" ]; then command tmux -L "$NUDGE_SOCKET" "$@"
	else command tmux "$@"; fi
}
opt() {
	local v
	v="$(tmux show-option -gqv "$1" 2>/dev/null)"
	printf '%s' "${v:-$2}"
}
has() { command -v "$1" >/dev/null 2>&1; }

# Is this pane visible in a terminal you're focused on?
looking_at() {
	local pane="$1" win focus flags cwin cpane zoomed
	win="$(tmux display-message -p -t "$pane" '#{window_id}' 2>/dev/null)"
	focus="$(opt focus-events off)"
	while IFS="$US" read -r flags cwin cpane zoomed; do
		[ "$cwin" = "$win" ] || continue
		case ",$flags," in *,control-mode,*) continue ;; esac
		if [ "$focus" = on ]; then case ",$flags," in *,focused,*) ;; *) continue ;; esac; fi
		# Another pane zoomed over it hides it.
		if [ "$zoomed" = 1 ] && [ "$cpane" != "$pane" ]; then continue; fi
		return 0
	done < <(tmux list-clients -F "#{client_flags}${US}#{window_id}${US}#{pane_id}${US}#{window_zoomed_flag}" 2>/dev/null)
	return 1
}

# The app to bring forward on a click: the terminal you last used tmux in.
terminal_app() {
	local term
	term="$(tmux list-clients -F '#{client_activity} #{client_termname}' 2>/dev/null | sort -rn | head -1)"
	case "${term#* }" in
		*ghostty*) echo com.mitchellh.ghostty ;;
		*kitty*) echo net.kovidgoyal.kitty ;;
		*alacritty*) echo org.alacritty ;;
		*wezterm*) echo com.github.wez.wezterm ;;
		*) tmux show-environment -g __CFBundleIdentifier 2>/dev/null | sed -n 's/^__CFBundleIdentifier=//p' ;;
	esac
}

VIA="" # what showed the notification
notify() { # notify <pane or ""> <title> <body>
	local pane="$1" title="$2" body="$3" app args click
	if has terminal-notifier; then
		args=(-title "$title" -message "$body" -group "tmux-nudge${pane}")
		app="$(terminal_app)"
		[ -z "$app" ] || args+=(-activate "$app")
		if [[ "$pane" =~ ^%[0-9]+$ ]]; then
			# Runs in a shell of its own, outside tmux: everything it needs, quoted.
			printf -v click 'PATH=%q TMUX=%q NUDGE_SOCKET=%q %q jump -t %q' \
				"$PATH" "${TMUX:-}" "${NUDGE_SOCKET:-}" "$ROOT/bin/nudge" "$pane"
			args+=(-execute "$click")
		fi
		if terminal-notifier "${args[@]}" >/dev/null 2>&1; then VIA=terminal-notifier; return 0; fi
	fi
	if has osascript; then
		# The text goes in as arguments, never as script source. The title is first
		# because it can't start with a dash.
		osascript -e 'on run argv' \
			-e 'display notification (item 2 of argv) with title (item 1 of argv)' \
			-e 'end run' "$title" "$body" >/dev/null 2>&1 && VIA=osascript
	else
		return 1
	fi
}

play() { # play <state>
	local name file=""
	case "$1" in
		done) name="$(opt @nudge-sound-done Glass)" ;;
		error) name="$(opt @nudge-sound-error Basso)" ;;
		*) name="$(opt @nudge-sound-waiting Ping)" ;;
	esac
	case "$name" in
		"~/"*) file="$HOME/${name#\~/}" ;;
		/*) file="$name" ;;
		*)
			for file in "$HOME/Library/Sounds/$name".* "/System/Library/Sounds/$name".*; do
				[ -f "$file" ] && break
			done ;;
	esac
	[ -f "$file" ] && has afplay || return 1
	afplay "$file" >/dev/null 2>&1
}

title_for() { # title_for <state> <name>
	case "$1" in
		done) printf '✓ %s finished' "$2" ;;
		error) printf '✗ %s failed' "$2" ;;
		*) printf '● %s needs you' "$2" ;;
	esac
}

if [ "${1:-}" = --test ]; then
	state="${2:-done}"
	case "$state" in done|waiting|error) ;; *) echo "usage: nudge alert-test [done|waiting|error]" >&2; exit 2 ;; esac
	if [ "$(uname -s)" != Darwin ]; then echo "Mac alerts only work on macOS." >&2; exit 1; fi
	rc=0
	if notify "${TMUX_PANE:-}" "$(title_for "$state" "test agent")" "a sample from nudge alert-test"; then
		if [ "$VIA" = terminal-notifier ]; then
			echo "✓ notification sent with terminal-notifier (click it to jump to the pane)"
		elif has terminal-notifier; then
			echo "✓ notification sent with osascript, because terminal-notifier isn't allowed to notify:"
			echo "  turn it on in System Settings → Notifications to jump to the pane on click."
		else
			echo "✓ notification sent with osascript (install terminal-notifier to jump to the pane on click)"
		fi
		echo "  Didn't see it? Allow it in System Settings → Notifications, and check that no Focus is muting it."
	else
		echo "✗ the notification could not be sent"; rc=1
	fi
	if play "$state"; then echo "✓ sound played"; else echo "✗ no sound: check @nudge-sound-$state"; rc=1; fi
	echo "  @nudge-alert is $(opt @nudge-alert off), @nudge-sound is $(opt @nudge-sound off)"
	exit "$rc"
fi

pane="${1:-}" state="${2:-}"
[ -n "$pane" ] && [ -n "$state" ] || exit 0
alert="$(opt @nudge-alert off)" sound="$(opt @nudge-sound off)"
[ "$alert" = on ] || [ "$sound" = on ] || exit 0
[ "$(uname -s)" = Darwin ] || exit 0
case " $(opt @nudge-alert-on "done waiting error" | tr ',' ' ') " in *" $state "*) ;; *) exit 0 ;; esac
! looking_at "$pane" || exit 0

if [ "$sound" = on ]; then play "$state" & fi
if [ "$alert" = on ]; then
	IFS="$US" read -r manual name tool session window activity < <(tmux display-message -p -t "$pane" \
		"#{=/40/…:@agent_name_manual}${US}#{=/40/…:@agent_name}${US}#{@agent_tool}${US}#{session_name}${US}#{window_index}:#{window_name}${US}#{=/120/…:@agent_activity}" 2>/dev/null)
	body="in ${session:-tmux} › ${window:-}"
	[ "$state" != waiting ] || [ -z "${activity:-}" ] || body+=" · $activity"
	notify "$pane" "$(title_for "$state" "${manual:-${name:-${tool:-agent}}}")" "$body"
fi
wait
exit 0
