#!/usr/bin/env bash
# Build a static picr executable for Linux (Ubuntu, Debian and other distros),
# compiled inside the official golang Docker image, so Go need not be installed.
# For a machine outside the dev environment that has Docker but not Go; in the dev
# environment use ./build.sh, which uses the Go toolchain already there.
#
# Usage: ./build-docker.sh [amd64|arm64]     (default: amd64)
# Output: ../dist/picr-linux-<arch>
set -euo pipefail

arch="${1:-amd64}"
case "$arch" in
  amd64|arm64) ;;
  *) echo "usage: $0 [amd64|arm64]" >&2; exit 2 ;;
esac

command -v docker >/dev/null || { echo "docker is not installed or not on PATH" >&2; exit 1; }

cd "$(dirname "$0")"
mkdir -p ../dist
# The image tag follows go.mod's Go version (e.g. 1.27.3); override with GO_IMAGE.
gover="$(awk '/^go /{print $2; exit}' go.mod)"
image="${GO_IMAGE:-golang:${gover}}"
out="picr-linux-${arch}"

# CGO off gives a static binary with no libc dependency; -s -w strips debug info.
# The ZIP table and time zone data are embedded, so nothing else needs installing.
# Cross-compiling needs no emulation: GOARCH picks the target. Files written by the
# container are chowned back to the caller.
docker run --rm \
  -v "$PWD/..:/src" -w /src/picr \
  -e CGO_ENABLED=0 -e GOOS=linux -e GOARCH="$arch" \
  -e GOFLAGS=-buildvcs=false -e GOCACHE=/tmp/gocache -e GOMODCACHE=/tmp/gomod \
  "$image" \
  sh -c "go build -trimpath -ldflags='-s -w -X main.release=true' -o /src/dist/${out} . && chown $(id -u):$(id -g) /src/dist/${out}"

echo "built ../dist/${out} ($(du -h "../dist/${out}" | cut -f1)) with ${image}"
