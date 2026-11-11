#!/usr/bin/env bash
# Build a static obdx executable for Linux (Ubuntu, Debian, ...).
# Usage: ./build.sh [amd64|arm64]
# Output: ../../dist/obdx-linux-<arch> (the tool), obdx-tui-linux-<arch> (the dashboard) and coolmon-linux-<arch> (cooling monitor)
set -euo pipefail
arch="${1:-amd64}"
case "$arch" in amd64|arm64) ;; *) echo "usage: $0 [amd64|arm64]" >&2; exit 2 ;; esac
cd "$(dirname "$0")"
out="../../dist/obdx-linux-${arch}"
tui="../../dist/obdx-tui-linux-${arch}"
cool="../../dist/coolmon-linux-${arch}"
mkdir -p ../../dist
build_time="$(date -u +'%Y-%m-%dT%H:%M:%SZ')"
# tinygo.org/x/bluetooth talks to BlueZ over D-Bus in pure Go, so CGO stays off.
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w -X 'main.buildTime=${build_time}'" -o "$out" .
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$tui" ./cmd/obdx-tui
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$cool" ./cmd/coolmon
echo "built $out ($(du -h "$out" | cut -f1)) $tui ($(du -h "$tui" | cut -f1)) and $cool ($(du -h "$cool" | cut -f1)) at ${build_time}"
