#!/usr/bin/env bash
# The shell trigger (shell/nudge.sh) in real interactive zsh and bash, with a stub in place
# of bin/nudge that logs its arguments. No tmux needed. Usage: tests/shell_test.sh
set -uo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
fail=0
mkdir -p "$TMP/p/bin" "$TMP/p/shell" "$TMP/bin"
cp "$ROOT/shell/nudge.sh" "$TMP/p/shell/"
printf '#!/bin/sh\necho "$*" >> "%s/log"\n' "$TMP" > "$TMP/p/bin/nudge"
printf '#!/bin/sh\n:\n' > "$TMP/bin/tmux"; chmod +x "$TMP/p/bin/nudge" "$TMP/bin/tmux"
check() { if [ "$2" = "$3" ]; then echo "  ok   $1"; else echo "  FAIL $1: got '$2' want '$3'"; fail=1; fi; }
# drive <shell command…> — types each line of stdin ("~N" waits N seconds) into a pty
drive() {
	cat > "$TMP/keys"
	python3 -I - "$TMP/keys" "$@" <<'PY'
import os, pty, sys, time, threading
pid, fd = pty.fork()
if pid == 0: os.execvp(sys.argv[2], sys.argv[2:])
def drain():
    try:
        while os.read(fd, 65536): pass
    except OSError: pass
threading.Thread(target=drain, daemon=True).start()
time.sleep(1)
for line in open(sys.argv[1]):
    line = line.rstrip("\n")
    if line.startswith("~"): time.sleep(float(line[1:]))
    else: os.write(fd, (line + "\n").encode()); time.sleep(0.4)
os.write(fd, b"exit\n"); time.sleep(0.5)
try: os.kill(pid, 9)
except OSError: pass
PY
}
export TMUX_PANE=%1 NUDGE_MIN_SECONDS=2 PATH="$TMP/bin:$PATH"
log() { cat "$TMP/log" 2>/dev/null; rm -f "$TMP/log"; }

for sh in $(command -v zsh) $(type -ap bash | sort -u); do
	name="$sh"; opts=(-f)
	if [ "${sh##*/}" = bash ]; then
		opts=(--norc --noprofile)
		"$sh" -c '[ "${BASH_VERSINFO[0]}${BASH_VERSINFO[1]}" -ge 44 ]' || {
			echo "$name (before 4.4):"
			drive "$sh" "${opts[@]}" -i <<< "trap 'x=1' DEBUG
source $TMP/p/shell/nudge.sh
sleep 3
~3
trap -p DEBUG > $TMP/trap
~0.5"
			check "no trigger, no errors" "$(log)" ""
			check "your DEBUG trap is untouched" "$(cat "$TMP/trap")" "trap -- 'x=1' DEBUG"
			continue
		}
	fi
	echo "$name:"
	drive "$sh" "${opts[@]}" -i <<< "PROMPT_COMMAND=true
trap 'x=1' DEBUG
source $TMP/p/shell/nudge.sh
~3
echo quick
~3
true"
	check "time idle at the prompt isn't a long command" "$(log)" ""
	drive "$sh" "${opts[@]}" -i <<< "PROMPT_COMMAND='st=\$?; echo \$st >> $TMP/status'
source $TMP/p/shell/nudge.sh
sleep 3
~2.8
sleep 3; false
~3"
	check "long commands are reported, with their names and results" "$(log)" "shell-done -t %1 -s done -n sleep 3
shell-done -t %1 -s error -n sleep 3; false"
	if [ "${sh##*/}" = bash ]; then
		check "your PROMPT_COMMAND still sees the command's status" "$(tail -1 "$TMP/status")" 1
		drive "$sh" "${opts[@]}" -i <<< "trap 'x=1' DEBUG
source $TMP/p/shell/nudge.sh
trap -p DEBUG > $TMP/trap"
		check "your DEBUG trap is untouched" "$(cat "$TMP/trap")" "trap -- 'x=1' DEBUG"
		rm -f "$TMP/log"
	fi
done
[ "$fail" = 0 ] && echo PASS || { echo FAILED; exit 1; }
