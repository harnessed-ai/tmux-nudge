#!/usr/bin/env bash
# fake-agent.sh <prompt> <reply...> — an "agent transcript" for demo panes. Each line typed
# into the pane (tmux send-keys) is added to the reply. Generic on purpose: it only has to
# look like a conversation, not like any real CLI.
prompt="$1"; shift
lines=("$@")
dim=$'\e[38;5;242m' acc=$'\e[38;5;75m' ask=$'\e[38;5;214m' ok=$'\e[38;5;78m' rst=$'\e[0m' bold=$'\e[1m'
stty -echo 2>/dev/null
draw() {
	clear
	printf '\n %s❯%s %s%s%s\n\n' "$acc" "$rst" "$bold" "$prompt" "$rst"
	local line
	for line in "${lines[@]}"; do
		case "$line" in
			"?"*) printf '   %s%s%s\n' "$ask" "${line#\?}" "$rst" ;;
			"+"*) printf '   %s%s%s\n' "$ok" "${line#+}" "$rst" ;;
			*) printf '   %s\n' "$line" ;;
		esac
	done
	printf '\n %s────────────────────────────────%s\n %s❯%s ' "$dim" "$rst" "$acc" "$rst"
}
draw
while IFS= read -r line; do lines+=("$line"); draw; done
exec sleep 3600
