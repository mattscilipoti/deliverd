#!/usr/bin/env bash
# Install (or remove) a systemd service that runs the obdx cold-start tracker
# every time the laptop wakes from suspend/hibernate.
#
# Usage: install-wake.sh [--dir DIR] [--wait MIN] [--file JSONL] [--no-runlog] [--dry-run] [--remove]
#   --dir DIR    where obdx-linux-amd64 lives (default ~/develop/clients/GreatEnough/deliverd/dist)
#   --wait MIN   minutes to wait for the car to wake after the laptop does (default 5)
#   --file PATH  startup file (default ~/.local/share/obdx/startups.jsonl)
#   --no-runlog  do not keep the verbose run history (default: one line per event of
#                every wake run, in startup-runs.log next to the startup file)
#   --dry-run    print the unit file, change nothing
#   --remove     disable and delete the service
#
# What runs on wake: obdx -startup -quiet -coldonly. With no adapter in range it
# exits silently after the scan. With the car already warm it logs nothing. Only
# a true cold start is recorded. Needs sudo (a system unit, because user units
# cannot hook the suspend target). Output goes to the journal:
#   journalctl -u obdx-resume --since today
set -euo pipefail

dir="$HOME/develop/clients/GreatEnough/deliverd/dist"
wait=5
file="$HOME/.local/share/obdx/startups.jsonl"
runlog=1
dry=0
remove=0
unit="obdx-resume.service"
path="/etc/systemd/system/$unit"

while [ $# -gt 0 ]; do
  case "$1" in
    --dir)     dir="${2:?--dir needs a value}"; shift 2 ;;
    --wait)    wait="${2:?--wait needs a value}"; shift 2 ;;
    --file)    file="${2:?--file needs a value}"; shift 2 ;;
    --no-runlog) runlog=0; shift ;;
    --dry-run) dry=1; shift ;;
    --remove)  remove=1; shift ;;
    -h|--help) sed -n '2,18p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done
case "$wait" in ''|*[!0-9]*) echo "--wait must be a whole number of minutes" >&2; exit 2 ;; esac

if [ "$remove" -eq 1 ]; then
  if [ "$dry" -eq 1 ]; then echo "would disable and remove $path"; exit 0; fi
  sudo systemctl disable "$unit" 2>/dev/null || true
  sudo rm -f "$path"
  sudo systemctl daemon-reload
  evdir="$(dirname "$file")"; mkdir -p "$evdir"
  printf '{"time":"%s","kind":"remove","feature":"wake","detail":"wake service removed"}\n' "$(date -Iseconds)" >> "$evdir/events.jsonl"
  echo "removed $unit"
  exit 0
fi

# systemd and cron need absolute paths.
[ -d "$dir" ] && dir="$(cd "$dir" && pwd)"
bin="$dir/obdx-linux-amd64"
evdir="$(dirname "$file")"
flock_bin="$(command -v flock || true)"
[ -n "$flock_bin" ] || { echo "flock not found (sudo apt install util-linux)" >&2; exit 1; }
[ -x "$bin" ] || { echo "not found or not executable: $bin (build it, or pass --dir)" >&2; exit 1; }

runlog_arg=""
[ "$runlog" -eq 1 ] && runlog_arg=" -runlog $(dirname "$file")/startup-runs.log"

content="[Unit]
Description=obdx cold-start tracker after resume
After=suspend.target hibernate.target hybrid-sleep.target suspend-then-hibernate.target

[Service]
Type=simple
User=$USER
SyslogIdentifier=obdx-resume
# Give Bluetooth a few seconds to come back after resume.
ExecStartPre=/bin/sleep 8
# flock -w 60: wait up to a minute for any cron run to finish, then give up.
ExecStart=$flock_bin -w 60 /tmp/obdx.lock $bin -startup -quiet -coldonly -trigger wake -wait $wait -file $file$runlog_arg

[Install]
WantedBy=suspend.target hibernate.target hybrid-sleep.target suspend-then-hibernate.target
"

if [ "$dry" -eq 1 ]; then
  echo "--- $path ---"
  printf '%s' "$content"
  exit 0
fi

command -v systemctl >/dev/null || { echo "systemctl not found" >&2; exit 1; }
mkdir -p "$(dirname "$file")"
printf '%s' "$content" | sudo tee "$path" >/dev/null
sudo systemctl daemon-reload
sudo systemctl enable "$unit"
printf '{"time":"%s","kind":"install","feature":"wake","detail":"wait %s min"}\n' "$(date -Iseconds)" "$wait" >> "$evdir/events.jsonl"
echo "installed $unit (runs after each resume). Logs: journalctl -u obdx-resume --since today"
