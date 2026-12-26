#!/usr/bin/env bash
# The overview popup's wiring (scripts/watch.sh, install-watch.sh, nudge.tmux): key, hooks,
# options, a machine that can't get the binary, and uninstall. Works on a scratch copy of
# the plugin with a scratch HOME and an isolated tmux server. Usage: tests/watch_test.sh
set -uo pipefail
SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SOCK="nudge-wiring-test-$$"
TMP="$(mktemp -d)"
fail=0
unset AGENT_HOOK_HOME OPENCODE_CONFIG_DIR NUDGE_SOCKET TMUX TMUX_PANE
GOCACHE="$(go env GOCACHE 2>/dev/null)"; GOMODCACHE="$(go env GOMODCACHE 2>/dev/null)"; export GOCACHE GOMODCACHE
export HOME="$TMP/home" CLAUDE_CONFIG_DIR="$TMP/home/.claude" AGENT_HOOK_TOOLS=claude
export XDG_DATA_HOME="$HOME/.local/share" XDG_CONFIG_HOME="$HOME/.config" CODEX_HOME="$HOME/.codex"
mkdir -p "$CLAUDE_CONFIG_DIR" "$TMP/plugin" "$TMP/broken"
echo '{}' > "$CLAUDE_CONFIG_DIR/settings.json"
(cd "$SRC" && tar -cf - bin/nudge scripts shell nudge.tmux cmd internal go.mod go.sum VERSION) | tar -xf - -C "$TMP/plugin"
P="$TMP/plugin"; NUDGE="$P/bin/nudge"; BIN="$P/bin/nudge-watch"
for c in go curl; do printf '#!/bin/sh\nexit 1\n' > "$TMP/broken/$c"; chmod +x "$TMP/broken/$c"; done

t() { command tmux -L "$SOCK" -f /dev/null "$@"; }
cleanup() {
	t kill-server 2>/dev/null; sleep 0.3
	rm -rf "$TMP" 2>/dev/null || { sleep 1; rm -rf "$TMP"; }
}
trap cleanup EXIT
check() { if eval "$2"; then echo "  ok   $1"; else echo "  FAIL $1"; fail=1; fi; }
start() { # start [PATH prefix]: a fresh server
	unset TMUX; t kill-server 2>/dev/null; sleep 0.3
	PATH="${1:+$1:}$PATH" t new-session -d -s main -x 100 -y 30
	TMUX="$(t display-message -p '#{socket_path}'),0,0"; export TMUX
}
key() { t list-keys -T prefix | grep -E "^bind-key +(-r +)?-T prefix +$1 "; }
hooks() { t show-hooks -g; t show-hooks -gw; }
wait_for() { for _ in $(seq 1 300); do eval "$1" && return 0; sleep 0.2; done; return 1; }

echo "no Go and no download:"
start "$TMP/broken"
PATH="$TMP/broken:$PATH" "$P/nudge.tmux"; rc=$?
check "the plugin still loads" "[ $rc = 0 ]"
wait_for "ls '$P'/.nudge-installed* >/dev/null 2>&1"
check "… and wires the agent hook" "grep -q agent-hook.sh '$CLAUDE_CONFIG_DIR/settings.json'"
PANE="$(t display-message -p '#{pane_id}')"
t set -p -t "$PANE" @agent_tool claude \; set -p -t "$PANE" @agent_state blocked
"$NUDGE" sync -t "$PANE"
check "… and alerts work" "[ \"\$(t display-message -p -t $PANE '#{@nudge_state}')\" = needs-input ]"
out="$(PATH="$TMP/broken:$PATH" "$NUDGE" watch list 2>&1)"; rc=$?
check "nudge watch explains what's missing and fails" "[ $rc != 0 ] && grep -q 'needs Go' <<<\"\$out\""
out="$("$NUDGE" watch status 2>&1; "$NUDGE" watch seen 2>&1)"
check "what tmux runs itself (status, seen) stays silent" "[ -z \"\$out\" ]"

echo "loaded from tmux.conf as tmux starts (no session yet):"
unset TMUX; t kill-server 2>/dev/null; sleep 0.3
echo "run-shell '$P/nudge.tmux; echo \$? > $TMP/rc'" > "$TMP/tmux.conf"
command tmux -L "$SOCK" -f "$TMP/tmux.conf" new-session -d -s main; sleep 1
check "set up completely" "[ \"\$(cat '$TMP/rc')\" = 0 ] && grep -q \"nudge' next\" <<<\"\$(key g)\" && grep -q \"nudge' watch\" <<<\"\$(key a)\""

echo "defaults:"
start
"$P/nudge.tmux"
check "prefix + a opens the popup" "grep -q \"nudge' watch\" <<<\"\$(key a)\""
check "prefix + g still jumps" "grep -q \"nudge' next\" <<<\"\$(key g)\""
check "seen hooks set" "[ \"\$(hooks | grep -c '\[4242\]')\" = 5 ]"
check "one user of the shared agent hook: nudge" "[ \"\$(t show -g | grep -c '^@agent-hook-provider-')\" = 1 ]"
if command -v go >/dev/null; then
	check "the binary is built in the background" "wait_for \"[ -x '$BIN' ]\""
	check "… and nudge watch runs it" "\"$NUDGE\" watch list | grep -q main"
	check "no temporary files left in bin/" "[ \"\$(ls '$P/bin' | sort | tr '\n' ' ')\" = 'nudge nudge-watch ' ]"
	before="$(stat -f %i "$BIN" 2>/dev/null || stat -c %i "$BIN")"
	"$P/scripts/install-watch.sh"
	check "an up-to-date binary isn't rebuilt" "[ \"$before\" = \"\$(stat -f %i '$BIN' 2>/dev/null || stat -c %i '$BIN')\" ]"
fi
"$P/nudge.tmux"
check "reloading doesn't stack hooks" "[ \"\$(hooks | grep -c '\[4242\]')\" = 5 ]"

echo "the shared agent hook stays current:"
SH="$XDG_DATA_HOME/harnessed-ai/agent-hook.sh"
want="$(sed -n 2p "$P/scripts/agent-hook.sh")"
sed -i.bak '2s/.*/# agent-hook-version: 1/' "$SH"; "$P/nudge.tmux"
check "an older copy is upgraded on load" "wait_for \"[ \\\"\\\$(sed -n 2p '$SH')\\\" = '$want' ]\""

echo "release download:"
os="$(uname -s | tr '[:upper:]' '[:lower:]')"; arch="$(uname -m)"
case "$arch" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
F="nudge-watch_${os}_${arch}.tar.gz"; mkdir -p "$TMP/rel" "$TMP/dl"
printf '#!/bin/sh\necho fake\n' > "$TMP/rel/nudge-watch"; tar -czf "$TMP/rel/$F" -C "$TMP/rel" nudge-watch
sum() { if command -v shasum >/dev/null; then shasum -a 256 "$1"; else sha256sum "$1"; fi | awk '{print $1}'; }
echo "$(sum "$TMP/rel/$F")  $F" > "$TMP/rel/SHA256SUMS"
cp "$TMP/broken/go" "$TMP/dl/go"
printf '#!/bin/sh\necho "$2" >> "%s/urls"\ncp "%s/rel/${2##*/}" "$4"\n' "$TMP" "$TMP" > "$TMP/dl/curl"; chmod +x "$TMP/dl/curl"
PATH="$TMP/dl:$PATH" "$P/scripts/install-watch.sh" --force >/dev/null 2>&1
check "a download that matches its checksum is installed" "[ \"\$('$BIN')\" = fake ]"
check "… from the release for this version" "grep -q \"/download/v\$(cat '$P/VERSION')/$F\" '$TMP/urls'"
echo tampered >> "$TMP/rel/$F"; rm -f "$BIN"
out="$(PATH="$TMP/dl:$PATH" "$P/scripts/install-watch.sh" --force 2>&1)"
check "one that doesn't match is refused" "[ ! -e '$BIN' ] && grep -q checksum <<<\"\$out\""
: > "$TMP/urls"; t set -g @nudge-auto-install off
t set-environment -g PATH "$TMP/dl:$PATH"; "$P/nudge.tmux"; sleep 1.5
check "@nudge-auto-install off: nothing is downloaded on load" "[ ! -s '$TMP/urls' ] && [ ! -e '$BIN' ]"
t set -gu @nudge-auto-install; t set-environment -g PATH "$PATH"

echo "keys and options:"
t set -g @nudge-watch-key o; "$P/scripts/watch.sh" init
check "@nudge-watch-key moves it" "grep -q watch <<<\"\$(key o)\" && [ -z \"\$(key a)\" ]"
t set -gu @nudge-watch-key; "$P/scripts/watch.sh" uninstall
"$NUDGE" uninstall >/dev/null; t bind-key g display-message mine; "$NUDGE" init
check "your own prefix + g is left alone" "grep -q mine <<<\"\$(key g)\""
"$NUDGE" uninstall >/dev/null
check "… and by uninstall too" "grep -q mine <<<\"\$(key g)\""
t set -g @nudge-jump-key g; "$NUDGE" init
check "… unless you ask for that key" "grep -q \"nudge' next\" <<<\"\$(key g)\""
t set -gu @nudge-jump-key
t bind-key a send-prefix; "$P/scripts/watch.sh" init
check "your own prefix + a is left alone" "grep -q send-prefix <<<\"\$(key a)\""
"$P/scripts/watch.sh" uninstall
check "… and by uninstall too" "grep -q send-prefix <<<\"\$(key a)\""
t set -g @nudge-watch-key a; "$P/scripts/watch.sh" init
check "… unless you ask for that key" "grep -q watch <<<\"\$(key a)\""
t set -g @nudge-watch off; "$P/scripts/watch.sh" init
check "@nudge-watch off: no key, no hooks" "[ -z \"\$(key a)\" ] && ! hooks | grep -q '\[4242\]'"
t set -gu @nudge-watch \; set -gu @nudge-watch-key

echo "your border format:"
t set -g pane-border-format "first"; "$NUDGE" init; "$NUDGE" init
t set -g pane-border-format "second"; "$NUDGE" init
check "changing it later is picked up" "[ \"\$(t show -gv @nudge_saved_pbf)\" = second ]"

echo "uninstall:"
rm -f "$P"/.nudge-installed*
printf 'alias a=b\n' > "$HOME/dot-zshrc"; ln -s "$HOME/dot-zshrc" "$HOME/.zshrc"
printf 'x=1\n\n# tmux-nudge: nudge a pane when a long command finishes while you'"'"'re away\nsource /old/place/shell/nudge.sh\ny=2\n' > "$HOME/.bashrc"
"$NUDGE" install >/dev/null 2>&1; "$NUDGE" install >/dev/null 2>&1
check "install adds one shell line, through a symlink" "[ -L '$HOME/.zshrc' ] && [ \"\$(grep -c 'source .*nudge.sh' '$HOME/dot-zshrc')\" = 1 ]"
check "… and repairs an old path in place" "! grep -q /old/place '$HOME/.bashrc' && [ \"\$(grep -c 'source .*nudge.sh' '$HOME/.bashrc')\" = 1 ]"
check "the line is harmless once the folder is gone" "sed 's#$P#/gone#g' '$HOME/.bashrc' | bash -e"
"$P/scripts/watch.sh" init
"$NUDGE" uninstall >/dev/null
check "the shell line is gone, yours are kept" "! grep -q nudge '$HOME/.zshrc' '$HOME/.bashrc' && grep -q 'alias a=b' '$HOME/.zshrc' && grep -q y=2 '$HOME/.bashrc' && [ -L '$HOME/.zshrc' ]"
t set -p -t "$(t display-message -p '#{pane_id}')" -u @nudge_state
"$NUDGE" shell-done -t "$(t new-window -d -P -F '#{pane_id}')" -s done -n late; sleep 0.3
check "a shell still open from before doesn't bring it back" "[ -z \"\$(t show -gqv @nudge_daemon_pid)\" ]"
check "keys gone" "[ -z \"\$(key a)\$(key g)\" ]"
check "hooks gone" "! hooks | grep -qE '\[424[23]\]'"
check "status option gone" "[ -z \"\$(t show -gqv @nudge-watch-status)\" ]"
check "agent hook unregistered" "! grep -q agent-hook.sh '$CLAUDE_CONFIG_DIR/settings.json'"

[ "$fail" = 0 ] && echo "PASS" || { echo "FAILED"; exit 1; }
