#!/usr/bin/env bash
# Build a static loadcheck executable for Linux (Debian and other distros).
#
# Usage: ./build.sh [amd64|arm64]     (default: amd64)
# Output: ../dist/loadcheck-linux-<arch>
set -euo pipefail

arch="${1:-amd64}"
case "$arch" in
  amd64|arm64) ;;
  *) echo "usage: $0 [amd64|arm64]" >&2; exit 2 ;;
esac

cd "$(dirname "$0")"
out="../dist/loadcheck-linux-${arch}"
mkdir -p ../dist

# CGO off gives a static binary with no libc dependency; -s -w strips debug
# info. The build time (UTC, RFC 3339) is stamped in; the program shows it in
# the local time zone on the main screen and in help. The release flag makes the program use real saved loads;
# anything else uses loadcheck/devdata (devmode.go).
build_time="$(date -u +'%Y-%m-%dT%H:%M:%SZ')"
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
  go build -trimpath -ldflags="-s -w -X 'main.buildTime=${build_time}' -X main.release=true" -o "$out" .

echo "built $out ($(du -h "$out" | cut -f1)) at ${build_time}"
