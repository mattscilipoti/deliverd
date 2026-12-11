#!/usr/bin/env bash
# Install picr on Linux (tested target: Ubuntu). Needs no Go and no Docker.
#
# Usage: ./install.sh [--system] [path/to/picr-linux-<arch>]
#   default   copies picr to ~/.local/bin (no sudo)
#   --system  copies picr to /usr/local/bin (uses sudo if not root)
#
# The binary comes from ./build.sh (in the dev environment) or ./build-docker.sh (where there is
# Docker but no Go), as ../dist/picr-linux-<arch>; copy that file, or the whole dist/ folder, to this
# machine next to this script, or pass its path.
# Saved sets live in ~/.config/deliverd/picr and are never touched here.
set -euo pipefail

system=0; bin=""
for a in "$@"; do
  case "$a" in
    --system) system=1 ;;
    *) bin="$a" ;;
  esac
done

# A path given on the command line is relative to where the user ran this, so make it absolute before the cd.
if [ -n "$bin" ]; then
  [ -f "$bin" ] || { echo "$bin not found" >&2; exit 1; }
  bin="$(cd "$(dirname "$bin")" && pwd)/$(basename "$bin")"
fi

cd "$(dirname "$0")"
if [ -z "$bin" ]; then
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
  esac
  for c in "../dist/picr-linux-${arch}" "dist/picr-linux-${arch}" "picr-linux-${arch}"; do
    [ -f "$c" ] && { bin="$c"; break; }
  done
  [ -n "$bin" ] || { echo "no picr-linux-${arch} found; build it with ./build.sh ${arch} (has Go) or ./build-docker.sh ${arch} (has Docker) and copy it here" >&2; exit 1; }
fi
[ -f "$bin" ] || { echo "$bin not found" >&2; exit 1; }

if [ "$system" -eq 1 ]; then
  dest=/usr/local/bin
  sudo=""; [ "$(id -u)" -eq 0 ] || sudo=sudo
  $sudo install -m 755 "$bin" "$dest/picr"
else
  dest="$HOME/.local/bin"
  mkdir -p "$dest"
  install -m 755 "$bin" "$dest/picr"
  case ":$PATH:" in *":$dest:"*) ;; *) echo "note: $dest is not on your PATH; add it to ~/.profile" ;; esac
fi
echo "installed $dest/picr — run: picr"
