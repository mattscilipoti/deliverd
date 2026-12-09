#!/bin/bash
# Watches the CPU's sustained power limit and its averaging window; tells you if either changes. It never changes them.
# Used by cpu-power-cap.service (record) and cpu-power-cap-check.timer (check). Run as root.
#   cpu-power-cap-check record   remember the values as they are now (the service runs this right after setting the cap)
#   cpu-power-cap-check check    compare with the remembered values; on a difference, log it and notify, once per change
#   cpu-power-cap-check status   print the remembered and the current values
# The kernel may round what was written (2 s may read back as 1 s), so "expected" is what was READ BACK after setting, not
# what was asked for. The log (default /var/log/cpu-power-cap.log) says what else was going on: power source, thermald,
# power profile, and uptime (a small uptime means a recent boot or resume).
# Test overrides: CPC_RAPL (power-limit folder), CPC_STATE (state folder), CPC_LOG (log file), CPC_NOTIFY=0 (no notification).
RAPL=${CPC_RAPL:-/sys/class/powercap/intel-rapl:0}
STATE=${CPC_STATE:-/run/cpu-power-cap}
LOG=${CPC_LOG:-/var/log/cpu-power-cap.log}

read1() { head -1 "$1" 2> /dev/null; }
now() { # "LIMIT_UW WINDOW_US" of the long-term constraint, or nothing
  local c
  for c in "$RAPL"/constraint_*_name; do
    [ -r "$c" ] && [ "$(read1 "$c")" = long_term ] || continue
    echo "$(read1 "${c%_name}_power_limit_uw") $(read1 "${c%_name}_time_window_us")"
    return
  done
}
human() { # "26000000 2000000" -> "26 W over 2 s"
  set -- $1
  [ -n "${1:-}" ] || { echo "unreadable"; return; }
  echo "$(($1 / 1000000)) W over $(awk -v w="${2:-0}" 'BEGIN { printf "%g", w / 1000000 }') s"
}
context() { # what else is going on, for the log
  local ac="?" t="?" p="?" f
  for f in /sys/class/power_supply/A*/online; do [ -r "$f" ] && { [ "$(read1 "$f")" = 1 ] && ac=yes || ac=no; break; }; done
  [ "$(systemctl is-active thermald 2> /dev/null)" = active ] && t=running || t="not running"
  command -v powerprofilesctl > /dev/null && p=$(powerprofilesctl get 2> /dev/null || echo "?")
  echo "on charger: $ac; thermald: $t; power profile: $p; up $(awk '{ printf "%d min", $1 / 60 }' /proc/uptime)"
}
notify() { # a desktop notification to each logged-in graphical user (a root service has no screen of its own)
  [ "${CPC_NOTIFY:-1}" = 0 ] && return
  command -v notify-send > /dev/null || return
  local id user uid
  for id in $(loginctl list-sessions --no-legend 2> /dev/null | awk '{ print $1 }'); do
    [ "$(loginctl show-session "$id" -p Type --value 2> /dev/null)" = tty ] && continue
    user=$(loginctl show-session "$id" -p Name --value 2> /dev/null); uid=$(id -u "$user" 2> /dev/null) || continue
    [ -S "/run/user/$uid/bus" ] || continue
    runuser -u "$user" -- env DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/$uid/bus" \
      notify-send -u critical "CPU power limit changed" "$1" 2> /dev/null || true
  done
}

mkdir -p "$STATE"
cur=$(now)
[ -n "$cur" ] || { echo "cpu-power-cap-check: no sustained power limit under $RAPL" >&2; exit 1; }
case "${1:-check}" in
  record)
    echo "$cur" > "$STATE/expected"; rm -f "$STATE/alerted"
    echo "recorded: $(human "$cur")" ;;
  status)
    echo "expected: $(human "$(read1 "$STATE/expected")")"; echo "now:      $(human "$cur")" ;;
  check)
    [ -r "$STATE/expected" ] || { echo "$cur" > "$STATE/expected"; exit 0; }   # nothing recorded yet: take it as it is
    exp=$(read1 "$STATE/expected")
    if [ "$cur" = "$exp" ]; then
      if [ -r "$STATE/alerted" ]; then rm -f "$STATE/alerted"; echo "$(date '+%F %T') back to expected: $(human "$cur")" >> "$LOG"; fi
      exit 0
    fi
    [ "$(read1 "$STATE/alerted" 2> /dev/null)" = "$cur" ] && exit 0     # already told you about this value
    msg="now $(human "$cur"), expected $(human "$exp")"
    echo "$cur" > "$STATE/alerted"
    echo "$(date '+%F %T') CHANGED: $msg ($(context))" >> "$LOG"
    logger -t cpu-power-cap -p daemon.warning "limit changed: $msg"
    notify "$msg. Details: $LOG"
    ;;
  *) echo "usage: $0 record|check|status" >&2; exit 2 ;;
esac
