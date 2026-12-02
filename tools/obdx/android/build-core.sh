#!/usr/bin/env bash
# build-core.sh: builds the Go core (tools/obdx/mobile) into logger/libs/obdx-core.aar for the phone (arm64).
# Run it from anywhere after changing Go code; then build the app with ./gradlew :logger:assembleDebug.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
cd "$here/.."
# max-page-size=16384: the Pixel 10 (and Android 15+ devices generally) use 16 KB memory pages and refuse
# a library whose LOAD segments are aligned to 4 KB. NDK r27 links with 4 KB unless asked.
gomobile bind -target=android/arm64 -androidapi 33 -ldflags='-extldflags=-Wl,-z,max-page-size=16384' \
  -o "$here/logger/libs/obdx-core.aar" ./mobile
echo "built $here/logger/libs/obdx-core.aar"
