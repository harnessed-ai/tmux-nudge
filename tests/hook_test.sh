#!/usr/bin/env bash
# End-to-end test of scripts/agent-hook.sh and `nudge watch list` against an isolated
# tmux server (never touches your real one). Usage: tests/hook_test.sh
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HOOK="$ROOT/scripts/agent-hook.sh"
BIN="$ROOT/bin/nudge-watch"
SOCK="nudge-watch-test-$$"
TMP="$(mktemp -d)"
fail=0
# Sandbox: config edits (install/uninstall below) can only reach $TMP.
export HOME="$TMP/home" CLAUDE_CONFIG_DIR="$TMP/home/.claude" AGENT_HOOK_TOOLS=claude
export XDG_DATA_HOME="$HOME/.local/share" XDG_CONFIG_HOME="$HOME/.config" CODEX_HOME="$HOME/.codex"
unset AGENT_HOOK_HOME OPENCODE_CONFIG_DIR
mkdir -p "$CLAUDE_CONFIG_DIR"

t() { tmux -L "$SOCK" -f /dev/null "$@"; }
# The panes' shells save their history into $TMP/home as the server goes down: retry.
cleanup() {
	t kill-server 2>/dev/null || true; wait 2>/dev/null
	for _ in 1 2 3 4 5 6 7 8; do rm -rf "$TMP" 2>/dev/null && return; sleep 0.25; done
	rm -rf "$TMP"
}
trap cleanup EXIT

t new-session -d -s main -n api -x 120 -y 30
t new-window -d -t main -n web
PANE="$(t display-message -p -t main:api '#{pane_id}')"
SOCKET_PATH="$(t display-message -p '#{socket_path}')"
export TMUX="$SOCKET_PATH,0,0" TMUX_PANE="$PANE"

transcript="$TMP/t.jsonl"
printf '%s\n' '{"type":"user","message":"hi"}' \
	'{"type":"custom-title","customTitle":"old","sessionId":"s1"}' \
	'{"type":"custom-title","customTitle":"test","sessionId":"s1"}' > "$transcript"

hook() { # hook <event> <json>
	printf '%s' "$2" | bash "$HOOK" claude "$1"
}
opt() { t display-message -p -t "$PANE" "#{$1}"; }
expect() { # expect <option> <value> <label>
	local got; got="$(opt "$1")"
	if [ "$got" = "$2" ]; then echo "  ok   $3"; else echo "  FAIL $3: $1='$got' want '$2'"; fail=1; fi
}

echo "agent-hook.sh:"
hook SessionStart "{\"session_id\":\"s1\",\"transcript_path\":\"$transcript\"}"
expect @agent_tool claude "SessionStart sets tool"
expect @agent_state idle "SessionStart → idle"
expect @agent_name test "name = last /rename in transcript"
expect @agent_session_id "" "fresh session: no session id yet (nothing to resume)"

hook UserPromptSubmit "{\"session_id\":\"s1\",\"transcript_path\":\"$transcript\",\"prompt\":\"go\"}"
expect @agent_state working "UserPromptSubmit → working"
expect @agent_session_id s1 "first prompt records the session id"
since1="$(opt @agent_state_since)"

hook PreToolUse '{"tool_name":"Bash","tool_input":{"command":"npm test\nsecond line"}}'
expect @agent_activity "Bash: npm test" "PreToolUse activity (first line only)"
expect @agent_state_since "$since1" "same state keeps state_since"

hook PreToolUse '{"tool_name":"Edit","tool_input":{"file_path":"/a/b/foo.ts"}}'
expect @agent_activity "Edit: foo.ts" "file tools show the basename"

hook Notification '{"notification_type":"idle_prompt","message":"waiting"}'
expect @agent_state working "idle_prompt notification ignored"
hook Notification '{"notification_type":"permission_prompt","message":"Claude needs your permission to use Bash"}'
expect @agent_state blocked "permission_prompt → blocked"

hook PostToolUse '{"tool_name":"Bash","tool_input":{"command":"npm test"}}'
expect @agent_state working "PostToolUse (approved) → working"

hook Stop "{\"transcript_path\":\"$transcript\"}"
expect @agent_state done "Stop → done"
expect @agent_activity "" "Stop clears activity"

# event from the payload when no argv event is given
printf '%s' '{"hook_event_name":"UserPromptSubmit"}' | bash "$HOOK" claude
expect @agent_state working "event read from hook_event_name"

# never prints, never fails
out="$(printf 'not json' | bash "$HOOK" claude Stop; echo "rc=$?")"
[ "$out" = "rc=0" ] && echo "  ok   garbage payload: silent, exit 0" || { echo "  FAIL garbage payload: '$out'"; fail=1; }
out="$(TMUX= bash "$HOOK" claude Stop </dev/null; echo "rc=$?")"
[ "$out" = "rc=0" ] && echo "  ok   outside tmux: silent, exit 0" || { echo "  FAIL outside tmux: '$out'"; fail=1; }

echo "nudge watch list / status:"
"$ROOT/scripts/install-watch.sh" >/dev/null
hook Notification '{"notification_type":"permission_prompt"}'
WEB="$(t display-message -p -t main:web '#{pane_id}')"
t set-option -p -t "$WEB" @agent_state idle   # any process can join the contract
list="$("$BIN" list)"
echo "$list" | sed 's/^/    /'
grep -q "0:api  ●1" <<<"$list" && echo "  ok   window rollup shows blocked" || { echo "  FAIL window rollup"; fail=1; }
grep -q "● test  \[claude blocked" <<<"$list" && echo "  ok   pane shows /rename name + state" || { echo "  FAIL pane row"; fail=1; }
grep -q "○ .*  \[idle\]" <<<"$list" && echo "  ok   generic pane via tmux set -p" || { echo "  FAIL generic pane"; fail=1; }
status="$("$BIN" status --plain)"
[ "$status" = "●1 ○1" ] && echo "  ok   status = $status" || { echo "  FAIL status = '$status'"; fail=1; }

hook SessionEnd '{}'
expect @agent_state "" "SessionEnd clears state"
expect @agent_name "" "SessionEnd clears name"

# a resumed session has something to resume straight away
t set -p -t "$PANE" -u @agent_session_id
hook SessionStart '{"session_id":"s2","source":"resume"}'
expect @agent_session_id s2 "SessionStart with source=resume records the id"
hook SessionStart '{"session_id":"s3","source":"clear"}'
expect @agent_session_id s2 "after /clear the old id stays until the next prompt"

# Claude installed as a Node script: the process is "node /…/claude"
mkdir -p "$TMP/fake"
cp /bin/bash "$TMP/fake/node"; command -v codesign >/dev/null && codesign --force -s - "$TMP/fake/node" 2>/dev/null
printf '#!%s\necho $$ > "%s"\nprintf "{}" | TMUX="%s" TMUX_PANE="%s" bash "%s" claude UserPromptSubmit\n' \
	"$TMP/fake/node" "$TMP/node.pid" "$TMUX" "$PANE" "$HOOK" > "$TMP/fake/claude"
t set -p -t "$PANE" -u @agent_pid
# Started from the tmux server, so no unrelated `claude` (e.g. one running this test) is
# among the hook's ancestors: the only match can be the fake node process.
t run-shell "'$TMP/fake/node' '$TMP/fake/claude'"
np="$(opt @agent_pid)"
[ -n "$np" ] && [ "$np" = "$(cat "$TMP/node.pid" 2>/dev/null)" ] &&
	echo "  ok   a Node-script CLI (node …/claude) is recognised as the agent process" ||
	{ echo "  FAIL node-script claude not recognised (pid '$np')"; fail=1; }
t set -p -t "$PANE" @agent_state idle   # back to idle for the listener checks

echo "codex and opencode events:"
cx() { printf '%s' "$2" | bash "$HOOK" codex "$1"; }
t set-option -p -t "$PANE" @agent_state idle
cx UserPromptSubmit '{"hook_event_name":"UserPromptSubmit","session_id":"thr_1","turn_id":"t1","prompt":"go"}'
expect @agent_tool codex "Codex prompt → tool codex"
expect @agent_session_id thr_1 "Codex prompt records its session id"
cx PreToolUse '{"hook_event_name":"PreToolUse","tool_name":"shell","tool_input":{"command":["npm","test"]}}'
expect @agent_activity "shell: npm test" "Codex command given as a list → readable activity"
cx PermissionRequest '{"hook_event_name":"PermissionRequest","tool_name":"shell"}'
expect @agent_state blocked "Codex approval prompt → waiting"
out="$(cx Stop '{"hook_event_name":"Stop","stop_hook_active":false}')"
[ "$out" = "{}" ] && echo "  ok   Codex Stop prints the JSON Codex requires ({})" || { echo "  FAIL Codex Stop output: '$out'"; fail=1; }
expect @agent_state done "Codex turn end → done"
out="$(printf '{}' | bash "$HOOK" claude Stop)"
[ -z "$out" ] && echo "  ok   other tools' Stop prints nothing" || { echo "  FAIL claude Stop printed '$out'"; fail=1; }
printf '%s' '{"hook_event_name":"SessionTitle","session_id":"ses_1","session_title":"Fix the login race"}' | bash "$HOOK" opencode SessionTitle
expect @agent_name "Fix the login race" "OpenCode session title → name"
t set-option -p -t "$PANE" @agent_state idle

echo "codex via its shared server (app-server):"
mkdir -p "$TMP/fake" "$TMP/a" "$TMP/b"
cp /bin/sleep "$TMP/fake/codex-tui"; cp /bin/bash "$TMP/fake/codex-server"
if command -v codesign >/dev/null; then
	codesign --force -s - "$TMP/fake/codex-tui" "$TMP/fake/codex-server" 2>/dev/null
fi
mkdir -p "$TMP/fake/bin" "$TMP/fake/srv"; ln -sf "$TMP/fake/codex-tui" "$TMP/fake/bin/codex"; ln -sf "$TMP/fake/codex-server" "$TMP/fake/srv/codex"
CA="$(t new-window -d -P -F '#{pane_id}' -c "$TMP/a" "$TMP/fake/bin/codex 600")"   # Codex in folder a
STALE="$(t new-window -d -P -F '#{pane_id}')"                                    # the server's $TMUX_PANE
for i in $(seq 1 30); do pgrep -f "$TMP/fake/bin/codex 600" >/dev/null && break; sleep 0.1; done
srv() { # srv <event> <json>: fire the hook as Codex's shared server would
	printf '%s' "$2" > "$TMP/payload.json"
	TMUX_PANE="$STALE" "$TMP/fake/srv/codex" -c "bash '$HOOK' codex $1 < '$TMP/payload.json'" app-server
}
srv UserPromptSubmit "{\"session_id\":\"thr_d1\",\"cwd\":\"$TMP/a\"}"
got="$(t display -p -t "$CA" '#{@agent_tool} #{@agent_state} #{@agent_session_id}')"
[ "$got" = "codex working thr_d1" ] && echo "  ok   found the pane running Codex in the session's folder" || { echo "  FAIL right pane: '$got'"; fail=1; }
[ -z "$(t display -p -t "$STALE" '#{@agent_tool}')" ] && echo "  ok   the server's stale \$TMUX_PANE is left alone" || { echo "  FAIL wrote into the stale pane"; fail=1; }
[ "$(t display -p -t "$CA" '#{@agent_pid}')" = "$(pgrep -f "$TMP/fake/bin/codex 600" | head -1)" ] &&
	echo "  ok   the pane's own Codex process is recorded (not the server)" || { echo "  FAIL pid: $(t display -p -t "$CA" '#{@agent_pid}')"; fail=1; }
CB="$(t new-window -d -P -F '#{pane_id}' -c "$TMP/a" "$TMP/fake/bin/codex 601")"   # a second Codex, same folder
sleep 0.5
srv PermissionRequest "{\"session_id\":\"thr_d1\",\"cwd\":\"$TMP/a\"}"
[ "$(t display -p -t "$CA" '#{@agent_state}')" = blocked ] && echo "  ok   a known session goes to its pane even with two Codex in the folder" ||
	{ echo "  FAIL known session: $(t display -p -t "$CA" '#{@agent_state}')"; fail=1; }
srv UserPromptSubmit "{\"session_id\":\"thr_new\",\"cwd\":\"$TMP/a\"}"
[ -z "$(t display -p -t "$CB" '#{@agent_tool}')" ] && [ "$(t display -p -t "$CA" '#{@agent_session_id}')" = thr_d1 ] &&
	echo "  ok   a new session with two Codex in one folder: nothing written (no guessing)" || { echo "  FAIL guessed a pane"; fail=1; }
out="$(printf '{}' | TMUX_PANE="$STALE" "$TMP/fake/srv/codex" -c "bash '$HOOK' codex Stop" app-server)"
[ "$out" = "{}" ] && echo "  ok   Stop still prints {} when run by the server" || { echo "  FAIL Stop output '$out'"; fail=1; }
t kill-window -t "$CA"; t kill-window -t "$CB"; t kill-window -t "$STALE"

echo "claude parked in its background host (no \$TMUX_PANE):"
t new-window -d -t main -n parked
PP="$(t display-message -p -t main:parked '#{pane_id}')"
FRONT="$(t display-message -p -t "$PP" '#{pane_pid}')"      # the front-end: alive, in the pane
SESS="$CLAUDE_CONFIG_DIR/sessions"; mkdir -p "$SESS"
printf '{"pid":%s,"sessionId":"old","tmux":"main:@9.%s","parkedJobId":"job1","status":"busy"}' "$FRONT" "$PP" > "$SESS/$FRONT.json"
cat > "$TMP/host.sh" <<'EOF'
echo $$ > "$1"; while [ ! -f "$2" ]; do sleep 0.05; done
printf '%s' "$3" | env -u TMUX_PANE bash "$HOOK" claude "$4"
EOF
# parked_hook <write-bg-file:yes|no> <event> <json>: fire the hook from a fake background
# host (a process named claude); with "yes" its pid is recorded as job1's session.
parked_hook() {
	rm -f "$TMP/host.pid" "$TMP/host.go"
	( exec -a claude bash "$TMP/host.sh" "$TMP/host.pid" "$TMP/host.go" "$3" "$2" ) &
	local hp=$!; while [ ! -s "$TMP/host.pid" ]; do sleep 0.05; done
	[ "$1" = yes ] && printf '{"pid":%s,"sessionId":"bg1","jobId":"job1","kind":"bg"}' "$(cat "$TMP/host.pid")" > "$SESS/bg.json"
	touch "$TMP/host.go"; wait "$hp" 2>/dev/null || true
}
popt() { t display-message -p -t "$PP" "#{$1}"; }
export HOOK
CLAUDE_JOB_DIR="$TMP/jobs/job1" parked_hook yes UserPromptSubmit '{"session_id":"bg1","prompt":"go"}'
[ "$(popt @agent_state)" = working ] && echo "  ok   hook from the background host reaches the front-end's pane" ||
	{ echo "  FAIL parked: state '$(popt @agent_state)'"; fail=1; }
[ "$(popt @agent_pid)" = "$FRONT" ] && echo "  ok   @agent_pid is the front-end in the pane" || { echo "  FAIL pid '$(popt @agent_pid)' want $FRONT"; fail=1; }
[ "$(popt @agent_session_id)" = bg1 ] && echo "  ok   records the background session's id (what is live)" || { echo "  FAIL sid '$(popt @agent_session_id)'"; fail=1; }
CLAUDE_JOB_DIR="" parked_hook yes PreToolUse '{"session_id":"bg1","tool_name":"Bash","tool_input":{"command":"make"}}'
[ "$(popt @agent_activity)" = "Bash: make" ] && echo "  ok   no \$CLAUDE_JOB_DIR: job found from the session id" || { echo "  FAIL by session id: '$(popt @agent_activity)'"; fail=1; }
CLAUDE_JOB_DIR="$TMP/jobs/job1" parked_hook no PreToolUse '{"session_id":"x","tool_name":"Bash","tool_input":{"command":"one-shot"}}'
[ "$(popt @agent_activity)" = "Bash: make" ] && echo "  ok   a one-shot claude inside the job can't take over the pane" || { echo "  FAIL one-shot wrote: '$(popt @agent_activity)'"; fail=1; }
rm -f "$SESS/$FRONT.json"
CLAUDE_JOB_DIR="$TMP/jobs/job1" parked_hook yes Stop '{"session_id":"bg1"}'
[ "$(popt @agent_state)" = working ] && echo "  ok   no front-end on record → nothing written" || { echo "  FAIL wrote without front-end: '$(popt @agent_state)'"; fail=1; }
printf '{"pid":999999,"sessionId":"old","tmux":"main:@9.%s","parkedJobId":"job1"}' "$PP" > "$SESS/999999.json"
CLAUDE_JOB_DIR="$TMP/jobs/job1" parked_hook yes Stop '{"session_id":"bg1"}'
[ "$(popt @agent_state)" = working ] && echo "  ok   front-end process gone → nothing written" || { echo "  FAIL wrote for a dead front-end"; fail=1; }
rm -rf "$SESS"

echo "listeners and --seen:"
notified="$TMP/notified"
: > "$notified"
t set-option -g @agent-on-change-test "echo >> $notified"
lines() { sleep 0.4; wc -l < "$notified" | tr -d ' '; }
hook UserPromptSubmit '{}'
[ "$(lines)" = 1 ] && grep -qx "$PANE" "$notified" && echo "  ok   state change notifies listener with the pane id" ||
	{ echo "  FAIL listener not notified: $(cat "$notified")"; fail=1; }
hook PreToolUse '{"tool_name":"Read","tool_input":{"file_path":"/x/y"}}'
[ "$(lines)" = 1 ] && echo "  ok   no notification without a state change" || { echo "  FAIL spurious notification"; fail=1; }
bash "$HOOK" --seen "$PANE"
expect @agent_state working "--seen leaves a non-done pane alone"
hook Stop '{}'
before="$(lines)"
bash "$HOOK" --seen "$PANE"
expect @agent_state idle "--seen turns done into idle"
[ "$(lines)" = $((before + 1)) ] && echo "  ok   --seen notifies listeners" || { echo "  FAIL --seen did not notify"; fail=1; }
t set-option -gu @agent-on-change-test

echo "install / uninstall (sandboxed HOME, fake codex and opencode):"
case "$CLAUDE_CONFIG_DIR/$XDG_DATA_HOME/$CODEX_HOME/" in "$TMP"/*) ;; *) echo "refusing: not sandboxed"; exit 1 ;; esac
SH="$XDG_DATA_HOME/harnessed-ai/agent-hook.sh"
cfg="$CLAUDE_CONFIG_DIR/settings.json"; cxf="$CODEX_HOME/hooks.json"
ocf="$XDG_CONFIG_HOME/opencode/plugins/harnessed-ai-agent-hook.js"
mkdir -p "$TMP/fakebin"
for c in codex opencode; do printf '#!/bin/sh\nexit 0\n' > "$TMP/fakebin/$c"; chmod +x "$TMP/fakebin/$c"; done
inst()   { PATH="$TMP/fakebin:$PATH" AGENT_HOOK_TOOLS="claude codex opencode" bash "$ROOT/scripts/install-hooks.sh" >/dev/null; }
uninst() { PATH="$TMP/fakebin:$PATH" env -u AGENT_HOOK_TOOLS bash "$ROOT/scripts/uninstall-hooks.sh" "$@" >/dev/null; }
paths()  { jq -r '[.. | objects | .command? // empty | strings | select(contains("agent-hook.sh")) | sub("^bash \"(?<p>[^\"]*)\".*"; "\(.p)")] | unique | join(",")' "$1"; }
count()  { jq "[.. | objects | .command? // empty | strings | select(contains(\"$2\"))] | length" "$1"; }
ver()    { sed -n '2s/^# agent-hook-version: *//p' "$1"; }
# an older version registered the hook from a plugin's own folder
echo '{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"my-own-hook"}]},{"hooks":[{"type":"command","command":"bash \"/old/plugin/scripts/agent-hook.sh\" claude Stop"}]}]}}' > "$cfg"
inst
[ -x "$SH" ] && [ "$(ver "$SH")" = "$(ver "$HOOK")" ] && echo "  ok   shared copy installed at the fixed path ($(ver "$SH"))" || { echo "  FAIL shared copy missing"; fail=1; }
[ "$(paths "$cfg")" = "$SH" ] && [ "$(count "$cfg" agent-hook.sh)" = 9 ] && echo "  ok   Claude: 9 events, all at the fixed path (old plugin path replaced)" ||
	{ echo "  FAIL claude registrations: $(paths "$cfg") ($(count "$cfg" agent-hook.sh))"; fail=1; }
[ "$(count "$cfg" my-own-hook)" = 1 ] && echo "  ok   your own hooks kept" || { echo "  FAIL user hook lost"; fail=1; }
[ "$(paths "$cxf")" = "$SH" ] && [ "$(count "$cxf" "codex")" = 7 ] && echo "  ok   Codex: 7 events in hooks.json, at the fixed path" ||
	{ echo "  FAIL codex registrations: $(paths "$cxf") ($(count "$cxf" codex))"; fail=1; }
jq -e '.hooks.StopFailure' "$cfg" >/dev/null && ! jq -e '.hooks.StopFailure' "$cxf" >/dev/null && echo "  ok   failed turns are registered for Claude (Codex has no such event)" ||
	{ echo "  FAIL StopFailure registration"; fail=1; }
grep -qF "$SH" "$ocf" && ! grep -q __AGENT_HOOK__ "$ocf" && echo "  ok   OpenCode plugin installed, pointing at the fixed path" ||
	{ echo "  FAIL opencode plugin"; fail=1; }
mv "$cfg" "$TMP/dotfiles.json"; ln -s "$TMP/dotfiles.json" "$cfg"; chmod 640 "$TMP/dotfiles.json"
jq 'del(.hooks.Stop)' "$cfg" > "$TMP/e"; cat "$TMP/e" > "$cfg"; inst
[ -L "$cfg" ] && [ "$(count "$cfg" agent-hook.sh)" = 9 ] && [ "$(ls -lL "$cfg" | cut -c1-10)" = -rw-r----- ] &&
	echo "  ok   a symlinked config stays a symlink, with its mode" || { echo "  FAIL symlinked config: $(ls -l "$cfg")"; fail=1; }
rm "$cfg"; mv "$TMP/dotfiles.json" "$cfg"
printf '%s' '{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"my-own-hook"}]}]}}' > "$cfg"; inst
cp "$cfg" "$TMP/c1"; cp "$cxf" "$TMP/x1"; cp "$ocf" "$TMP/o1"
inst
cmp -s "$cfg" "$TMP/c1" && cmp -s "$cxf" "$TMP/x1" && cmp -s "$ocf" "$TMP/o1" &&
	echo "  ok   re-install changes nothing (no reorder, no backup)" || { echo "  FAIL re-install rewrote a config"; fail=1; }
sed -i.bak '2s/.*/# agent-hook-version: 99/' "$SH"; inst
[ "$(ver "$SH")" = 99 ] && cmp -s "$cxf" "$TMP/x1" && echo "  ok   a newer shared copy is never downgraded, configs unchanged" ||
	{ echo "  FAIL newer copy replaced"; fail=1; }
sed -i.bak '2s/.*/# agent-hook-version: 1/' "$SH"; inst
[ "$(ver "$SH")" = "$(ver "$HOOK")" ] && cmp -s "$cxf" "$TMP/x1" && echo "  ok   an older shared copy is upgraded in place, configs unchanged (no Codex re-approval)" ||
	{ echo "  FAIL older copy not upgraded"; fail=1; }
t set-option -g @agent-hook-provider-other x
uninst --provider test
[ -x "$SH" ] && [ "$(count "$cfg" agent-hook.sh)" = 9 ] && [ -f "$ocf" ] && echo "  ok   another plugin still uses it: uninstall leaves everything in place" ||
	{ echo "  FAIL removed while still in use"; fail=1; }
t set-option -gu @agent-hook-provider-other
uninst --provider test
[ "$(count "$cfg" agent-hook.sh)" = 0 ] && [ "$(count "$cxf" agent-hook.sh)" = 0 ] && [ ! -e "$ocf" ] && [ ! -e "$SH" ] &&
	echo "  ok   last plugin out: unregistered everywhere, shared copy removed" || { echo "  FAIL leftovers after last uninstall"; fail=1; }
[ "$(count "$cfg" my-own-hook)" = 1 ] && echo "  ok   your own hooks still there" || { echo "  FAIL user hook lost"; fail=1; }

[ "$fail" = 0 ] && echo "PASS" || { echo "FAILED"; exit 1; }
