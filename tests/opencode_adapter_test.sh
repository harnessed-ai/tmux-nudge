#!/usr/bin/env bash
# The OpenCode adapter (scripts/agent-hook-opencode.js), driven by Node with the event
# shapes of OpenCode's plugin API, calling the real agent-hook.sh against an isolated tmux
# server. Checks that each OpenCode event becomes the right shared state.
# Usage: tests/opencode_adapter_test.sh   (needs node)
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SOCK="nudge-oc-$$"
TMP="$(mktemp -d)"
fail=0
t() { command tmux -L "$SOCK" -f /dev/null "$@"; }
NODE_PID=""
cleanup() {
	exec 3>&- 4<&- 2>/dev/null || true
	[ -n "$NODE_PID" ] && kill "$NODE_PID" 2>/dev/null || true
	t kill-server 2>/dev/null || true
	rm -rf "$TMP"
}
trap cleanup EXIT
command -v node >/dev/null || { echo "SKIP: node not found"; exit 0; }

t new-session -d -s main -x 100 -y 20
PANE="$(t display-message -p -t main '#{pane_id}')"
SOCKET="$(t display-message -p '#{socket_path}')"
sed "s#__AGENT_HOOK__#$ROOT/scripts/agent-hook.sh#" "$ROOT/scripts/agent-hook-opencode.js" > "$TMP/plugin.mjs"

# A driver that loads the plugin like OpenCode does and replays events, one step per line
# of stdin, so the shell can check the pane's state between steps.
cat > "$TMP/drive.mjs" <<'JS'
import { createInterface } from "node:readline";
const { HarnessedAiAgentHook } = await import(process.argv[2]);
const client = { session: { get: async ({ path }) => ({ data: { parentID: path.id === "ses_child" ? "ses_main" : undefined } }) } };
const h = await HarnessedAiAgentHook({ client, directory: "/work" });
const steps = {
  created:  () => h.event({ event: { type: "session.created", properties: { info: { id: "ses_main", title: "New session - 2026-11-14T10:00:00" } } } }),
  prompt:   () => h["chat.message"]({ sessionID: "ses_main", messageID: "msg_1" }, { message: { id: "msg_1" }, parts: [] }),
  promptdup:() => h.event({ event: { type: "message.updated", properties: { info: { id: "msg_1", role: "user", sessionID: "ses_main" } } } }),
  tool:     () => h["tool.execute.before"]({ tool: "bash", sessionID: "ses_main", callID: "c1" }, { args: { command: "npm test" } }),
  ask:      () => h.event({ event: { type: "permission.asked", properties: { id: "p1", sessionID: "ses_main", type: "bash", title: "npm test" } } }),
  replied:  () => h.event({ event: { type: "permission.replied", properties: { sessionID: "ses_main", permissionID: "p1", response: "once" } } }),
  after:    () => h["tool.execute.after"]({ tool: "bash", sessionID: "ses_main", callID: "c1", args: {} }, { title: "", output: "", metadata: {} }),
  titled:   () => h.event({ event: { type: "session.updated", properties: { info: { id: "ses_main", title: "Fix the flaky login test" } } } }),
  idle:     () => h.event({ event: { type: "session.idle", properties: { sessionID: "ses_main" } } }),
  child:    () => h["chat.message"]({ sessionID: "ses_child", messageID: "msg_c" }, { message: { id: "msg_c" }, parts: [] }),
  error:    () => h.event({ event: { type: "session.error", properties: { sessionID: "ses_main" } } }),
};
for await (const line of createInterface({ input: process.stdin })) {
  await steps[line.trim()]?.();
  console.log("ok");
}
process.exit(0); // stdin closed: done, whatever handles the plugin left open
JS

mkfifo "$TMP/in" "$TMP/out"
# The driver's stderr goes to a file: an inherited stderr would keep a caller's pipe open.
TMUX="$SOCKET,0,0" TMUX_PANE="$PANE" node "$TMP/drive.mjs" "$TMP/plugin.mjs" < "$TMP/in" > "$TMP/out" 2> "$TMP/node.err" &
NODE_PID=$!
exec 3>"$TMP/in" 4<"$TMP/out"
step() { echo "$1" >&3; read -r _ <&4; sleep 0.6; }   # hooks run detached: give them a moment
opt() { t display-message -p -t "$PANE" "#{$1}"; }
expect() {
	local got; got="$(opt "$1")"
	if [ "$got" = "$2" ]; then echo "  ok   $3"; else echo "  FAIL $3: $1='$got' want '$2'"; fail=1; fi
}

echo "OpenCode adapter → shared agent state:"
step created
expect @agent_tool opencode "session.created → an opencode agent"
expect @agent_state idle "  ... idle"
expect @agent_name "" "  ... placeholder title 'New session - …' not used as a name"
step idle
expect @agent_state idle "session.idle without a turn: not 'done'"
step prompt
expect @agent_state working "your prompt (chat.message) → busy"
expect @agent_session_id ses_main "  ... session id recorded"
step promptdup
expect @agent_state working "same prompt seen again (message.updated): no change"
step tool
expect @agent_activity "bash: npm test" "tool.execute.before → activity"
step ask
expect @agent_state blocked "permission.asked → waiting"
step replied
expect @agent_state working "permission.replied → busy again"
step after
step titled
expect @agent_name "Fix the flaky login test" "session.updated title → name"
step idle
expect @agent_state done "session.idle after a turn → done"
step child
expect @agent_state done "a subagent's prompt doesn't touch the pane"
step prompt; step error
expect @agent_state error "session.error → error"

[ "$fail" = 0 ] && echo "PASS" || { echo "FAILED"; exit 1; }
