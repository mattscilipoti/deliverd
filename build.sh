#!/usr/bin/env bash
# Build every program in this repository whose source changed since it was last built.
#
# Usage: ./build.sh [-f] [-n] [--no-android] [amd64|arm64]
#   -f   rebuild everything, changed or not
#   -n   say what would be built, and build nothing
#   --no-android   leave the phone apps (the slow Gradle build) out; the last line says they were not checked
#
# An app is any directory with a build.sh, looking two levels down (loadcheck/, picr/, tools/obdx/, triplog/).
# A directory inside an app that has its own build.sh (triplog/scanin) is that app's business: the app's
# build.sh runs it, so it is not listed here. An app is rebuilt when a hash of its source differs from the one
# recorded at its last successful build, when it has never been built by this script, or when its binary
# (dist/<name>-linux-<arch>, when it has one named after its directory) is missing. The source is the app's own
# .go, go.mod, go.sum, .sh, .html, .js, .css, .json, .sql, .csv and .gz files (not under build/ or .gradle/, where Gradle
# writes its output); tests do not count (they do not
# change the binary). The hashes live in dist/.stamps/, one file per app and architecture. triplog/ and tools/obdx
# decide for themselves what needs building (triplog builds tui and scanin, each only when its own source or
# triplog/core changed, or its binary is missing; obdx builds obdx, obdx-tui and coolmon likewise), so they are run
# every time, with -f, -n and the architecture passed down.
# The two phone apps (the triplog app in triplog/phone and the obdx logger in tools/obdx/android) are built together, by
# triplog/phone/build.sh --logger, when the source of either changed (Go, Kotlin, Gradle, manifest and resources; the obdx
# core and triplog/core included). That takes minutes and needs the JDK and the Android SDK, so it is skipped with a
# message where they are missing (the host), or with --no-android; either way the last line says the phone apps were not checked. Nothing is installed: run triplog/phone/install.sh on the host afterwards.
# The architecture argument does not apply to them (arm64 phones only). -f and -n work as for the rest.
set -euo pipefail
cd "$(dirname "$0")"

usage() { echo "usage: $0 [-f] [-n] [--no-android] [amd64|arm64]" >&2; exit 2; }
force=0
dry=0
skip_android=0
phone_note="" # why the phone apps were not checked, said again on the last line
while [[ "${1:-}" == -* ]]; do
  case "$1" in
    -f) force=1 ;;
    -n) dry=1 ;;
    --no-android) skip_android=1 ;;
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
    ! -name '*_test.go' ! -path '*/node_modules/*' ! -path '*/devdata/*' ! -path '*/drafts/*' \
    ! -path '*/scans/*' ! -path '*/export/*' ! -path '*/data/*.json' ! -path '*/testdata/*' ! -path '*/__pycache__/*' \
    ! -path '*/dist/*' ! -path '*/build/*' ! -path '*/.gradle/*' | LC_ALL=C sort | while read -r f; do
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
  if [[ "$app" == tools/obdx || "$app" == triplog ]]; then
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
  elif [[ ! -f "$binary" ]]; then reason="no binary yet"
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

# android_hash : one hash over the phone apps' sources and the Go they are built from (obdx core by its own stamp, triplog/core).
android_hash() {
  {
    find triplog/phone tools/obdx/android -type f \( -name '*.go' -o -name '*.kt' -o -name '*.kts' -o -name '*.gradle' \
        -o -name '*.xml' -o -name '*.properties' -o -name '*.sh' -o -name go.mod -o -name go.sum \) \
      ! -name '*_test.go' ! -path '*/build/*' ! -path '*/.gradle/*' ! -path '*/libs/*' ! -path '*/src/test/*' ! -path '*/src/androidTest/*'
  } | LC_ALL=C sort | while read -r f; do
    printf '%s %s\n' "$(sha < "$f" | cut -d' ' -f1)" "$f"
  done | { cat; source_hash triplog/core; tools/obdx/android/core-stamp.sh --hash; } | sha | cut -d' ' -f1
}

# the phone apps: one build, two APKs
android=triplog/phone
if [[ $skip_android -eq 1 ]]; then
  phone_note="phone apps NOT checked: --no-android"
  echo "skipped: $android and the obdx logger (--no-android)"
elif [[ -x "$android/build.sh" ]]; then
  if ! command -v java >/dev/null 2>&1 || [[ ! -d "${ANDROID_HOME:-$HOME/android-sdk}" ]]; then
    phone_note="phone apps NOT checked: no JDK or Android SDK here (build them in the devcontainer)"
    echo "skipped: $android and the obdx logger (no JDK or Android SDK here: build them in the devcontainer)"
  else
    hash="$(android_hash)"
    stamp="$stamps/android-phone-apps"
    triplog_apk="$android/android/app/build/outputs/apk/debug/app-debug.apk"
    logger_apk="tools/obdx/android/logger/build/outputs/apk/debug/logger-debug.apk"
    reason=""
    if [[ $force -eq 1 ]]; then reason="forced"
    elif [[ ! -f "$stamp" ]]; then reason="never built by this script"
    elif [[ "$(cat "$stamp")" != "$hash" ]]; then reason="source changed"
    elif [[ ! -f "$triplog_apk" || ! -f "$logger_apk" ]]; then reason="no APK yet"
    fi
    if [[ -z "$reason" ]]; then
      echo "up to date: $android and the obdx logger (APKs)"
      current=$((current + 1))
    elif [[ $dry -eq 1 ]]; then
      echo "would build: $android and the obdx logger (APKs; $reason)"
      would=$((would + 1))
    else
      echo "building $android and the obdx logger (APKs; $reason)"
      (cd "$android" && ./build.sh --logger)
      echo "$hash" > "$stamp" # only reached when the build succeeded
      built=$((built + 1))
    fi
  fi
fi

if [[ $dry -eq 1 ]]; then
  echo "would build $would, up to date $current"
else
  echo "built $built, up to date $current"
fi
[[ -z "$phone_note" ]] || echo "$phone_note"
