#!/usr/bin/env bash
# core-stamp.sh: says which obdx source the phone's Go core is (or would be) built from.
#   core-stamp.sh --files   the source files the core is built from (the obdx packages that ./mobile imports for
#                           android/arm64, plus go.mod and go.sum), one per line, relative to tools/obdx
#   core-stamp.sh --hash    an 8-character hash of those files' contents: the core's identity. A change to any
#                           other part of obdx (coolmon, the terminal screens) does not change it.
#   core-stamp.sh           the hash, the git commit (with +dirty when tools/obdx has uncommitted changes) and the time
#   core-stamp.sh --ldflags  the -X flags build-core.sh gives the Go linker, so the core can report its own stamp
# The Gradle build (logger/build.gradle.kts) uses --files as the inputs of its buildCore task and --hash in the app's
# versionName; check-installed.sh compares that versionName with the working tree.
set -euo pipefail
export PATH="$PATH:$(go env GOPATH)/bin"
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
files() {
  { GOOS=android GOARCH=arm64 go list -deps \
      -f '{{if and (not .Standard) .Module}}{{if eq .Module.Path "obdx"}}{{range .GoFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}{{end}}{{end}}' ./mobile
    echo "$root/go.mod"; echo "$root/go.sum"; } | sed "s|^$root/||" | LC_ALL=C sort -u
}
hash() { files | while read -r f; do sha256sum "$f"; done | sha256sum | cut -c1-8; }
commit() {
  local c; c="$(git -C "$root" rev-parse --short HEAD 2>/dev/null || echo nogit)"
  if [ -n "$(git -C "$root" status --porcelain -- . ':!android' 2>/dev/null)" ]; then c="$c+dirty"; fi
  echo "$c"
}
case "${1:-}" in
  --files) files ;;
  --hash) hash ;;
  --ldflags) echo "-X obdx/mobile.buildSrc=$(hash) -X obdx/mobile.buildCommit=$(commit) -X obdx/mobile.buildTime=$(date -u +%Y-%m-%dT%H:%M:%SZ)" ;;
  "") echo "src $(hash), commit $(commit), $(date -u +%Y-%m-%dT%H:%M:%SZ)" ;;
  *) echo "usage: core-stamp.sh [--files|--hash|--ldflags]" >&2; exit 2 ;;
esac
