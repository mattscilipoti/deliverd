#!/usr/bin/env bash
# install-android.sh: installs the Android build tools for the obdx phone apps (tools/obdx/android) into
# $ANDROID_HOME: the SDK command-line tools, platform-tools (adb), the Android 16 (API 36) platform, build
# tools and the NDK, then gomobile and gobind. Run from postCreateCommand; safe to run again (it skips
# what is already installed, and the SDK lives in a volume so it survives rebuilds). Needs the JDK from
# the devcontainer's java feature. It accepts the Android SDK licenses (sdkmanager --licenses) on your behalf.
set -euo pipefail

ANDROID_HOME="${ANDROID_HOME:-$HOME/android-sdk}"
CMDLINE_ZIP="commandlinetools-linux-11076708_latest.zip" # Google's pinned command-line tools build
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

sdkm="$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager"
if [ ! -x "$sdkm" ]; then
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL -o "$tmp/cmdline.zip" "https://dl.google.com/android/repository/$CMDLINE_ZIP"
  unzip -q "$tmp/cmdline.zip" -d "$tmp"
  mkdir -p "$ANDROID_HOME/cmdline-tools"
  rm -rf "$ANDROID_HOME/cmdline-tools/latest"
  mv "$tmp/cmdline-tools" "$ANDROID_HOME/cmdline-tools/latest"
fi

yes | "$sdkm" --licenses >/dev/null || true
"$sdkm" "platform-tools" "$PLATFORM" "$BUILD_TOOLS" "$NDK"

go install golang.org/x/mobile/cmd/gomobile@latest
go install golang.org/x/mobile/cmd/gobind@latest
ANDROID_NDK_HOME="$ANDROID_HOME/ndk/27.2.12479018" gomobile init

echo "install-android: done. adb: $ANDROID_HOME/platform-tools/adb"
