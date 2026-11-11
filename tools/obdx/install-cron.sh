#!/usr/bin/env bash
# Set up the scheduled obdx runs on the host. Two parts:
#   1. a cron entry that runs `obdx -snapshot` every few minutes;
#   2. a systemd service that runs the cold-start tracker (`obdx -startup`) each
#      time the laptop wakes from sleep (via install-wake.sh; needs sudo).
#
# Usage: install-cron.sh [--dir DIR] [--every MIN] [--file JSONL] [--wait MIN]
#                        [--no-wake] [--no-runlog] [--dry-run] [--remove]
#   --dir DIR    where obdx-linux-amd64 lives (default ~/develop/clients/GreatEnough/deliverd/dist)
#   --every MIN  cron runs every MIN minutes (default 10)
#   --file PATH  snapshot file (default ~/.local/share/obdx/snapshots.jsonl);
#                the cold-start file goes next to it as startups.jsonl
#   --wait MIN   after a wake, wait this many minutes for the car to start (default 5)
#   --no-wake    install only the cron entry, skip the wake service
#   --no-runlog  do not keep the verbose cold-start run history (startup-runs.log)
#   --dry-run    print what would be installed, change nothing
#   --remove     remove both the cron entry and the wake service
# Safe to re-run: it replaces its own entries (cron line marked "# obdx-snapshot")
# and leaves every other crontab line alone.
set -euo pipefail

dir="$HOME/develop/clients/GreatEnough/deliverd/dist"
every=10
file="$HOME/.local/share/obdx/snapshots.jsonl"
wait=5
wake=1
runlog=1
dry=0
remove=0
marker="# obdx-snapshot"

while [ $# -gt 0 ]; do
  case "$1" in
    --dir)     dir="${2:?--dir needs a value}"; shift 2 ;;
    --every)   every="${2:?--every needs a value}"; shift 2 ;;
    --file)    file="${2:?--file needs a value}"; shift 2 ;;
    --wait)    wait="${2:?--wait needs a value}"; shift 2 ;;
    --no-wake) wake=0; shift ;;
    --no-runlog) runlog=0; shift ;;
    --dry-run) dry=1; shift ;;
    --remove)  remove=1; shift ;;
    -h|--help) sed -n '2,21p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done

case "$every" in ''|*[!0-9]*) echo "--every must be a whole number of minutes" >&2; exit 2 ;; esac
if [ "$every" -lt 1 ] || [ "$every" -gt 59 ]; then
  echo "--every must be between 1 and 59" >&2; exit 2
fi

# systemd and cron need absolute paths.
[ -d "$dir" ] && dir="$(cd "$dir" && pwd)"
bin="$dir/obdx-linux-amd64"
logdir="$(dirname "$file")"
log="$logdir/cron.log"
evdir="$logdir"

# Append one install/remove record to events.jsonl (read by obdx-tui).
log_event() { # kind feature detail
  mkdir -p "$evdir"
  printf '{"time":"%s","kind":"%s","feature":"%s","detail":"%s"}\n' "$(date -Iseconds)" "$1" "$2" "$3" >> "$evdir/events.jsonl"
}
here="$(cd "$(dirname "$0")" && pwd)"

# Wake service: passes the same binary folder; startups.jsonl sits beside the snapshots file.
wake_args=(--dir "$dir" --wait "$wait" --file "$logdir/startups.jsonl")
[ "$runlog" -eq 0 ] && wake_args+=(--no-runlog)
[ "$dry" -eq 1 ] && wake_args+=(--dry-run)

command -v crontab >/dev/null || { echo "crontab not found (sudo apt install cron)" >&2; exit 1; }

# Current crontab minus any earlier obdx entry (a missing crontab is fine).
current="$( (crontab -l 2>/dev/null || true) | grep -vF "$marker" || true)"

if [ "$remove" -eq 1 ]; then
  new="$current"
  action="removed"
else
  command -v flock >/dev/null || { echo "flock not found (sudo apt install util-linux)" >&2; exit 1; }
  [ -x "$bin" ] || { echo "not found or not executable: $bin (build it, or pass --dir)" >&2; exit 1; }
  # cron does not expand ~, so everything below is an absolute path.
  line="*/$every * * * * flock -n /tmp/obdx.lock $bin -snapshot -quiet -trigger cron -file $file >> $log 2>&1 $marker"
  new="$(printf '%s\n%s' "$current" "$line" | sed '/^$/d')"
  action="installed"
fi

if [ "$dry" -eq 1 ]; then
  echo "--- crontab that would be installed ---"
  printf '%s\n' "$new"
else
  mkdir -p "$logdir"
  printf '%s\n' "$new" | crontab -
  if [ "$remove" -eq 1 ]; then log_event remove cron "cron entry removed"; else log_event install cron "every $every min"; fi
  echo "$action. Current obdx entry:"
  (crontab -l | grep -F "$marker") || echo "(none)"
  if [ "$remove" -eq 0 ]; then
    echo "snapshots: $file"
    echo "cron log:  $log (check it after the first run)"
  fi
fi

if [ "$wake" -eq 1 ]; then
  echo
  if [ "$remove" -eq 1 ]; then
    "$here/install-wake.sh" "${wake_args[@]}" --remove
  else
    echo "Wake service (cold-start tracker after resume); this step asks for sudo:"
    "$here/install-wake.sh" "${wake_args[@]}"
  fi
fi
