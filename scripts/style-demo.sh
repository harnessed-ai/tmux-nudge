#!/usr/bin/env bash
# style-demo.sh — animated preview of tool-marker / unseen / busy styles under
# consideration for nudge watch rows. Press q to quit.
set -u
E=$'\e'
c() { printf '%s[38;5;%sm' "$E" "$1"; }      # fg colour
bg() { printf '%s[48;5;%sm' "$E" "$1"; }     # bg colour
B="$E[1m" D="$E[2m" R="$E[0m"
ORANGE=214 BLUE=75 GREEN=78 GREY=245 DIM=240
CLAUDE=173 KIRO=141 CODEX=252 GEMINI=75

ROT=(◐ ◓ ◑ ◒)
BRL=(⠋ ⠙ ⠹ ⠸ ⠼ ⠴ ⠦ ⠧ ⠇ ⠏)
TRK=("●∙∙" "∙●∙" "∙∙●" "∙●∙")
WAV=("▁▂▃" "▂▃▅" "▃▅▃" "▅▃▂" "▃▂▁" "▂▁▂")
STAR=(· ✢ ✳ ✶ ✻ ✶ ✳ ✢)

trap 'printf "%s[?25h%s[2J%s[H" "$E" "$E" "$E"' EXIT
printf '%s[?25l%s[2J' "$E" "$E"
f=0
while :; do
	blink=$(( (f / 4) % 2 ))           # ~0.5s phase
	if [ $blink = 0 ]; then ub="$(c $GREEN)"; else ub="$(c $DIM)"; fi
	r=${ROT[f % 4]} b=${BRL[f % 10]} t=${TRK[f % 4]} w=${WAV[f % 6]} s=${STAR[f % 8]}
	printf '%s[H' "$E"
	cat <<EOF
${B}nudge watch row styles${R}   ${D}(q to quit)${R}

${B}1 · WHICH AGENT${R}
  A  chip      $(c $ORANGE)●${R} $(bg $CLAUDE)$(c 232) CC ${R} test        $(c $BLUE)◐${R} $(bg $KIRO)$(c 232) KR ${R} refactor    $(c $GREEN)✓${R} $(bg $CODEX)$(c 232) CX ${R} review
  B  mark      $(c $ORANGE)●${R} $(c $CLAUDE)✻${R} test          $(c $BLUE)◐${R} $(c $KIRO)󰊠${R} refactor      $(c $GREEN)✓${R} $(c $CODEX)⌬${R} review       $(c $GREY)○${R} $(c $GEMINI)✦${R} gemini
  C  column    $(c $ORANGE)●${R} test       $(c $CLAUDE)claude${R}     $(c $BLUE)◐${R} refactor   $(c $KIRO)kiro${R}       $(c $GREEN)✓${R} review   $(c $CODEX)codex${R}
  D  tinted    $(c $ORANGE)●${R} $(c $CLAUDE)test${R}            $(c $BLUE)◐${R} $(c $KIRO)refactor${R}        $(c $GREEN)✓${R} $(c $CODEX)review${R}      ${D}(name in the agent's colour)${R}

${B}2 · FINISHED, NOT LOOKED AT YET${R}            ${D}unseen                    seen${R}
  1  edge bar  $(c $GREEN)▌${R}$(c $GREEN)✓${R} ${B}review${R}   ${D}2m${R}          ${R} $(c $GREY)○${R} review   ${D}2m${R}
  2  breathe   ${ub}✓${R} ${B}review${R}   ${D}2m${R}           $(c $GREY)○${R} review   ${D}2m${R}      ${D}(blinks like tmux-nudge)${R}
  3  dot       $(c $GREEN)✓${R} ${B}review${R}   ${D}2m${R} $(c $GREEN)•${R}         $(c $GREY)○${R} review   ${D}2m${R}
  4  inbox     $(c $GREEN)✓${R} ${B}review${R} $(c $GREEN)new${R} ${D}2m${R}       $(c $GREY)○${R} ${D}review${R}   ${D}2m${R}      ${D}(seen rows go dim)${R}

${B}3 · BUSY${R}
  i   phases   $(c $BLUE)${r}${R} refactor  ${D}Edit: login.ts${R}     ${D}(our ◐, rotating)${R}
  ii  orbit    $(c $BLUE)${b}${R} refactor  ${D}Edit: login.ts${R}
  iii track    $(c $BLUE)${t}${R} refactor  ${D}Edit: login.ts${R}
  iv  wave     $(c $BLUE)${w}${R} refactor  ${D}Edit: login.ts${R}
  v   spark    $(c $CLAUDE)${s}${R} refactor  ${D}Edit: login.ts${R}     ${D}(per-tool: Claude's own ✻ rhythm)${R}

${B}COMBINED (B + 1 + i)${R}
   $(c $GREY)▾${R} ${B}1:api${R}                                   $(c $ORANGE)●1${R} $(c $BLUE)◐1${R}
     $(c $ORANGE)●${R} $(c $CLAUDE)✻${R} test      ${D}needs you · Write: notes.md${R}  ${D}2m${R}
     $(c $BLUE)${r}${R} $(c $KIRO)󰊠${R} refactor  ${D}Edit: login.ts${R}              ${D}13s${R}
   $(c $GREY)▾${R} ${B}2:web${R}                                      $(c $GREEN)✓1${R}
   $(c $GREEN)▌${R} $(c $GREEN)✓${R} $(c $CODEX)⌬${R} ${B}review${R}                                ${D}5m${R}
     $(c $GREY)○${R} $(c $CLAUDE)✻${R} hello1                                ${D}9h${R}
EOF
	if read -rsn1 -t 0.12 k && [ "$k" = q ]; then break; fi
	f=$((f + 1))
done
