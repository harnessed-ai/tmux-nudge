#!/usr/bin/env bash
# fake-ssh.sh — a stand-in for ssh in tests (NUDGE_WATCH_SSH=tests/fake-ssh.sh). Takes ssh's
# options, then a host and a command, and runs the command against that host's own tmux
# server: an isolated one under $FAKE_SSH_ROOT/<host>/ (TMUX_TMPDIR), with its own HOME
# there too. Each host's state
# file says how it behaves:
#   up      runs the command
#   down    "Connection refused" (exit 255)
#   locked  "Permission denied" when BatchMode=yes; otherwise asks for a password on the
#           terminal ("secret" unlocks the host: it's "up" from then on, the way a shared
#           ssh connection carries later commands)
root="${FAKE_SSH_ROOT:?FAKE_SSH_ROOT not set}"
batch=""
while [ $# -gt 0 ]; do
	case "$1" in
		-o) [ "$2" = BatchMode=yes ] && batch=1; shift 2 ;;
		-[pilFJSEcmbDLRW]) shift 2 ;;
		--) shift; break ;;
		-*) shift ;;
		*) break ;;
	esac
done
host="${1:?no host}"; shift
[ "${1:-}" = -- ] && shift
dir="$root/$host"
state="$(cat "$dir/state" 2>/dev/null || echo unknown)"
case "$state" in
	unknown)
		echo "ssh: Could not resolve hostname $host: nodename nor servname provided, or not known" >&2; exit 255 ;;
	down)
		echo "ssh: connect to host $host port 22: Connection refused" >&2; exit 255 ;;
	locked)
		if [ -n "$batch" ]; then echo "$host: Permission denied (publickey,password)." >&2; exit 255; fi
		printf '%s@%s password: ' "$USER" "$host" > /dev/tty
		read -r pw < /dev/tty; printf '\n' > /dev/tty
		[ "$pw" = secret ] || { echo "$host: Permission denied (publickey,password)." >&2; exit 255; }
		echo up > "$dir/state" ;;
esac
[ $# -gt 0 ] || exit 0
# The "remote" is this computer: give it its own HOME, so nothing run there (an installer)
# can reach your real config.
mkdir -p "$dir/tmp" "$dir/home"
exec env -u TMUX -u TMUX_PANE -u XDG_DATA_HOME -u XDG_CONFIG_HOME -u CLAUDE_CONFIG_DIR -u CODEX_HOME \
	-u AGENT_HOOK_HOME -u OPENCODE_CONFIG_DIR HOME="$dir/home" TMUX_TMPDIR="$dir/tmp" /bin/sh -c "$*"
