#!/usr/bin/env bash
# shell-line.sh — add or remove the line in ~/.zshrc and ~/.bashrc that loads
# shell/nudge.sh (the "long command finished" trigger).
#
#   shell-line.sh install    exactly one line, pointing at this checkout
#   shell-line.sh remove     take it out again
#
# A file is backed up (*.nudge-bak-<ts>) only when it changes, and written through a
# symlink rather than replacing it. The line does nothing if the plugin folder is gone.
set -euo pipefail
REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FILE="$REPO/shell/nudge.sh"
export LINE="[ ! -f \"$FILE\" ] || source \"$FILE\""
export NOTE="# tmux-nudge: nudge a pane when a long command finishes while you're away"
OURS='source "?[^"]*/shell/nudge\.sh"?[[:space:]]*$'
TS="$(date +%Y%m%d-%H%M%S)"

for rc in "$HOME/.zshrc" "$HOME/.bashrc"; do
	[ -f "$rc" ] || continue
	case "${1:-}" in
		install)
			if grep -qF -e "source $FILE" -e "source \"$FILE\"" "$rc"; then
				echo "  shell: already correct -> $rc"
			elif grep -qE "$OURS" "$rc"; then
				cp "$rc" "$rc.nudge-bak-$TS"
				new="$(OURS="$OURS" awk '$0 ~ ENVIRON["OURS"] { if (!done++) print ENVIRON["LINE"]; next } { print }' "$rc.nudge-bak-$TS"; echo x)"
				printf '%s' "${new%x}" > "$rc"
				echo "  shell: repaired path -> $rc"
			else
				cp "$rc" "$rc.nudge-bak-$TS"
				printf '\n%s\n%s\n' "$NOTE" "$LINE" >> "$rc"
				echo "  shell: wired -> $rc"
			fi ;;
		remove)
			grep -qE "$OURS" "$rc" || continue
			cp "$rc" "$rc.nudge-bak-$TS"
			new="$(OURS="$OURS" awk '$0 == ENVIRON["NOTE"] || $0 ~ ENVIRON["OURS"] { next } { print }' "$rc.nudge-bak-$TS"; echo x)"
			printf '%s' "${new%x}" > "$rc"
			echo "✓ Removed the shell line from $rc (backup: $rc.nudge-bak-$TS)" ;;
		*) echo "usage: shell-line.sh {install | remove}" >&2; exit 2 ;;
	esac
done
