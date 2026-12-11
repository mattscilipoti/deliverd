#!/usr/bin/env bash
# pull-phone-log.sh: copies the logger's autostart.log from the phone to tools/obdx/archive/phone/autostart.log (gitignored, host data,
# not part of the repo) so it can be read without pasting. Needs the phone on USB (or ADB_SERVER_SOCKET pointing at the host's adb).
# The file is replaced each time (the app cuts it to its newest half past 200 KB); the copy is the whole file as it is now.
#   ./pull-phone-log.sh
# Exit: 0 copied, 1 the app has no log yet, 2 cannot reach the phone.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
out="$here/../archive/phone"
command -v adb >/dev/null || { echo "pull-phone-log: adb not found"; exit 2; }
[ "$(adb get-state 2>/dev/null)" = "device" ] || { echo "pull-phone-log: no phone reachable (adb says: $(adb get-state 2>&1 | head -1))"; exit 2; }
mkdir -p "$out"
tmp="$out/.autostart.log.new"
if ! adb shell run-as obdx.logger cat files/autostart.log 2>/dev/null | tr -d '\r' > "$tmp" || [ ! -s "$tmp" ]; then
  rm -f "$tmp"; echo "pull-phone-log: the app has no autostart.log yet (not installed, or nothing has happened)"; exit 1
fi
mv "$tmp" "$out/autostart.log"
echo "copied $(wc -l < "$out/autostart.log") lines to $out/autostart.log"
echo "last: $(tail -1 "$out/autostart.log")"
