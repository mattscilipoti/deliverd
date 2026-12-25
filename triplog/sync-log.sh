#!/usr/bin/env bash
# sync-log.sh: run one step of the production sync conversion and keep its output as a log a person or an AI can read later.
#
#   ./sync-log.sh LABEL COMMAND [ARGS...]   run COMMAND, show its output as it comes, and save it
#   ./sync-log.sh note LABEL TEXT...        save a note (what you saw, what you decided, a gate result)
#   ./sync-log.sh list                      show the index (one line per step)
#
# Each step becomes one plain-text file, NNN-LABEL.log, in $SYNC_LOG_DIR (default ~/triplog-backups/sync-conversion): a
# header (time, directory, git commit, the command), the output, and a footer (exit code, seconds). Every step also adds a
# line to index.log. The files are plain text so they can be read, diffed and pasted into a review.
#
# It never saves secrets. It refuses commands that print the sync key or take a token or link on the command line
# (run those bare, by hand, and note the result with `note`), and it deletes a log whose output looks like a token or a sync link.
# (`triplog sync setup` does not print the link when its output is not a terminal, so it is safe to log.)
set -u

dir="${SYNC_LOG_DIR:-$HOME/triplog-backups/sync-conversion}"
mkdir -p "$dir" || exit 1
now() { date -u +%Y-%m-%dT%H:%M:%SZ; }
next() { local n; n=$(find "$dir" -maxdepth 1 -name '[0-9][0-9][0-9]-*.log' | wc -l); printf '%03d' $((n + 1)); }
slug() { printf '%s' "$1" | tr -c 'A-Za-z0-9._-' '-' | cut -c1-60; }
# What must never be written down: GitHub token prefixes.
# A sync link (it carries the key) counts too: triplog://sync#... .
token_re='(ghp_|gho_|ghu_|ghs_|ghr_|github_pat_)[A-Za-z0-9_]{8,}|triplog://[A-Za-z]*#'

case "${1:-}" in
  list) cat "$dir/index.log" 2>/dev/null || echo "no steps logged yet in $dir"; exit 0 ;;
  note)
    [ $# -ge 3 ] || { echo "usage: sync-log.sh note LABEL TEXT..."; exit 2; }
    label=$(slug "$2"); shift 2; text="$*"
    if printf '%s' "$text" | grep -Eq "$token_re"; then echo "sync-log: the note looks like it holds a token; not saved" >&2; exit 3; fi
    f="$dir/$(next)-$label.log"
    { echo "# note $(now)"; echo "$text"; } > "$f"
    printf '%s  %s  note  %s\n' "$(now)" "$(basename "$f")" "$text" | cut -c1-200 >> "$dir/index.log"
    echo "saved $f"; exit 0 ;;
  ""|-h|--help) sed -n 2,15p "$0"; exit 2 ;;
esac

[ $# -ge 2 ] || { echo "usage: sync-log.sh LABEL COMMAND [ARGS...]"; exit 2; }
label=$(slug "$1"); shift
# Refuse what would print or carry a secret.
for a in "$@"; do
  case "$a" in
    link|record|token|secret) echo "sync-log: '$a' prints or handles the key or token: run it by hand, not through the log, then use: sync-log.sh note ..." >&2; exit 3 ;;
    *'#'*|*'://'*|*ghp_*|*gho_*|*ghu_*|*ghs_*|*ghr_*|*github_pat_*) echo "sync-log: an argument looks like a link or a token: not logged" >&2; exit 3 ;;
  esac
done

f="$dir/$(next)-$label.log"
start=$(date +%s)
{
  echo "# step    $label"
  echo "# time    $(now)"
  echo "# dir     $(pwd)"
  echo "# commit  $(git -C "$(dirname "$0")" rev-parse --short HEAD 2>/dev/null || echo unknown)"
  echo "# command $*"
  echo "# ---- output"
} > "$f"
"$@" 2>&1 | tee -a "$f"
code=${PIPESTATUS[0]}
{ echo "# ---- end"; echo "# exit    $code"; echo "# seconds $(( $(date +%s) - start ))"; } >> "$f"
if grep -Eq "$token_re" "$f"; then
  rm -f "$f"; echo "sync-log: the output looked like it held a token, so the log was deleted (nothing saved)" >&2; exit 3
fi
printf '%s  %s  exit %s  %s\n' "$(now)" "$(basename "$f")" "$code" "$*" | cut -c1-200 >> "$dir/index.log"
echo "saved $f (exit $code)"
exit "$code"
