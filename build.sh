#!/usr/bin/env bash
# Build every program in this repository whose source changed since it was last built.
#
# Usage: ./build.sh [-f] [-n] [amd64|arm64]
#   -f   rebuild everything, changed or not
#   -n   say what would be built, and build nothing
#
# An app is any directory with a build.sh, looking two levels down (loadcheck/, picr/, tools/obdx/, triplog/).
# A directory inside an app that has its own build.sh (triplog/scanin) is that app's business: the app's
# build.sh runs it, so it is not listed here. An app is rebuilt when a hash of its source differs from the one
# recorded at its last successful build, when it has never been built by this script, or when its binary
# (dist/<name>-linux-<arch>, when it has one named after its directory) is missing. The source is the app's own
# .go, go.mod, go.sum, .sh, .html, .js, .css, .json, .sql, .csv and .gz files; tests do not count (they do not
# change the binary). The hashes live in dist/.stamps/, one file per app and architecture. An app such as
# triplog/ that decides for itself what needs building is simply run when anything under it changed.
# tools/obdx also decides for itself (it builds obdx, obdx-tui and coolmon, each only when its own source
# changed), so it is run every time, and -f and -n are passed down to it.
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

stamps=dist/.stamps
mkdir -p "$stamps"

sha() { if command -v sha256sum >/dev/null 2>&1; then sha256sum; else shasum -a 256; fi; }

# source_hash DIR : one hash over the source files under DIR.
source_hash() {
  find "$1" -type f \( -name '*.go' -o -name go.mod -o -name go.sum -o -name '*.sh' -o -name '*.html' \
      -o -name '*.js' -o -name '*.css' -o -name '*.json' -o -name '*.sql' -o -name '*.csv' -o -name '*.gz' \) \
    ! -name '*_test.go' ! -path '*/node_modules/*' ! -path '*/.expo/*' ! -path '*/devdata/*' ! -path '*/drafts/*' \
    ! -path '*/scans/*' ! -path '*/export/*' ! -path '*/data/*.json' ! -path '*/testdata/*' ! -path '*/__pycache__/*' \
    ! -path '*/dist/*' | LC_ALL=C sort | while read -r f; do
      printf '%s %s\n' "$(sha < "$f" | cut -d' ' -f1)" "$f"
    done | sha | cut -d' ' -f1
}

# the apps: build.sh files one or two directories down, minus those inside another app
apps=()
while read -r script; do
  app="${script%/build.sh}"
  parent="$(dirname "$app")"
  [[ "$parent" != "." && -f "$parent/build.sh" ]] && continue
  apps+=("$app")
done < <(find . -mindepth 2 -maxdepth 3 -name build.sh ! -path '*/node_modules/*' | sed 's|^\./||' | LC_ALL=C sort)

built=0
would=0
current=0
for app in "${apps[@]}"; do
  if [[ "$app" == tools/obdx ]]; then
    flags=()
    [[ $force -eq 1 ]] && flags+=(-f)
    [[ $dry -eq 1 ]] && flags+=(-n)
    (cd "$app" && ./build.sh "${flags[@]+"${flags[@]}"}" "$arch")
    continue
  fi
  hash="$(source_hash "$app")"
  # picr and loadcheck are built with common/ (the shared vehicles), so a change there rebuilds them too
  case "$app" in picr|loadcheck) hash="$(printf '%s %s' "$hash" "$(source_hash common)" | sha | cut -d' ' -f1)" ;; esac
  stamp="$stamps/${app//\//-}-$arch"
  binary="dist/$(basename "$app")-linux-$arch"

  reason=""
  if [[ $force -eq 1 ]]; then reason="forced"
  elif [[ ! -f "$stamp" ]]; then reason="never built by this script"
  elif [[ "$(cat "$stamp")" != "$hash" ]]; then reason="source changed"
  elif [[ "$app" != triplog && ! -f "$binary" && "$(basename "$app")" != obdx ]]; then reason="no binary yet"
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
  (cd "$app" && ./build.sh "$arch")
  echo "$hash" > "$stamp" # only reached when the build succeeded
  built=$((built + 1))
done
if [[ $dry -eq 1 ]]; then
  echo "would build $would, up to date $current"
else
  echo "built $built, up to date $current"
fi
