#!/usr/bin/env bash
# backup-phone.sh: copies the obdx logger's data and triplog's data from the phone to tools/obdx/archive/phone-backup/ (gitignored host data,
# not part of the repo), as dated tar files, so a lost phone, an uninstall or a reset does not take the recordings with it. Read-only on the
# phone. Needs the phone on USB (or ADB_SERVER_SOCKET pointing at the host's adb).
#   ./backup-phone.sh            both apps
#   ./backup-phone.sh --logger   the obdx logger only (its databases are big: 2 MB to 17 MB each)
#   ./backup-phone.sh --triplog  triplog only
#   ./backup-phone.sh --force    copy the logger's databases even while its recorder runs
# Why this and not only Android's own backup: Google's cloud backup stops completely above 25 MB per app, and the logger's recordings
# are over that (see logger/src/main/res/xml/data_extraction_rules.xml), so the cloud copy holds only the small files. These tars hold it all.
# The logger tar is the app's files/ (every db-* folder, garage.json, checks/, autostart.log) and shared_prefs/ except the simulated car's
# db-sim. The triplog tar is its database in the form ../../../triplog/phone/install.sh --restore puts back. Old tars are never deleted.
# Exit: 0 copied, 1 a copy failed or was refused, 2 cannot reach the phone.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
out="$here/../archive/phone-backup"
want_logger=1; want_triplog=1; force=0
for a in "$@"; do case "$a" in
  --logger) want_triplog=0;; --triplog) want_logger=0;; --force) force=1;;
  *) echo "backup-phone: unknown option $a (--logger, --triplog, --force)"; exit 2;; esac; done
command -v adb >/dev/null || { echo "backup-phone: adb not found"; exit 2; }
[ "$(adb get-state 2>/dev/null)" = "device" ] || { echo "backup-phone: no phone reachable (adb says: $(adb get-state 2>&1 | head -1))"; exit 2; }
mkdir -p "$out"
ts="$(date +%Y%m%d-%H%M%S)"
fail=0

if [ "$want_logger" = 1 ]; then
  if adb shell dumpsys activity services obdx.logger 2>/dev/null | grep -q RecorderService && [ "$force" = 0 ]; then
    echo "obdx logger: its recorder is running, so a database may be half-written while it is copied. Press Stop in the app, or run with --force."
    fail=1
  else
    tar="$out/obdx-logger-$ts.tar"
    # run-as gives the debug app's own files; exclude the simulated car (not real data).
    adb exec-out "run-as obdx.logger tar cf - --exclude=files/db-sim files shared_prefs" > "$tar" 2>/dev/null
    list="$(tar tf "$tar" 2>/dev/null)" # not piped into grep -q: with pipefail its early exit would make the test fail
    if grep -q '^files/garage.json$' <<<"$list"; then
      echo "obdx logger: $tar ($(du -h "$tar" | cut -f1))"
      tar tvf "$tar" | awk '$NF ~ /\.db$/ {printf "  %8.1f MB  %s\n", $3/1048576, $NF}'
    else
      rm -f "$tar"; echo "obdx logger: backup failed (no files/garage.json in the copy). Is the app installed, and a debug build?"; fail=1
    fi
  fi
fi

if [ "$want_triplog" = 1 ]; then
  tar="$out/triplog-$ts.tar"
  # The same form install.sh uses for its own backup, so ./install.sh --restore <tar> accepts it.
  adb exec-out "run-as triplog.phone sh -c 'cd files && tar cf - \$(ls | grep -E ^triplog.db)'" > "$tar" 2>/dev/null
  list="$(tar tf "$tar" 2>/dev/null)"
  if grep -q '^triplog\.db$' <<<"$list"; then
    echo "triplog:     $tar ($(du -h "$tar" | cut -f1)): $(tr '\n' ' ' <<<"$list")"
  else
    rm -f "$tar"; echo "triplog:     backup failed (no triplog.db in the copy). Is the app installed, and a debug build?"; fail=1
  fi
fi
[ "$fail" = 0 ] && echo "done." || { echo "something failed (above)."; exit 1; }
