#!/usr/bin/env bash
# Build a static triplog executable for Linux. SQLite is modernc.org/sqlite (pure Go), so CGO stays off.
# Usage: ./build.sh [amd64|arm64]   Output: ../../dist/triplog-linux-<arch>
set -euo pipefail
arch="${1:-amd64}"
case "$arch" in amd64|arm64) ;; *) echo "usage: $0 [amd64|arm64]" >&2; exit 2 ;; esac
cd "$(dirname "$0")"
out="../../dist/triplog-linux-${arch}"
mkdir -p ../../dist
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w -X triplog/core.release=true" -o "$out" .
echo "built $out ($(du -h "$out" | cut -f1))"
