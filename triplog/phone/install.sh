#!/usr/bin/env bash
# install.sh: installs the built APKs on the Pixel with adb. Run it on the HOST (the phone on USB, USB debugging on),
# from triplog/phone, after ./build.sh --logger in the container. It builds nothing.
#   ./install.sh              the DEV app only (triplog.phone.dev, next to the real app, with its own data). Never touches the real triplog.
#   ./install.sh --seed       the same, after replacing the dev app's data with the fake data in ../devdata/triplog.db
#   ./install.sh --prod       the REAL app: the obdx logger, then triplog (that order: see the end of this file)
#   ./install.sh --prod --triplog    the real triplog only
#   ./install.sh --prod --logger     the obdx logger only
#   ./install.sh --force     install even when the code on the phone is the same (also combine: --prod --force --triplog)
#   ./install.sh --restore [tar]  put the newest backup in ~/triplog-backups (or the tar given) back into the installed triplog
# An app is installed only when its code changed since the last install here: a fingerprint of the APK's code, libraries and
# resources (not its manifest or version stamp) is kept in ~/.cache/triplog-install, and must also match what the phone reports.
# A change to the manifest alone (a permission, say) needs --force.
# adb install -r keeps each app's data. A running logger is stopped by the install: start it again afterwards.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
triplog_apk="$here/android/app/build/outputs/apk/debug/app-debug.apk"
dev_apk="$here/android/app/build/outputs/apk/dev/app-dev.apk"
logger_apk="$here/../../tools/obdx/android/logger/build/outputs/apk/debug/logger-debug.apk"
want_triplog=1; want_logger=1; force=0; dev=1; seed=0
args=(); for a in "$@"; do case "$a" in --prod) dev=0 ;; --dev) dev=1 ;; --seed) seed=1 ;; --force) force=1 ;; *) args+=("$a") ;; esac; done
set -- "${args[@]+"${args[@]}"}"
[ "$seed" = 1 ] && [ "$dev" = 0 ] && { echo "install.sh: --seed is only for the dev app (it replaces the app's data; the real triplog is never seeded)"; exit 2; }
if [ "$dev" = 1 ]; then
  want_triplog=0; want_logger=0
  case "${1:-}" in --triplog|--logger|--restore) echo "install.sh: $1 is for the real app: add --prod"; exit 2 ;; esac
fi
# One choice of what to do at a time (--restore may name its tar): anything more would be silently ignored.
if [ $# -gt 1 ] && { [ "$1" != --restore ] || [ $# -gt 2 ]; }; then echo "install.sh: too many options: $*"; exit 2; fi
case "${1:-}" in
  --triplog) want_logger=0 ;;
  --logger) want_triplog=0 ;;
  --restore) # put the newest backup (or the tar given as $2) back into the installed triplog, then stop
    t="${2:-$(ls -t "$HOME"/triplog-backups/*.tar 2>/dev/null | head -1)}"
    command -v adb >/dev/null && [ "$(adb get-state 2>/dev/null)" = device ] || { echo "install.sh: no phone on USB"; exit 1; }
    RESTORE_ONLY="$t" ;;
  "") ;;
  *) echo "install.sh: unknown option $1 (--force, --triplog, --logger or --restore)"; exit 2 ;;
esac
command -v adb >/dev/null || { echo "install.sh: adb not found. Run this on the host, not in the devcontainer."; exit 1; }
state="$(adb get-state 2>/dev/null)"
[ "$state" = "device" ] || { echo "install.sh: no phone on USB (adb says: ${state:-nothing}). Plug it in, allow USB debugging."; exit 1; }
fail=0
# The installed triplog was signed with another debug key (the container was rebuilt): the phone refuses the update, and
# the only way in is to uninstall, which deletes the trip database. So: copy the database off the phone first (the debug
# build allows run-as), uninstall, install, put the database back, and check it is there. Asks before doing anything.
# Puts a backup tar's database files into the installed triplog (the app is stopped first; it must not hold the database).
restore_triplog() {  # tar
  [ -s "$1" ] || { echo "   no backup at $1"; return 1; }
  adb shell am force-stop triplog.phone
  # The device shell parses the quoted string once, so the inner quotes survive.
  adb shell "run-as triplog.phone sh -c 'mkdir -p files && cd files && rm -f triplog.db triplog.db-shm triplog.db-wal && tar xf -'" < "$1" \
    || { echo "   restore failed; your data is in $1"; return 1; }
  if adb shell "run-as triplog.phone ls files" 2>/dev/null | grep -q '^triplog.db'; then echo "   data restored from $1."
  else echo "   restore not confirmed; your data is in $1"; return 1; fi
}
reinstall_triplog() {  # apk
  local bdir="$HOME/triplog-backups" ts tar
  ts="$(date +%Y%m%d-%H%M%S)"; tar="$bdir/triplog-$ts.tar"; mkdir -p "$bdir"
  echo "   The installed triplog has a different signing key. It can only be replaced by uninstalling it first."
  # Uninstalling also deletes the sync connection (files/sync-store.bin and the phone's key that opens it). That cannot be
  # backed up, so the owner must be able to get it back from somewhere else.
  local files
  files="$(adb shell "run-as triplog.phone sh -c 'ls files 2>/dev/null; echo listed'" 2>/dev/null | tr -d '\r')"
  if ! grep -qx listed <<<"$files"; then echo "   cannot look at the app's files: NOT uninstalling. Is the installed app a debug build?"; return 1; fi
  if grep -qx sync-store.bin <<<"$files"; then
    echo "   WARNING: this phone is set up to sync. Uninstalling deletes its sync KEY and token, and no backup here holds them."
    echo "   Without a saved recovery record, or another synced device that can show the link, what is in the repository"
    echo "   can never be read again. (Cancel, then in the app: menu, Sync, Save recovery record.)"
    read -r -p "   Type 'saved' if you have a recovery record or another synced device: " ans
    [ "$ans" = saved ] || { echo "   left alone."; return 1; }
  fi
  read -r -p "   Back up its trip data to $tar, uninstall, install this one and restore the data? [y/N] " ans
  [ "$ans" = y ] || [ "$ans" = Y ] || { echo "   left alone."; return 1; }
  adb exec-out "run-as triplog.phone sh -c 'cd files && tar cf - \$(ls | grep -E ^triplog.db)'" > "$tar" 2>/dev/null
  if ! tar tf "$tar" 2>/dev/null | grep -q '^triplog\.db$'; then
    echo "   backup failed (no triplog.db in $tar): NOT uninstalling. Is the installed app a debug build?"; return 1
  fi
  echo "   backed up: $(tar tf "$tar" | tr '\n' ' ')($(wc -c < "$tar") bytes)"
  adb uninstall triplog.phone >/dev/null || return 1
  adb install "$1" || { echo "   INSTALL FAILED after uninstall; your data is in $tar"; return 1; }
  restore_triplog "$tar" || return 1
}
# Fingerprint of an APK's code: the dex files, native libraries, resources and assets. The version stamp (which changes with every
# build) lives in the manifest and is left out. Empty if it cannot be computed (no unzip): then the app is always installed.
fingerprint() {  # apk
  command -v unzip >/dev/null || return 0
  unzip -Z1 "$1" 2>/dev/null | grep -Ev '^(AndroidManifest\.xml|META-INF/)' | LC_ALL=C sort | while read -r f; do
    printf '%s ' "$f"; unzip -p "$1" "$f" | sha256sum
  done | sha256sum | cut -d' ' -f1
}
phone_version() {  # package
  adb shell dumpsys package "$1" 2>/dev/null | tr -d '\r' | sed -n 's/^ *versionName=//p' | head -1
}
install() {  # name apk
  if [ ! -f "$2" ]; then echo "$1: no APK at $2 (build it in the container: ./build.sh --logger)"; fail=1; return; fi
  case "$1" in triplog) pkg=triplog.phone ;; "triplog dev") pkg=triplog.phone.dev ;; *) pkg=obdx.logger ;; esac
  fp="$(fingerprint "$2")"; seen="$HOME/.cache/triplog-install/$pkg"
  if [ "$force" = 0 ] && [ -n "$fp" ] && [ -f "$seen" ] && [ "$(sed -n 1p "$seen")" = "$fp" ] \
     && [ "$(sed -n 2p "$seen")" = "$(phone_version "$pkg")" ] && [ -n "$(phone_version "$pkg")" ]; then
    echo "== $1  unchanged since the last install ($(phone_version "$pkg") on the phone): skipped (--force to install anyway)"; return
  fi
  echo "== $1  ($(date -r "$2" '+built %Y-%m-%d %H:%M'))"
  out="$(adb install -r "$2" 2>&1)"; echo "$out"
  if echo "$out" | grep -q 'INSTALL_FAILED_UPDATE_INCOMPATIBLE' && [ "$1" = "triplog dev" ]; then
    # Only dev data is lost here: nothing to back up (the real triplog is a different app and is not touched).
    echo "   the dev app was signed with another key: replacing it (dev data only)"
    adb uninstall triplog.phone.dev >/dev/null && out="$(adb install "$2" 2>&1)"; echo "$out"
    echo "$out" | grep -q '^Success' || fail=1
  elif echo "$out" | grep -q 'INSTALL_FAILED_UPDATE_INCOMPATIBLE' && [ "$1" = triplog ]; then
    reinstall_triplog "$2" || fail=1
  elif ! echo "$out" | grep -q '^Success'; then fail=1; fi
  # what the phone reports now (the triplog screen shows the same stamp at the bottom)
  now="$(phone_version "$pkg")"; echo "   on the phone: $now"
  if [ "$fail" = 0 ] && [ -n "$fp" ] && [ -n "$now" ]; then mkdir -p "${seen%/*}"; printf '%s\n%s\n' "$fp" "$now" > "$seen"; fi
}
if [ -n "${RESTORE_ONLY:-}" ]; then restore_triplog "$RESTORE_ONLY"; exit $?; fi
# The logger first, then triplog: the logger defines the permission (obdx.logger.permission.ODOMETER) that triplog needs to read the
# odometer, and Android grants it when triplog is installed (or updated) with the logger already there.
[ "$want_logger" = 1 ] && install "obdx logger" "$logger_apk"
[ "$want_triplog" = 1 ] && install triplog "$triplog_apk"
if [ "$dev" = 1 ]; then
  install "triplog dev" "$dev_apk"
  if [ "$seed" = 1 ] && [ "$fail" = 0 ]; then
    db="$here/../devdata/triplog.db"
    if [ ! -s "$db" ]; then echo "   --seed: no $db (run the TUI with go run once, or import fake data)"; fail=1
    else
      adb shell am force-stop triplog.phone.dev
      adb shell "run-as triplog.phone.dev sh -c 'mkdir -p files && rm -f files/triplog.db-shm files/triplog.db-wal && cat > files/triplog.db'" < "$db" \
        && echo "   seeded triplog.phone.dev with $(wc -c < "$db") bytes of dev data from devdata/triplog.db" || { echo "   seeding failed"; fail=1; }
    fi
  fi
fi
[ "$fail" = 0 ] && echo "done." || { echo "something failed (above)."; exit 1; }
