#!/usr/bin/env bash
# build-core.sh: builds the Go side (triplog/phone) into app/libs/triplog-core.aar for the phone (arm64).
# Run it after changing Go code (here or in triplog/core); then ./gradlew :app:assembleDebug.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
cd "$here/.."
# max-page-size=16384: the Pixel 10 (Android 15+) uses 16 KB memory pages and warns about a library whose LOAD
# segments are aligned to 4 KB. NDK r27 links with 4 KB unless asked. (Same flag as the obdx logger's build.)
mkdir -p "$here/app/libs" # absent in a fresh checkout (the .aar is not committed)
# -trimpath and an empty build id make the same source give the same library (install.sh skips an unchanged app).
gomobile bind -target=android/arm64 -androidapi 33 -trimpath -ldflags='-buildid= -extldflags=-Wl,-z,max-page-size=16384' -o "$here/app/libs/triplog-core.aar" .
echo "built $here/app/libs/triplog-core.aar"
