#!/usr/bin/env bash
# check-installed.sh: says whether the logger on the phone runs the current obdx Go code. Run it on the HOST (the
# phone is on its USB), before a drive: adapter-free.sh calls it too.
#   The installed app's versionName carries the hash of the Go source its core was built from ("0.1+core.<hash>");
#   core-stamp.sh --hash gives the working tree's. Different means the phone is behind (or ahead of this checkout).
# Exit: 0 current, 1 behind or ahead, 2 cannot tell (no adb, no phone, app not installed).
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
apk_dir="$here/logger/build/outputs/apk/debug"
command -v adb >/dev/null || { echo "check-installed: adb not found (run this on the host, not in the container)"; exit 2; }
state="$(adb get-state 2>/dev/null)"
[ "$state" = "device" ] || { echo "check-installed: no phone on USB (adb says: ${state:-nothing})"; exit 2; }
installed="$(adb shell dumpsys package obdx.logger 2>/dev/null | tr -d '\r' | sed -n 's/^ *versionName=//p' | head -1)"
[ -n "$installed" ] || { echo "check-installed: obdx.logger is not installed on the phone"; echo "  install: cd $apk_dir && adb install -r logger-debug.apk"; exit 2; }
have="${installed##*core.}"
want="$("$here/core-stamp.sh" --hash 2>/dev/null)" || { echo "check-installed: cannot compute the tree's stamp (needs go in the PATH; in the container: $here/core-stamp.sh --hash)"; exit 2; }
echo "phone:  core $have (versionName $installed)"
echo "source: core $want ($("$here/core-stamp.sh" | sed 's/^src [0-9a-f]*, //'))"
if [ "$have" = "$want" ]; then echo "CURRENT: the phone runs this Go source."; exit 0; fi
echo "BEHIND: the phone's core is not built from the current Go source."
echo "  1. rebuild (in the container): cd $here && ./gradlew :logger:assembleDebug   (rebuilds the core when needed)"
echo "  2. install on the host:        cd $apk_dir && adb install -r logger-debug.apk   (press Stop in the app first)"
exit 1
