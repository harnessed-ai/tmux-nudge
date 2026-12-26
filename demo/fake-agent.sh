#!/usr/bin/env bash
# fake-agent.sh <prompt> <reply...> — a still "agent transcript" for demo panes.
# Generic on purpose: it only has to look like a conversation, not like any real CLI.
prompt="$1"; shift
dim=$'\e[38;5;242m' acc=$'\e[38;5;75m' rst=$'\e[0m' bold=$'\e[1m'
clear
printf '\n %s❯%s %s%s%s\n\n' "$acc" "$rst" "$bold" "$prompt" "$rst"
for line in "$@"; do printf '   %s\n' "$line"; done
printf '\n %s─────────────────────────────────────────%s\n %s❯%s ' "$dim" "$rst" "$acc" "$rst"
exec sleep 3600
