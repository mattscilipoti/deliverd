#!/usr/bin/env bash
# Build the obdx programs whose source changed since they were last built.
#
# Usage: ./build.sh [-f] [-n] [amd64|arm64]
#   -f   rebuild everything, changed or not
#   -n   say what would be built, and build nothing
#
# Programs (static executables for Linux, in ../../dist/):
#   obdx-linux-<arch>        the tool (recorder, probes, experiments)
#   obdx-tui-linux-<arch>    the dashboard
#   coolmon-linux-<arch>     the cooling monitor
# Each is rebuilt when a hash of its source differs from the one recorded at its last successful build, or when
# its binary is missing. The source is every non-test .go file of the program's package and of the packages in
# this module that it imports (so a change to units/ rebuilds all three, and a change to cmd/coolmon only
# coolmon), plus go.mod, go.sum and this script. Hashes live in ../../dist/.stamps/obdx-<program>-<arch>.
# tinygo.org/x/bluetooth talks to BlueZ over D-Bus in pure Go, so CGO stays off.
set -euo pipefail
cd "$(dirname "$0")"

usage() { echo "usage: $0 [-f] [-n] [amd64|arm64]" >&2; exit 2; }
force=0
dry=0
while [[ "${1:-}" == -* ]]; do
  case "$1" in
    -f) force=1 ;;
    -n) dry=1 ;;
    *) usage ;;
  esac
  shift
done
arch="${1:-amd64}"
case "$arch" in amd64|arm64) ;; *) usage ;; esac

dist=../../dist
stamps=$dist/.stamps
mkdir -p "$stamps"

sha() { if command -v sha256sum >/dev/null 2>&1; then sha256sum; else shasum -a 256; fi; }

# source_hash PKG : one hash over the program's own source files and those of its in-module dependencies.
source_hash() {
  {
    go list -deps -f '{{if and (not .Standard) .Module}}{{if .Module.Main}}{{.Dir}} {{join .GoFiles " "}}{{end}}{{end}}' "$1" |
      while read -r dir files; do
        for f in $files; do echo "$dir/$f"; done
      done
    echo "$PWD/go.mod"; echo "$PWD/go.sum"; echo "$PWD/build.sh"
  } | LC_ALL=C sort -u | while read -r f; do
    printf '%s %s\n' "$(sha < "$f" | cut -d' ' -f1)" "${f#"$PWD"/}"
  done | sha | cut -d' ' -f1
}

build_time="$(date -u +'%Y-%m-%dT%H:%M:%SZ')"
built=0
would=0
current=0
# name  package  extra ldflags
rel="-X 'obdx/events.release=true'" # a build.sh build uses the real data folder; go run uses devdata/
for spec in "obdx|.|-X 'main.buildTime=${build_time}'" "obdx-tui|./cmd/obdx-tui|" "coolmon|./cmd/coolmon|"; do
  IFS='|' read -r name pkg extra <<< "$spec"
  hash="$(source_hash "$pkg")"
  stamp="$stamps/obdx-$name-$arch"
  binary="$dist/$name-linux-$arch"

  reason=""
  if [[ $force -eq 1 ]]; then reason="forced"
  elif [[ ! -f "$binary" ]]; then reason="no binary yet"
  elif [[ ! -f "$stamp" ]]; then reason="never built by this script"
  elif [[ "$(cat "$stamp")" != "$hash" ]]; then reason="source changed"
  fi

  if [[ -z "$reason" ]]; then
    echo "up to date: $name"
    current=$((current + 1))
    continue
  fi
  if [[ $dry -eq 1 ]]; then
    echo "would build: $name ($reason)"
    would=$((would + 1))
    continue
  fi
  mkdir -p "$dist"
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w $rel $extra" -o "$binary" "$pkg"
  echo "$hash" > "$stamp" # only reached when the build succeeded
  echo "built $name ($reason): $binary ($(du -h "$binary" | cut -f1))"
  built=$((built + 1))
done
if [[ $dry -eq 1 ]]; then
  echo "obdx: would build $would, up to date $current"
else
  echo "obdx: built $built, up to date $current"
fi
