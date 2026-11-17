#!/usr/bin/env bash
# Install (or remove) the recorder as a systemd USER service, so `obdx -record` runs in the
# background whenever you are logged in, restarts if it dies, and needs no sudo.
#
# Usage: install-recorder.sh [--dir DIR] [--dbdir DIR] [--linger] [--dry-run] [--remove]
#   --dir DIR     where obdx-linux-amd64 lives (default ~/develop/clients/GreatEnough/deliverd/dist)
#   --dbdir DIR   the recorder's database folder (default ~/.local/share/obdx/db, the recorder's own default)
#   --linger      also start it at boot without a login (loginctl enable-linger; asks for sudo). Without
#                 it the service runs while you are logged in, which is when the laptop is in use anyway.
#   --dry-run     print the unit file, change nothing
#   --remove      stop, disable and delete the service
#
# What it runs: obdx -record -plain -trigger service. The recorder watches the bus without sending
# anything while the car sleeps, searches for the adapter on a back-off, and handles laptop sleep and wake
# itself (see DATA-STORE.md). It exits 1 when another obdx run holds /tmp/obdx.lock (a manual
# `obdx -record` with its live screen, or an experiment), and the service tries again every 30 s, so it
# takes over again by itself when that run ends. Logs go to the journal:
#   journalctl --user -u obdx-recorder --since today
# To use the live screen with marks, stop the service first: systemctl --user stop obdx-recorder
# (start it again afterwards). Running this script again replaces the unit and restarts the service, which
# is how to change --dbdir or --dir later. The old cron snapshot and wake service are not touched; they stand down
# while the recorder holds the lock.
set -euo pipefail

dir="$HOME/develop/clients/GreatEnough/deliverd/dist"
dbdir=""
linger=0
dry=0
remove=0
unit="obdx-recorder"
udir="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
path="$udir/$unit.service"
evdir="$HOME/.local/share/obdx"

while [ $# -gt 0 ]; do
  case "$1" in
    --dir)     dir="${2:?--dir needs a value}"; shift 2 ;;
    --dbdir)   dbdir="${2:?--dbdir needs a value}"; shift 2 ;;
    --linger)  linger=1; shift ;;
    --dry-run) dry=1; shift ;;
    --remove)  remove=1; shift ;;
    -h|--help) sed -n '2,22p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done

event() { # kind detail
  mkdir -p "$evdir"
  printf '{"time":"%s","kind":"%s","feature":"recorder","detail":"%s"}\n' "$(date -Iseconds)" "$1" "$2" >> "$evdir/events.jsonl"
}

if [ "$remove" -eq 1 ]; then
  if [ "$dry" -eq 1 ]; then echo "would stop, disable and remove $path"; exit 0; fi
  systemctl --user disable --now "$unit" 2>/dev/null || true
  rm -f "$path"
  systemctl --user daemon-reload
  event remove "recorder service removed"
  echo "removed $unit"
  exit 0
fi

# systemd needs absolute paths.
[ -d "$dir" ] && dir="$(cd "$dir" && pwd)"
bin="$dir/obdx-linux-amd64"
[ -x "$bin" ] || { echo "not found or not executable: $bin (build it, or pass --dir)" >&2; exit 1; }
dbarg=""
if [ -n "$dbdir" ]; then
  mkdir -p "$dbdir" 2>/dev/null || true
  [ -d "$dbdir" ] && dbdir="$(cd "$dbdir" && pwd)"
  dbarg=" -dbdir $dbdir"
fi

content="[Unit]
Description=obdx recorder (reads the car through the Bluetooth OBD adapter into a database)

[Service]
Type=simple
SyslogIdentifier=obdx-recorder
ExecStart=$bin -record -plain -trigger service$dbarg
# A stop (Ctrl-C equivalent) is a clean exit and is not restarted. Exit 1 means another obdx run holds
# the adapter lock: try again in 30 s, so the recorder returns by itself when that run ends.
Restart=on-failure
RestartSec=30
StartLimitIntervalSec=0
TimeoutStopSec=20

[Install]
WantedBy=default.target
"

if [ "$dry" -eq 1 ]; then
  echo "--- $path ---"
  printf '%s' "$content"
  [ "$linger" -eq 1 ] && echo "--- would also run: sudo loginctl enable-linger $USER ---"
  exit 0
fi

command -v systemctl >/dev/null || { echo "systemctl not found" >&2; exit 1; }
mkdir -p "$udir"
printf '%s' "$content" > "$path"
systemctl --user daemon-reload
systemctl --user enable "$unit"
systemctl --user restart "$unit" # a plain "enable --now" would leave an already-running service on its old settings
if [ "$linger" -eq 1 ]; then
  sudo loginctl enable-linger "$USER"
fi
event install "user service; db ${dbdir:-default}"
echo "installed and started $unit. Logs: journalctl --user -u obdx-recorder --since today"
echo "Status: systemctl --user status obdx-recorder    Live view: obdx-tui (tab 6)"
echo "For the live screen with marks: systemctl --user stop obdx-recorder, then run obdx -record, then start the service again."
