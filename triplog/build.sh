#!/usr/bin/env bash
# Build every triplog program whose source changed since it was last built.
#
# Usage: ./build.sh [-f] [-n] [amd64|arm64]
#   -f   rebuild everything, changed or not
#   -n   say what would be built, and build nothing
#
# A program is any directory here with a build.sh and a go.mod, except phone (an Android app: it has no host binary and
# takes minutes, so it is built by its own script, ./phone/build.sh). It is rebuilt when a hash of its source
# differs from the one recorded at its last successful build, or when its binary is missing. The source is
# the program's own .go, go.mod, go.sum, build.sh, .html, .js and .css files (tests do not count: they do not
# change the binary), plus triplog/core and go.work when the program uses core, so a change to core rebuilds
# everything that uses it. The hashes live in ../dist/.stamps/, one file per program and architecture.
set -euo pipefail
cd "$(dirname "$0")"

force=0
dry=0
while [[ "${1:-}" == -* ]]; do
  case "$1" in
    -f) force=1 ;;
    -n) dry=1 ;;
    *) echo "usage: $0 [-f] [-n] [amd64|arm64]" >&2; exit 2 ;;
  esac
  shift
done
arch="${1:-amd64}"
case "$arch" in amd64|arm64) ;; *) echo "usage: $0 [-f] [-n] [amd64|arm64]" >&2; exit 2 ;; esac

stamps=../dist/.stamps
mkdir -p "$stamps"

sha() { if command -v sha256sum >/dev/null 2>&1; then sha256sum; else shasum -a 256; fi; }

# source_hash DIR... : one hash over the source files of the given directories (and any extra files in $extra).
source_hash() {
  {
    for d in "$@"; do
      find "$d" -type f \( -name '*.go' -o -name go.mod -o -name go.sum -o -name build.sh \
        -o -name '*.html' -o -name '*.js' -o -name '*.css' \) \
        ! -name '*_test.go' ! -path '*/node_modules/*' ! -path '*/drafts/*' ! -path '*/scans/*' \
        ! -path '*/export/*' ! -path '*/data/*'
    done
    for f in ${extra:-}; do [[ -f "$f" ]] && echo "$f"; done
  } | LC_ALL=C sort | while read -r f; do
    printf '%s %s\n' "$(sha < "$f" | cut -d' ' -f1)" "$f"
  done | sha | cut -d' ' -f1
}

# the name a program's binary gets (the tui directory builds the triplog executable)
bin_name() { case "$1" in tui) echo triplog ;; *) echo "$1" ;; esac; }

built=0
would=0
current=0
for script in */build.sh; do
  app="${script%/build.sh}"
  [[ -f "$app/go.mod" ]] || continue
  if [[ "$app" == phone ]]; then echo "skipped: phone (an Android app: run ./phone/build.sh)"; continue; fi
  dirs=("$app")
  extra=""
  if grep -q 'triplog/core' "$app/go.mod"; then
    dirs+=(core)
    extra="go.work go.work.sum"
  fi
  hash="$(source_hash "${dirs[@]}")"
  stamp="$stamps/$app-$arch"
  binary="../dist/$(bin_name "$app")-linux-$arch"

  reason=""
  if [[ $force -eq 1 ]]; then reason="forced"
  elif [[ ! -f "$binary" ]]; then reason="no binary yet"
  elif [[ ! -f "$stamp" ]]; then reason="never built by this script"
  elif [[ "$(cat "$stamp")" != "$hash" ]]; then reason="source changed"
  fi

  if [[ -z "$reason" ]]; then
    echo "up to date: $app"
    current=$((current + 1))
    continue
  fi
  if [[ $dry -eq 1 ]]; then
    echo "would build: $app ($reason)"
    would=$((would + 1))
    continue
  fi
  echo "building $app ($reason)"
  "./$script" "$arch"
  echo "$hash" > "$stamp" # only reached when the build succeeded
  built=$((built + 1))
done
if [[ $dry -eq 1 ]]; then
  echo "would build $would, up to date $current"
else
  echo "built $built, up to date $current"
fi
