#!/usr/bin/env bash
# install.sh: installs the built APKs on the Pixel with adb. Run it on the HOST (the phone on USB, USB debugging on),
# from triplog/phone, after ./build.sh --logger in the container. It builds nothing.
#   ./install.sh              triplog and the obdx logger
#   ./install.sh --triplog    triplog only
#   ./install.sh --logger     the obdx logger only
# adb install -r keeps each app's data. A running logger is stopped by the install: start it again afterwards.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
triplog_apk="$here/android/app/build/outputs/apk/debug/app-debug.apk"
logger_apk="$here/../../tools/obdx/android/logger/build/outputs/apk/debug/logger-debug.apk"
want_triplog=1; want_logger=1
case "${1:-}" in
  --triplog) want_logger=0 ;;
  --logger) want_triplog=0 ;;
  "") ;;
  *) echo "install.sh: unknown option $1 (--triplog or --logger)"; exit 2 ;;
esac
command -v adb >/dev/null || { echo "install.sh: adb not found. Run this on the host, not in the devcontainer."; exit 1; }
state="$(adb get-state 2>/dev/null)"
[ "$state" = "device" ] || { echo "install.sh: no phone on USB (adb says: ${state:-nothing}). Plug it in, allow USB debugging."; exit 1; }
fail=0
install() {  # name apk
  if [ ! -f "$2" ]; then echo "$1: no APK at $2 (build it in the container: ./build.sh --logger)"; fail=1; return; fi
  echo "== $1  ($(date -r "$2" '+built %Y-%m-%d %H:%M'))"
  adb install -r "$2" || fail=1
}
[ "$want_triplog" = 1 ] && install triplog "$triplog_apk"
[ "$want_logger" = 1 ] && install "obdx logger" "$logger_apk"
[ "$fail" = 0 ] && echo "done." || { echo "something failed (above)."; exit 1; }
