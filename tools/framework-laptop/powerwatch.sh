#!/bin/bash
# powerwatch.sh: find out what happens when the laptop plays a tone and the screen brightens while on the charger.
# Run it in a terminal on the laptop itself and leave it open. Every second it looks at the charger, the battery and the
# screen brightness and prints (and saves) a line only when something changes. When you hear the tone, press ENTER: that adds a
# MARK line, so the log shows what changed just before and after it.
# Also logged, with the time: power events from the kernel (udev: charger and battery changes) and, if you may read it,
# kernel messages about USB-C / power. Nothing here changes any setting; it only reads.
#   tools/framework-laptop/powerwatch.sh [--out FILE]          default FILE: tools/framework-laptop/results/powerwatch-DATE.log (appended to)
# Stop it with Ctrl-C. Test overrides: PW_SYS (the /sys/class folder), PW_TICK (seconds between looks, default 1).
SYS=${PW_SYS:-/sys/class}
TICK=${PW_TICK:-1}
OUT=
while [ $# -gt 0 ]; do
  case $1 in
    --out) OUT=${2:?--out needs a file}; shift 2 ;;
    -h|--help) sed -n '2,12p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
here=$(cd "$(dirname "$0")" && pwd)
[ -n "$OUT" ] || { mkdir -p "$here/results"; OUT="$here/results/powerwatch-$(date +%Y%m%d).log"; }
read1() { head -1 "$1" 2> /dev/null; }
log() { local l; l="$(date '+%F %T') $*"; echo "$l" | tee -a "$OUT"; }

state() { # one line describing everything we watch
  local ac="" f b bl=""
  for f in "$SYS"/power_supply/A*/online; do [ -r "$f" ] && { ac=$(read1 "$f"); break; }; done
  for f in "$SYS"/power_supply/BAT*; do [ -d "$f" ] && { b=$f; break; }; done
  for f in "$SYS"/backlight/*/brightness; do [ -r "$f" ] && { bl=$(read1 "$f"); break; }; done
  echo "charger_online=${ac:-?} battery=$(read1 "$b/status" 2>/dev/null || echo ?) $(read1 "$b/capacity" 2>/dev/null || echo ?)% screen_brightness=${bl:-?}"
}

pids=()
cleanup() { local p; for p in "${pids[@]}"; do kill "$p" 2> /dev/null; done; log "powerwatch stopped"; exit 0; }
trap cleanup INT TERM
log "powerwatch started; press ENTER when you hear the tone. Log: $OUT"
last=$(state); log "START $last"

if [ -z "${PW_SYS:-}" ] && command -v udevadm > /dev/null; then
  ( udevadm monitor --kernel --subsystem-match=power_supply 2> /dev/null | while read -r l; do
      case $l in *power_supply*) echo "$(date '+%F %T') udev: $l" >> "$OUT"; echo "$(date '+%F %T') udev: $l";; esac
    done ) &
  pids+=($!)
fi
if [ -z "${PW_SYS:-}" ] && journalctl -k -n 0 > /dev/null 2>&1; then
  ( journalctl -k -f -n 0 -o short-iso 2> /dev/null | grep --line-buffered -i -E 'ucsi|typec|usb.*(power|charg)|ac adapter|acpi.*(power|battery)|thermal|throttl|ec ' | while read -r l; do
      echo "kernel: $l" >> "$OUT"; echo "kernel: $l"; done ) &
  pids+=($!)
else
  [ -z "${PW_SYS:-}" ] && log "note: kernel messages not readable (run with sudo to include them)"
fi

while true; do
  read -r -t "$TICK" _; rc=$?
  if [ $rc = 0 ]; then log "MARK  you heard the tone (state: $last)"      # ENTER pressed
  elif [ $rc -le 128 ]; then sleep "$TICK"; fi                          # input closed: do not spin
  cur=$(state)
  if [ "$cur" != "$last" ]; then log "CHANGE $last  ->  $cur"; last=$cur; fi
  [ -n "${PW_ONCE:-}" ] && break
done
