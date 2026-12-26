#!/usr/bin/env bash
# Mac alerts (scripts/alert.sh) with fake osascript, afplay and terminal-notifier that log
# their arguments, on an isolated tmux server with a real client that gains and loses focus.
# Nothing is shown or played. Usage: tests/alert_test.sh   (macOS)
set -uo pipefail
[ "$(uname -s)" = Darwin ] || { echo "SKIP: macOS only"; exit 0; }
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
NUDGE="$ROOT/bin/nudge"
SOCK="nudge-alert-test-$$"
TMP="$(mktemp -d)"
LOG="$TMP/log"; : > "$LOG"
fail=0
export HOME="$TMP/home"; mkdir -p "$HOME" "$TMP/bin" "$TMP/tn"
unset NUDGE_SOCKET TMUX TMUX_PANE
export ALERT_LOG="$LOG"
fake() { printf '#!/bin/bash\n{ printf "%s"; printf "|%%s" "$@"; echo; } >> "$ALERT_LOG"\n' "$2" > "$1/$2"; chmod +x "$1/$2"; }
fake "$TMP/bin" osascript; fake "$TMP/bin" afplay; fake "$TMP/tn" terminal-notifier
export PATH="$TMP/bin:/usr/bin:/bin:$(dirname "$(command -v tmux)")"
# A real terminal-notifier (alert.sh also looks in Homebrew's folders) must never run: this
# one stands in for it, failing, until the clicking tests put a working one in front.
printf '#!/bin/sh\nexit 3\n' > "$TMP/bin/terminal-notifier"; chmod +x "$TMP/bin/terminal-notifier"

t() { command tmux -L "$SOCK" -f /dev/null "$@"; }
CLIENT=""
cleanup() { exec 9>&- 2>/dev/null; [ -n "$CLIENT" ] && kill "$CLIENT" 2>/dev/null; t kill-server 2>/dev/null; sleep 0.2; rm -rf "$TMP"; }
trap cleanup EXIT
ok() { if [ "$2" = "$3" ]; then echo "  ok   $1"; else echo "  FAIL $1: '$2' want '$3'"; fail=1; fi; }
has() { if grep -qF -- "$2" "$LOG"; then echo "  ok   $1"; else echo "  FAIL $1: no '$2' in: $(cat "$LOG")"; fail=1; fi; }
count() { grep -cE '^(osascript|terminal-notifier)' "$LOG"; }
sounds() { grep -c '^afplay' "$LOG"; }
state() { # state <pane> <state>: change it and let nudge see it, like the agent hook does
	if [ -n "$2" ]; then t set -p -t "$1" @agent_state "$2"; else t set -pu -t "$1" @agent_state; fi
	"$NUDGE" sync -t "$1"; sleep 0.5
}
reset() { state "$1" working; : > "$LOG"; }

t new-session -d -s main -n work -x 100 -y 30
A="$(t display-message -p '#{pane_id}')"
t new-window -d -n other; O="$(t display-message -p -t main:other '#{pane_id}')"
TMUX="$(t display-message -p '#{socket_path}'),0,0"; export TMUX
t set -g @nudge-clear-mode interaction   # keep the blink daemon out of the way
t set -p -t "$A" @agent_tool claude \; set -p -t "$A" @agent_name fifo

echo "off by default:"
reset "$A"; state "$A" done
ok "nothing shown or played" "$(cat "$LOG")" ""

echo "content:"
t set -g @nudge-alert on \; set -g @nudge-sound on
reset "$A"; state "$A" done
ok "one notification" "$(count)" 1
has "says who finished" "✓ fifo finished"
has "… and where" "in main › 0:work"
has "done sound" "/System/Library/Sounds/Glass.aiff"
"$NUDGE" sync -t "$A"; "$NUDGE" sync -t "$A"; sleep 0.4
ok "a redraw doesn't alert again" "$(count)/$(sounds)" 1/1
reset "$A"; t set -p -t "$A" @agent_activity "Bash: npm test"; state "$A" blocked
has "waiting" "● fifo needs you"
has "… and on what" "Bash: npm test"
has "waiting sound" "Ping.aiff"
reset "$A"; state "$A" error
has "failed" "✗ fifo failed"; has "error sound" "Basso.aiff"
reset "$A"; state "$A" done; state "$A" working; state "$A" done
ok "the next turn alerts again" "$(count)" 2

echo "odd names are only ever text:"
cd "$TMP"; reset "$A"
t set -p -t "$A" @agent_name "\"; touch pwned; \$(touch pwned) '"; t rename-session -t main -- '-x"$(id)'
state "$A" done
has "the name arrives as written" "\"; touch pwned; \$(touch pwned) ' finished"
[ ! -e "$TMP/pwned" ] && echo "  ok   nothing in it ran" || { echo "  FAIL a name was executed"; fail=1; }
t rename-session -t "$(t display-message -p -t "$A" '#{session_id}')" main; t set -p -t "$A" @agent_name fifo

echo "options:"
t set -g @nudge-alert-on "waiting error"
reset "$A"; state "$A" done; ok "a state left out of @nudge-alert-on is quiet" "$(count)/$(sounds)" 0/0
state "$A" blocked; ok "… the others aren't" "$(count)/$(sounds)" 1/1
t set -gu @nudge-alert-on
t set -g @nudge-sound off; reset "$A"; state "$A" done; ok "notification without sound" "$(count)/$(sounds)" 1/0
t set -g @nudge-sound on \; set -g @nudge-alert off; reset "$A"; state "$A" done; ok "sound without notification" "$(count)/$(sounds)" 0/1
touch "$HOME/my sound.wav"; t set -g @nudge-sound-done "~/my sound.wav"
reset "$A"; state "$A" done; has "your own sound file" "afplay|$HOME/my sound.wav"
t set -gu @nudge-sound-done \; set -g @nudge-alert on
t set -p -t "$O" @agent_tool shell; : > "$LOG"; state "$O" done
ok "finished shell commands don't alert" "$(count)/$(sounds)" 0/0
t set -pu -t "$O" @agent_tool; state "$O" ""

echo "while you're looking:"
mkfifo "$TMP/keys"
python3 -I - "$SOCK" "$TMP/keys" <<'PY' &
import os, pty, sys, select, fcntl, termios, struct
pid, fd = pty.fork()
if pid == 0:
    os.environ["TERM"] = "xterm-256color"; os.environ.pop("TMUX", None)
    os.execvp("tmux", ["tmux", "-L", sys.argv[1], "attach", "-t", "main"])
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", 30, 100, 0, 0))
keys = os.open(sys.argv[2], os.O_RDWR)
while True:
    r, _, _ = select.select([fd, keys], [], [], 120)
    if not r: break
    try:
        if fd in r and not os.read(fd, 65536): break
        if keys in r: os.write(fd, os.read(keys, 64))
    except OSError: break
PY
CLIENT=$!
exec 9<>"$TMP/keys"; sleep 1.2
t set -g focus-events on
focus() { printf '\033[I' >&9; sleep 0.4; }
blur() { printf '\033[O' >&9; sleep 0.4; }
focus
reset "$A"; state "$A" done; ok "on screen and focused: quiet" "$(count)/$(sounds)" 0/0
blur
reset "$A"; state "$A" done; ok "you're in another app: alerts" "$(count)/$(sounds)" 1/1
focus; t select-window -t main:other
reset "$A"; state "$A" done; ok "you're in another window: alerts" "$(count)/$(sounds)" 1/1
t select-window -t main:work; S="$(t split-window -P -F '#{pane_id}' -t "$A")"
reset "$A"; state "$A" done; ok "visible in a split: quiet" "$(count)/$(sounds)" 0/0
t resize-pane -Z -t "$S"
reset "$A"; state "$A" done; ok "hidden behind a zoomed pane: alerts" "$(count)/$(sounds)" 1/1
t kill-pane -t "$S"; t set -g focus-events off; blur
reset "$A"; state "$A" done; ok "without focus-events, on screen counts as looking" "$(count)/$(sounds)" 0/0
t set -g focus-events on; t select-window -t main:other

echo "labels while you're in another app:"
t set -g @nudge-clear-mode focus; t select-window -t main:work; blur
reset "$A"; state "$A" done; sleep 1.2
ok "the label stays, though the pane is open" "$(t display-message -p -t "$A" '#{@nudge_state}/#{@agent_state}')" done/done
focus; sleep 1.2
ok "… until you come back to it" "$(t display-message -p -t "$A" '#{@nudge_state}/#{@agent_state}')" /idle
t set -g @nudge-clear-mode interaction; t select-window -t main:other

echo "clicking (terminal-notifier):"
export PATH="$TMP/tn:$PATH"
reset "$A"; state "$A" done
has "terminal-notifier is used when installed" "terminal-notifier|-title|✓ fifo finished"
cmd="$(tr '\n' ' ' < "$LOG" | sed -n 's/.*|-execute|//p' | sed 's/ afplay|.*//')"
env -i HOME="$HOME" /bin/sh -c "$cmd"; sleep 0.3
ok "its click command jumps to the pane, from outside tmux" "$(t list-clients -F '#{pane_id}' | head -1)" "$A"

printf '#!/bin/sh\nexit 3\n' > "$TMP/tn/terminal-notifier"   # what it does when macOS won't let it notify
t select-window -t main:other
reset "$A"; state "$A" done
has "not allowed to notify: osascript shows it instead" "osascript|"
fake "$TMP/tn" terminal-notifier

echo "nudge alert-test:"
t set -g @nudge-alert off \; set -g @nudge-sound off; : > "$LOG"
"$NUDGE" alert-test waiting >/dev/null; rc=$?
ok "sends a sample even when alerts are off" "$rc/$(count)/$(sounds)" 0/1/1

[ "$fail" = 0 ] && echo "PASS" || { echo "FAILED"; exit 1; }
