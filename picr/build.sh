#!/usr/bin/env bash
# Build a static picr executable for Linux with the Go toolchain in this dev environment
# (the dev container has Go and the module cache). Use ./build-docker.sh instead on a
# machine that has Docker but not Go.
#
# Usage: ./build.sh [amd64|arm64]     (default: amd64)
# Output: ../dist/picr-linux-<arch>
# The release flag (-X main.release=true) makes the program use real data; anything else uses picr/devdata (devmode.go).
set -euo pipefail

arch="${1:-amd64}"
case "$arch" in
  amd64|arm64) ;;
  *) echo "usage: $0 [amd64|arm64]" >&2; exit 2 ;;
esac

command -v go >/dev/null || { echo "go is not installed or not on PATH (use ./build-docker.sh)" >&2; exit 1; }

cd "$(dirname "$0")"
mkdir -p ../dist
out="../dist/picr-linux-${arch}"

# CGO off gives a static binary with no libc dependency; -s -w strips debug info.
# The ZIP table and time zone data are embedded, so nothing else needs installing.
# Cross-compiling needs no emulation: GOARCH picks the target.
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
  go build -buildvcs=false -trimpath -ldflags='-s -w -X main.release=true' -o "$out" .

echo "built ${out} ($(du -h "$out" | cut -f1)) with $(go version | awk '{print $3}')"
