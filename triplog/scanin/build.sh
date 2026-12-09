#!/usr/bin/env bash
# Build a static scanin executable for Linux (pure Go, CGO off). The web page is embedded.
# Usage: ./build.sh [amd64|arm64]   Output: ../../dist/scanin-linux-<arch>
set -euo pipefail
arch="${1:-amd64}"
case "$arch" in amd64|arm64) ;; *) echo "usage: $0 [amd64|arm64]" >&2; exit 2 ;; esac
cd "$(dirname "$0")"
out="../../dist/scanin-linux-${arch}"
mkdir -p ../../dist
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w -X triplog/core.release=true" -o "$out" .
echo "built $out ($(du -h "$out" | cut -f1))"
