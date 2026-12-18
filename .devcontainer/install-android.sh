#!/usr/bin/env bash
# install-android.sh: installs the Android build tools for the obdx phone apps (tools/obdx/android) into
# $ANDROID_HOME: the SDK command-line tools, platform-tools (adb), the Android 16 (API 36) platform, build
# tools and the NDK, then gomobile and gobind. Run from postCreateCommand; safe to run again (it skips
# what is already installed, and the SDK lives in a volume so it survives rebuilds). Needs the JDK from
# the devcontainer's java feature. "android sdk install" records the Android SDK license on your behalf.
set -euo pipefail

ANDROID_HOME="${ANDROID_HOME:-$HOME/android-sdk}"
CMDLINE_ZIP_FALLBACK="commandlinetools-linux-17093898_latest.zip" # used only if Google's catalog cannot be read
PLATFORM="platforms;android-36"
BUILD_TOOLS="build-tools;36.0.0"
NDK="ndk;27.2.12479018" # r27c, the long-term-support NDK

if ! command -v java >/dev/null; then
  echo "install-android: java not found (the devcontainer java feature should provide it)" >&2
  exit 1
fi
if ! command -v unzip >/dev/null; then
  sudo apt-get update -qq && sudo apt-get install -y -qq unzip
fi

android="$ANDROID_HOME/cmdline-tools/latest/bin/android"
installed_marker="$ANDROID_HOME/cmdline-tools/.installed-zip"

# Ask Google's catalog which zip is the current command-line tools build. An old tools build warns
# about newer SDK XML, and the tools cannot replace their own "latest" folder, so we reinstall from the zip.
CMDLINE_ZIP="$(curl -fsSL https://dl.google.com/android/repository/repository2-3.xml 2>/dev/null |
  awk '/path="cmdline-tools;latest"/{f=1} f && /<url>commandlinetools-linux-/{gsub(/.*<url>|<\/url>.*/,""); print; exit}')" || true
CMDLINE_ZIP="${CMDLINE_ZIP:-$CMDLINE_ZIP_FALLBACK}"

if [ ! -x "$android" ] || [ "$(cat "$installed_marker" 2>/dev/null)" != "$CMDLINE_ZIP" ]; then
  echo "install-android: installing command-line tools from $CMDLINE_ZIP"
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL -o "$tmp/cmdline.zip" "https://dl.google.com/android/repository/$CMDLINE_ZIP"
  unzip -q "$tmp/cmdline.zip" -d "$tmp"
  mkdir -p "$ANDROID_HOME/cmdline-tools"
  rm -rf "$ANDROID_HOME/cmdline-tools/latest" "$ANDROID_HOME"/cmdline-tools/latest-[0-9]*
  mv "$tmp/cmdline-tools" "$ANDROID_HOME/cmdline-tools/latest"
  echo "$CMDLINE_ZIP" >"$installed_marker"
fi

# "android sdk install" records the SDK license itself (no separate --licenses step) and skips what is current.
"$android" sdk install "platform-tools" "$PLATFORM" "$BUILD_TOOLS" "$NDK"

go install golang.org/x/mobile/cmd/gomobile@latest
go install golang.org/x/mobile/cmd/gobind@latest
ANDROID_NDK_HOME="$ANDROID_HOME/ndk/27.2.12479018" gomobile init

echo "install-android: done. adb: $ANDROID_HOME/platform-tools/adb"
