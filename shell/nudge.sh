# tmux-nudge — generic shell integration (zsh + bash).
#
# Nudges a pane when a foreground command finishes after running longer than
# $NUDGE_MIN_SECONDS (default 15), but only if you've switched away from it
# (see `nudge on --if-away`). Success -> "done" (green), failure -> "error" (red).
#
# zsh, or bash 4.4 and later. `nudge install` adds this for you. By hand,
# enable by sourcing this from ~/.zshrc or ~/.bashrc:
#   source /path/to/tmux-nudge/shell/nudge.sh
# or:  eval "$(/path/to/tmux-nudge/bin/nudge shell-init)"

# Talk to the same tmux server bin/nudge does (honors NUDGE_SOCKET for testing).
_nudge_tmux() {
  if [ -n "${NUDGE_SOCKET:-}" ]; then command tmux -L "$NUDGE_SOCKET" "$@"
  else command tmux "$@"; fi
}

# Threshold in seconds: $NUDGE_MIN_SECONDS env wins, else the tmux option
# @nudge-min-seconds, else 15.
if [ -z "${NUDGE_MIN_SECONDS:-}" ]; then
  NUDGE_MIN_SECONDS="$(_nudge_tmux show -gv @nudge-min-seconds 2>/dev/null || true)"
  [ -n "${NUDGE_MIN_SECONDS:-}" ] || NUDGE_MIN_SECONDS=15
fi

# Resolve bin/nudge relative to this file (works in both zsh and bash).
if [ -n "${ZSH_VERSION:-}" ]; then
  _nudge_self="${(%):-%x}"
elif [ -n "${BASH_VERSION:-}" ]; then
  _nudge_self="${BASH_SOURCE[0]}"
else
  _nudge_self=""
fi
_NUDGE_BIN="$(cd "$(dirname "${_nudge_self:-.}")/../bin" 2>/dev/null && pwd)/nudge"
unset _nudge_self
[ -x "$_NUDGE_BIN" ] || return 0 2>/dev/null || true

_nudge_preexec() {
  _NUDGE_START=$SECONDS
  _NUDGE_CMD="${1:-}"
  # Running a command in a flagged pane clears its nudge — you're engaging it — and
  # drops the last command from the shared agent state. Mode-independent (so it works even
  # if the seen mode changes mid-session): in focus mode the pane is usually already
  # cleared by the daemon (no-op); in prompt/interaction mode this is how shell panes
  # clear. Only acts if actually flagged (one tmux call to check).
  if [ -n "${TMUX_PANE:-}" ] && \
     [ -n "$(_nudge_tmux display-message -p -t "$TMUX_PANE" '#{@nudge_state}#{?#{==:#{@agent_tool},shell},shell,}' 2>/dev/null)" ]; then
    ( "$_NUDGE_BIN" shell-start -t "$TMUX_PANE" >/dev/null 2>&1 & )
  fi
}

_nudge_precmd() { # _nudge_precmd [exit status of the command]
  local exit=$?
  [ -z "${1:-}" ] || exit="$1"
  [ -n "${TMUX_PANE:-}" ] || { unset _NUDGE_START; return; }
  [ -n "${_NUDGE_START:-}" ] || return
  local elapsed=$(( SECONDS - _NUDGE_START ))
  unset _NUDGE_START
  [ "$elapsed" -ge "$NUDGE_MIN_SECONDS" ] || return
  local state=done
  [ "$exit" -eq 0 ] || state=error
  # Run detached in a subshell so the interactive shell doesn't print job-control
  # notices ([1] 12345 … done) into the pane. shell-done nudges only if you're away,
  # and also publishes the command in the shared agent state (as a "shell" agent).
  local cmd="${_NUDGE_CMD:-}"; cmd="${cmd%%$'\n'*}"
  ( "$_NUDGE_BIN" shell-done -t "$TMUX_PANE" -s "$state" -n "$cmd" >/dev/null 2>&1 & )
}

if [ -n "${ZSH_VERSION:-}" ]; then
  autoload -Uz add-zsh-hook 2>/dev/null
  if command -v add-zsh-hook >/dev/null 2>&1; then
    add-zsh-hook preexec _nudge_preexec
    add-zsh-hook precmd  _nudge_precmd
  else
    preexec_functions+=(_nudge_preexec)
    precmd_functions+=(_nudge_precmd)
  fi
elif [ -n "${BASH_VERSION:-}" ] && { [ "${BASH_VERSINFO[0]}" -gt 4 ] ||
     { [ "${BASH_VERSINFO[0]}" -eq 4 ] && [ "${BASH_VERSINFO[1]}" -ge 4 ]; }; }; then
  # bash 4.4+: PS0 is expanded after you press Enter, before the command runs. That times
  # exactly the command (not the prompt, or time spent idle at it) and leaves the DEBUG
  # trap alone. Older versions, including macOS's own bash 3.2, have no PS0: no trigger.
  _nudge_bash_last() { # the last history entry: "<number> <command>"
    HISTTIMEFORMAT='' builtin history 1 2>/dev/null | sed -e '1s/^ *//' -e '1s/^\([0-9]*\)[* ]*/\1 /' -e 1q
  }
  _nudge_bash_prompt() {
    local status=$? last
    if [ -n "${_NUDGE_START:-}" ]; then
      last="$(_nudge_bash_last)"
      _NUDGE_CMD="${last#* }"
      # Not in the history (HISTCONTROL=ignorespace): don't name it after the one before.
      case "${HISTCONTROL:-}" in *ignorespace*|*ignoreboth*)
        [ "${last%% *}" != "${_NUDGE_HIST:-}" ] || _NUDGE_CMD="" ;;
      esac
      _NUDGE_HIST="${last%% *}"
      _nudge_precmd "$status"
    fi
    return "$status" # the rest of PROMPT_COMMAND still sees your command's status
  }
  # ${_nudge_none:<arithmetic>:0} sets the start time and prints nothing. The variable must
  # not be empty, or bash skips the arithmetic.
  _nudge_none=x
  case "${PS0:-}" in
    *_NUDGE_START*) ;;
    *) PS0="${PS0:-}"'${_nudge_none:$((_NUDGE_START=SECONDS,0)):0}$(_nudge_preexec)' ;;
  esac
  case ";${PROMPT_COMMAND:-};" in
    *";_nudge_bash_prompt;"*) ;;
    *) PROMPT_COMMAND="_nudge_bash_prompt${PROMPT_COMMAND:+;$PROMPT_COMMAND}" ;;
  esac
fi
