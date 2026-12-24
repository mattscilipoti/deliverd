#!/usr/bin/env bash
# build.sh: builds the triplog phone app (the Pixel app) from triplog/phone: Go tests, the Go core (.aar), then the APK.
#   ./build.sh              tests + core + the production APK (triplog.phone, the real app), and the dev APK beside it
#   ./build.sh --no-test    skip the Go tests
#   ./build.sh --no-dev     skip the dev APK (triplog.phone.dev: installs next to the real app, with its own data; install.sh installs it by default)
#   ./build.sh --logger     also build the obdx logger APK (the odometer provider and VIN/garage live there)
#   ./build.sh --install    after building, adb install -r the APK(s) (only works where adb sees the phone: the host,
#                           not the devcontainer); the build itself works in the container
# Prints where the APK is and the command to install it. The core is rebuilt every time (gomobile is quick, and a stale
# core is the usual reason a change "did nothing").
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
test=1; logger=0; install=0; dev=1
for a in "$@"; do
  case "$a" in
    --no-test) test=0 ;;
    --logger) logger=1 ;;
    --no-dev) dev=0 ;;
    --install) install=1 ;;
    -h|--help) sed -n '2,10p' "$0"; exit 0 ;;
    *) echo "build.sh: unknown option $a (see --help)"; exit 2 ;;
  esac
done
if [ "$test" = 1 ]; then
  echo "== go test (triplog/phone)"
  (cd "$here" && go test ./...)
fi
echo "== core (gomobile)"
"$here/android/build-core.sh"
echo "== triplog APK"
(cd "$here/android" && ./gradlew --offline :app:assembleDebug)
apk="$here/android/app/build/outputs/apk/debug/app-debug.apk"
apks=("$apk")   # what --install installs: production only
devapk=""
if [ "$dev" = 1 ]; then
  echo "== triplog DEV APK (triplog.phone.dev)"
  (cd "$here/android" && ./gradlew --offline :app:assembleDev)
  devapk="$here/android/app/build/outputs/apk/dev/app-dev.apk"
fi
if [ "$logger" = 1 ]; then
  echo "== obdx logger APK"
  (cd "$here/../../tools/obdx/android" && ./gradlew --offline :logger:assembleDebug)
  apks+=("$(cd "$here/../../tools/obdx/android/logger/build/outputs/apk/debug" && pwd)/logger-debug.apk")
fi
echo
version() {  # the version stamp inside an APK, or "?"
  local aapt; aapt="$(ls "${ANDROID_HOME:-$HOME/android-sdk}"/build-tools/*/aapt2 2>/dev/null | tail -1)"
  [ -n "$aapt" ] && "$aapt" dump badging "$1" 2>/dev/null | sed -n "s/.*versionName='\([^']*\)'.*/\1/p" | head -1 || echo "?"
}
echo "built:"
for f in "${apks[@]}" ${devapk:+"$devapk"}; do echo "  $(basename "$f")  version $(version "$f")  ($(ls -l "$f" | awk '{print $5}') bytes)"; done
if [ "$install" = 1 ]; then
  command -v adb >/dev/null || { echo "install: adb not found (run with --install on the host)"; exit 1; }
  for f in "${apks[@]}"; do adb install -r "$f"; done
else
  echo "install (on the host, phone on USB):"
  for f in "${apks[@]}"; do echo "  adb install -r $(cd "$(dirname "$f")" && pwd)/$(basename "$f")"; done
  echo "or ./install.sh (the dev app by default) / ./install.sh --prod (the real app, with the logger)"
fi
