#!/usr/bin/env bash
# install-pixel-debug.sh: installs the debug APK that was built in the dev container onto the Pixel. Run it on the HOST with the phone on USB.
#   The build is done in the container (./gradlew -q :logger:assembleDebug from this folder); this only installs what that made, then checks
#   the phone runs the current Go source (check-installed.sh). Installing over the old app (adb install -r) keeps its data and ends it if it is
#   running, so a recording in progress would be cut off without a clean stop: the script reads the service's notification text, says which state
#   the recorder is in (recording, on between sessions, or only waiting for the VIN) and asks first unless nothing is recorded or running.
#     ./install-pixel-debug.sh            install
#     ./install-pixel-debug.sh --dry-run  say what it would do, change nothing
#     ./install-pixel-debug.sh --yes      do not ask, even if the recorder is running
# Exit: 0 installed (or dry run), 1 refused or failed, 2 cannot reach the phone or no APK.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
apk="$here/logger/build/outputs/apk/debug/logger-debug.apk"
gen="$here/logger/build/generated/source/buildConfig/debug/obdx/logger/BuildConfig.java"
dry=0; yes=0
for a in "$@"; do case "$a" in --dry-run) dry=1;; --yes) yes=1;; *) echo "unknown option $a (--dry-run, --yes)"; exit 2;; esac; done

command -v adb >/dev/null || { echo "install: adb not found (run this on the host, not in the container)"; exit 2; }
state="$(adb get-state 2>/dev/null)"
[ "$state" = "device" ] || { echo "install: no phone on USB (adb says: ${state:-nothing}). Plug it in and allow USB debugging."; exit 2; }
[ -f "$apk" ] || { echo "install: no APK at $apk. Build it first, in the dev container: ./gradlew -q :logger:assembleDebug (from tools/obdx/android)"; exit 2; }

built="$(sed -n 's/.*APP_BUILT = "\(.*\)";.*/\1/p' "$gen" 2>/dev/null | head -1)"
age=$(( $(date +%s) - $(stat -c %Y "$apk") ))
echo "APK:       $apk ($(( $(stat -c %s "$apk") / 1024 )) KB, built $((age / 60)) min ago, app build time ${built:-unknown} UTC)"
now="$(adb shell dumpsys package obdx.logger 2>/dev/null | tr -d '\r' | sed -n 's/^ *versionName=//p' | head -1)"
echo "on phone:  ${now:-not installed} (last updated $(adb shell dumpsys package obdx.logger 2>/dev/null | tr -d '\r' | sed -n 's/^ *lastUpdateTime=//p' | head -1))"

# Is the recorder service alive, and what is it doing? A live service is not the same as a recording: after the adapter appears the service
# waits up to ~2.7 minutes for the car's VIN, with nothing recorded. The service's notification text (set from its status) says which.
if adb shell dumpsys activity services obdx.logger 2>/dev/null | grep -q "RecorderService"; then
  text="$(adb shell dumpsys notification --noredact 2>/dev/null | tr -d '\r' | awk '
    /NotificationRecord\(/ { mine = ($0 ~ /pkg=obdx\.logger /) }
    mine && /android\.text=/ { sub(/.*android\.text=[A-Za-z]* \(/, ""); sub(/\)$/, ""); print; exit }')"
  ask=1
  case "$text" in
    *RECORDING*)
      echo "recorder:  RECORDING now ($text). Installing ends it without a clean stop: press Stop in the app first." ;;
    on,*)
      echo "recorder:  on, not recording at this moment ($text), but a run is in progress: installing ends it without a clean stop. Press Stop in the app first." ;;
    "")
      echo "recorder:  the service is alive but its state could not be read: treating it as recording. Press Stop in the app first." ;;
    *)
      echo "recorder:  waiting, nothing recorded and no run in progress (\"$text\"; usually waiting for the car's VIN). Safe to install; the wait ends."
      ask=0 ;;
  esac
  if [ "$ask" = 1 ] && [ "$yes" = 0 ] && [ "$dry" = 0 ]; then
    read -r -p "install anyway? [y/N] " ok; [ "$ok" = y ] || [ "$ok" = Y ] || { echo "not installed."; exit 1; }
  fi
else
  echo "recorder:  not running"
fi

if [ "$dry" = 1 ]; then echo "dry run: would run: adb install -r $apk"; exit 0; fi
out="$(adb install -r "$apk" 2>&1)"; rc=$?
echo "$out"
if [ $rc -ne 0 ] || ! echo "$out" | grep -q Success; then
  case "$out" in
    *UPDATE_INCOMPATIBLE*|*signatures*) echo "the app on the phone was signed with a different key. Uninstalling would delete its recordings: pull them first (see README), then decide.";;
  esac
  echo "install failed."; exit 1
fi
echo "installed. Open the app: the \"app: built\" line should read ${built:-the time above} (UTC)."
"$here/check-installed.sh" || true
