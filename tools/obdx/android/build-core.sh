#!/usr/bin/env bash
# build-core.sh: builds the Go core (tools/obdx/mobile) into logger/libs/obdx-core.aar for the phone (arm64).
# Gradle runs it by itself (the buildCore task) whenever the Go source changed, so you rarely need to; run it by hand to
# rebuild the core alone.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
cd "$here/.."
# max-page-size=16384: the Pixel 10 (and Android 15+ devices generally) use 16 KB memory pages and refuse
# a library whose LOAD segments are aligned to 4 KB. NDK r27 links with 4 KB unless asked.
# The stamp (source hash, commit, time) is linked into the core: mobile.Build() reports it, the app shows it and each
# recording starts with a "build" marker carrying it. See core-stamp.sh.
export PATH="$PATH:$(go env GOPATH)/bin"
gomobile bind -target=android/arm64 -androidapi 33 -ldflags="-extldflags=-Wl,-z,max-page-size=16384 $("$here/core-stamp.sh" --ldflags)" \
  -o "$here/logger/libs/obdx-core.aar" ./mobile
echo "built $here/logger/libs/obdx-core.aar ($("$here/core-stamp.sh"))"
