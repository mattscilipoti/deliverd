#!/usr/bin/env bash
# Measure the laptop's battery power draw, so the cost of the recorder can be seen directly.
#
# Usage: ./power-check.sh LABEL [MINUTES]      (default 5 minutes; samples every 10 s)
#
# Run it with the laptop UNPLUGGED (on battery), screen set the way it will be in the car, once with
# nothing special running (LABEL idle) and once with `obdx -record` running (LABEL recording), and
# compare the means. The difference is the recorder's cost. Reads /sys/class/power_supply/BAT*; it
# writes obdx-logs/power-LABEL-<time>.log in the current directory.
set -euo pipefail
label="${1:?usage: $0 LABEL [MINUTES]}"
mins="${2:-5}"
bat=""
for b in /sys/class/power_supply/BAT*; do [ -d "$b" ] && bat="$b" && break; done
[ -n "$bat" ] || { echo "no battery found under /sys/class/power_supply" >&2; exit 1; }
status="$(cat "$bat/status")"
[ "$status" = "Discharging" ] || echo "warning: battery status is $status; unplug the charger for a meaningful reading" >&2

# watts: power_now (microwatts) when the battery reports it, else current_now x voltage_now
watts() {
  if [ -r "$bat/power_now" ]; then
    awk '{printf "%.3f", $1/1000000}' "$bat/power_now"
  else
    awk -v i="$(cat "$bat/current_now")" -v v="$(cat "$bat/voltage_now")" 'BEGIN{printf "%.3f", i*v/1e12}'
  fi
}
mkdir -p obdx-logs
out="obdx-logs/power-$label-$(date +%Y%m%d-%H%M%S).log"
echo "# $label: $mins min, every 10 s, $bat, status $status, $(date -Iseconds)" | tee "$out"
n=$((mins * 6))
sum=0
for i in $(seq 1 "$n"); do
  w="$(watts)"
  echo "$(date +%H:%M:%S) $w W" >> "$out"
  sum="$(awk -v s="$sum" -v w="$w" 'BEGIN{printf "%.4f", s+w}')"
  sleep 10
done
mean="$(awk -v s="$sum" -v n="$n" 'BEGIN{printf "%.3f", s/n}')"
echo "mean $mean W over $n samples (also in $out)" | tee -a "$out"
