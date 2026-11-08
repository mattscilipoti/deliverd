#!/usr/bin/env bash
# Build a static obdx executable for Linux (Ubuntu, Debian, ...).
# Usage: ./build.sh [amd64|arm64]   Output: ../../dist/obdx-linux-<arch>
set -euo pipefail
arch="${1:-amd64}"
case "$arch" in amd64|arm64) ;; *) echo "usage: $0 [amd64|arm64]" >&2; exit 2 ;; esac
cd "$(dirname "$0")"
out="../../dist/obdx-linux-${arch}"
mkdir -p ../../dist
# tinygo.org/x/bluetooth talks to BlueZ over D-Bus in pure Go, so CGO stays off.
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$out" .
echo "built $out ($(du -h "$out" | cut -f1))"
