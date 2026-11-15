#!/usr/bin/env bash
# Lists the terminal's colours so they can be reviewed on screen. The numbers are the 256-colour codes that
# lipgloss.Color("N") takes (picr uses them, e.g. 240 for gray suggestions).
#
#   tools/colors.sh            the named colours, the ones picr uses (sea green, steel blue...), then every colour:
#                              a swatch and sample text for each
#   tools/colors.sh text       only the sample text (how a colour looks as text on your background)
#   tools/colors.sh blocks     only the swatches
#   tools/colors.sh 236 245    only these codes (and ranges like 232-255)
#   tools/colors.sh true       a 24-bit gradient, to see whether the terminal does true colour
#
# Look at it in the terminal you actually use, with its own theme: the 16 standard colours (0-15) are
# whatever the theme says; 16-255 are fixed.

set -euo pipefail

reset=$'\e[0m'

# swatch CODE: a background block, then the number as text in that colour, then "faint" and "italic" samples.
swatch() {
  local n=$1 mode=$2
  local block text
  block=$(printf '\e[48;5;%sm  %3s  %s' "$n" "$n" "$reset")
  text=$(printf '\e[38;5;%sm%3s sample text%s \e[3;38;5;%sm italic%s' "$n" "$n" "$reset" "$n" "$reset")
  case $mode in
    blocks) printf '%s' "$block" ;;
    text) printf '%s   ' "$text" ;;
    *) printf '%s %s   ' "$block" "$text" ;;
  esac
}

# The 16 named colours, by their 256-colour code.
names=(black red green yellow blue magenta cyan white
  "bright black (gray)" "bright red" "bright green" "bright yellow" "bright blue" "bright magenta" "bright cyan" "bright white")

# named MODE: the named colours, one a line: the code, the name, a swatch and the name as text in that colour.
named() {
  local mode=$1 n
  printf '\nNamed colours (0-15; the names are fixed, the shades come from your theme)\n'
  for n in "${!names[@]}"; do
    printf '%3s  %-20s ' "$n" "${names[$n]}"
    swatch "$n" "$mode"
    printf '\n'
  done
  printf '\nDefault foreground and background (what text uses with no colour set)\n'
  printf '     default              default text  %sdim%s  %sbold%s  %sitalic%s  %sunderline%s\n' $'\e[2m' "$reset" $'\e[1m' "$reset" $'\e[3m' "$reset" $'\e[4m' "$reset"
}

# The colours picr uses for the form's text (and the shades tried for them): code and name.
picr_colours=("65 sea green (hints)" "67 steel blue (suggestions)" "60 slate purple" "30 teal" "101 olive" "136 amber" "132 rose"
  "236 darkest gray" "238 darker gray" "240 gray (old suggestions)")

# picr_named MODE: those colours, one a line, in the same layout as the named colours.
picr_named() {
  local mode=$1 entry n
  printf '\nColours picr uses or tried (256-colour codes)\n'
  for entry in "${picr_colours[@]}"; do
    n=${entry%% *}
    printf '%3s  %-30s ' "$n" "${entry#* }"
    swatch "$n" "$mode"
    printf '\n'
  done
}

# grid FIRST LAST PER_ROW MODE
grid() {
  local first=$1 last=$2 per=$3 mode=$4 n col=0
  for ((n = first; n <= last; n++)); do
    swatch "$n" "$mode"
    ((++col % per == 0)) && printf '\n'
  done
  ((col % per == 0)) || printf '\n'
}

show() {
  local mode=$1
  local per_block=12 per_text=3 per_both=2
  local per=$per_both
  [[ $mode == blocks ]] && per=$per_block
  [[ $mode == text ]] && per=$per_text
  named both
  picr_named both
  printf '\nAll colours. Standard colours 0-15 (they follow your theme)\n'
  grid 0 15 "$per" "$mode"
  printf '\nColour cube 16-231 (6 x 6 x 6)\n'
  grid 16 231 "$per" "$mode"
  printf '\nGrays 232-255 (dark to light)\n'
  grid 232 255 "$per" "$mode"
}

true_colour() {
  printf '\n24-bit gradient (smooth if the terminal does true colour, banded if not)\n'
  local i
  for ((i = 0; i < 77; i++)); do
    printf '\e[48;2;%d;%d;%dm \e[0m' $((255 - i * 255 / 76)) $((i * 510 / 76 > 255 ? 510 - i * 510 / 76 : i * 510 / 76)) $((i * 255 / 76))
  done
  printf '\n'
}

if (($# == 0)); then
  show both
  true_colour
  exit 0
fi

case $1 in
  text | blocks)
    show "$1"
    ;;
  true)
    true_colour
    ;;
  *)
    for arg in "$@"; do
      if [[ $arg =~ ^([0-9]+)-([0-9]+)$ ]]; then
        grid "${BASH_REMATCH[1]}" "${BASH_REMATCH[2]}" 2 both
      elif [[ $arg =~ ^[0-9]+$ ]] && ((arg <= 255)); then
        swatch "$arg" both
        printf '\n'
      else
        echo "not a colour code (0-255) or range: $arg" >&2
        exit 2
      fi
    done
    ;;
esac
