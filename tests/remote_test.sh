#!/usr/bin/env bash
# End-to-end test of other machines (@nudge-watch-machines) with a fake ssh (tests/fake-ssh.sh):
# each "host" is an isolated tmux server with its own HOME, so nothing here reaches your
# real tmux or config. Usage: tests/remote_test.sh
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="$ROOT/bin/nudge-watch"
SOCK="nudge-watch-remote-test-$$"
TMP="$(mktemp -d)"
fail=0
export FAKE_SSH_ROOT="$TMP/hosts" NUDGE_WATCH_SSH="$ROOT/tests/fake-ssh.sh"
export HOME="$TMP/home"; mkdir -p "$HOME"
t() { tmux -L "$SOCK" -f /dev/null "$@"; }
host() { local h="$1"; shift; env -u TMUX TMUX_TMPDIR="$FAKE_SSH_ROOT/$h/tmp" tmux -f /dev/null "$@"; }
cleanup() {
	t kill-server 2>/dev/null || true
	for h in mini fresh; do host "$h" kill-server 2>/dev/null || true; done
	rm -rf "$TMP" 2>/dev/null || { sleep 0.5; rm -rf "$TMP"; }
}
trap cleanup EXIT
ok() { echo "  ok   $1"; }
bad() { echo "  FAIL $1"; fail=1; }

[ -x "$BIN" ] || (cd "$ROOT" && go build -o "$BIN" ./cmd/nudge-watch)
for h in mini nas gone fresh; do mkdir -p "$FAKE_SSH_ROOT/$h/tmp"; done
echo up > "$FAKE_SSH_ROOT/mini/state"; echo locked > "$FAKE_SSH_ROOT/nas/state"
echo down > "$FAKE_SSH_ROOT/gone/state"; echo up > "$FAKE_SSH_ROOT/fresh/state"

P="$(host mini new-session -d -P -F '#{pane_id}' -s build -n api -x 80 -y 20)"
host mini set -p -t "$P" @agent_tool claude \; set -p -t "$P" @agent_name deploy-fix \; \
	set -p -t "$P" @agent_state blocked \; set -p -t "$P" @agent_activity "Bash: make deploy"
t new-session -d -s main -x 80 -y 20
t set -g @nudge-watch-machines "mini nas gone ghost=nowhere" \; set -g @nudge-watch-claude-sessions off
export TMUX="$(t display-message -p '#{socket_path}'),0,0"

echo "list (one-shot, every machine):"
list="$("$BIN" list)"
echo "$list" | sed 's/^/    /'
echo "$list" | grep -q '^mini$' && echo "$list" | grep -q "● deploy-fix  \[claude blocked" &&
	ok "a remote machine's agents are listed under it" || bad "mini not listed"
echo "$list" | grep -q '^nas  (login needed)$' && ok "a host that wants a login says so" || bad "nas"
echo "$list" | grep -q '^gone  (connection refused)$' && ok "a host that's down says so" || bad "gone"
echo "$list" | grep -q '^ghost  (unknown host)$' && ok "an unknown host says so" || bad "ghost"
[ "$("$BIN" status --plain)" = "" ] && ok "status stays local (no ssh in the status line)" || bad "status reached remotes"

echo "machine list:"
ml="$("$BIN" machine list)"
echo "$ml" | sed 's/^/    /'
echo "$ml" | grep -q '^mini .*ok · 1 sessions · 1 agents$' && ok "machine list: mini answers" || bad "machine list mini"
echo "$ml" | grep -q '^nas .*login needed (run: ssh nas)$' && ok "machine list: says how to log in" || bad "machine list nas"

echo "machine add (sandboxed HOME on the fake host):"
out="$("$BIN" machine add fresh 2>&1)" || { echo "$out"; bad "machine add failed"; }
H="$FAKE_SSH_ROOT/fresh/home/.local/share/harnessed-ai/agent-hook.sh"
[ -x "$H" ] && [ "$(sed -n 2p "$H")" = "$(sed -n 2p "$ROOT/scripts/agent-hook.sh")" ] &&
	ok "the shared agent hook is installed there" || bad "hook not installed: $out"
case " $(t show -gv @nudge-watch-machines) " in *" fresh "*) ok "and the host is added to @nudge-watch-machines" ;; *) bad "not added" ;; esac
"$BIN" machine add fresh >/dev/null 2>&1
[ "$(t show -gv @nudge-watch-machines | tr ' ' '\n' | grep -c '^fresh$')" = 1 ] && ok "adding it twice lists it once" || bad "added twice"
echo locked > "$FAKE_SSH_ROOT/gone/state"; echo down > "$FAKE_SSH_ROOT/gone/state"
"$BIN" machine add gone >/dev/null 2>&1 && bad "machine add on a host that's down should fail" || ok "machine add on a host that's down fails"

echo "no tmux server on the host:"
host fresh kill-server 2>/dev/null || true
echo "$("$BIN" list)" | grep -q '^fresh$' && ok "reachable with no tmux server: listed, empty, no error" || bad "fresh without a server"

[ "$fail" = 0 ] && echo "PASS" || { echo "FAILED"; exit 1; }
