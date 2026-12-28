#!/usr/bin/env bash
# sync-log.sh: run one step of the production sync conversion and keep its output as a log a person or an AI can read later.
#
#   ./sync-log.sh LABEL COMMAND [ARGS...]   run COMMAND, show its output as it comes, and save it
#   ./sync-log.sh note LABEL TEXT...        save a note (what you saw, what you decided, a gate result)
#   ./sync-log.sh list                      show the index (one line per step)
#   ./sync-log.sh verify                    check the logs against the hash chain (changed, missing or unchained files)
#
# Each step becomes one plain-text file, NNN-LABEL.log, in $SYNC_LOG_DIR (default sync-logs/ beside this script, which git ignores): a
# header (time, directory, git commit, the command), the output, and a footer (exit code, seconds). Every step also adds a
# line to index.log. The files are plain text so they can be read, diffed and pasted into a review.
#
# It never saves secrets. It refuses commands that print the sync key or take a token or link on the command line
# (run those bare, by hand, and note the result with `note`), and it deletes a log whose output looks like a token, a sync link or a recovery record.
# (`triplog sync setup` does not print the link when its output is not a terminal, so it is safe to log.)
#
# Evidence. Two copies of the story, so a changed or missing log can be noticed:
#   - sync-evidence/chain.log (tracked on the branch; commit it at each gate): one line per step with the file's SHA-256 and a
#     chain hash covering every line before it. It holds no counts, money or dates, only names, exit codes and hashes.
#   - the logs themselves are committed after every step to a LOCAL-ONLY branch, evidence/triplog-sync-logs, checked out as a worktree in
#     sync-logs/. They hold real counts and money, so a pre-push hook (installed here) refuses to push that branch.
# Both are only set up when the default directory is used (not when SYNC_LOG_DIR is set).
set -u

here="$(cd "$(dirname "$0")" && pwd)"
dir="${SYNC_LOG_DIR:-$here/sync-logs}"
chain="$here/sync-evidence/chain.log"
evidence_branch=evidence/triplog-sync-logs
zero=0000000000000000000000000000000000000000000000000000000000000000

dir="${SYNC_LOG_DIR:-$(cd "$(dirname "$0")" && pwd)/sync-logs}"

# ensure_evidence: the logs directory is a worktree of the local-only branch, and no push can carry that branch.
ensure_evidence() {
  [ "$dir" = "$here/sync-logs" ] || return 1
  local common hook
  common=$(git -C "$here" rev-parse --git-common-dir 2>/dev/null) || return 1
  case "$common" in /*) ;; *) common="$here/$common" ;; esac
  hook="$common/hooks/pre-push"
  if [ ! -e "$hook" ]; then
    mkdir -p "$common/hooks"
    cat > "$hook" <<HOOK
#!/bin/sh
# Installed by triplog/sync-log.sh: the $evidence_branch branch holds real trip data (counts, money, dates) and must never be pushed.
while read -r local_ref local_sha remote_ref remote_sha; do
  case "\$local_ref \$remote_ref" in
    *$evidence_branch*) echo "pre-push: refusing to push $evidence_branch (it holds real trip data)" >&2; exit 1 ;;
  esac
done
exit 0
HOOK
    chmod +x "$hook"
  elif ! grep -q "$evidence_branch" "$hook"; then
    echo "sync-log: WARNING: $hook exists and does not guard $evidence_branch; add a guard so that branch is never pushed" >&2
  fi
  [ -e "$dir/.git" ] && return 0
  [ -z "$(ls -A "$dir" 2>/dev/null)" ] || { echo "sync-log: $dir is not empty and not the evidence worktree; logs saved there are not committed" >&2; return 1; }
  if git -C "$here" show-ref --verify -q "refs/heads/$evidence_branch"; then
    git -C "$here" worktree add -q "$dir" "$evidence_branch" >/dev/null 2>&1 || return 1
  else
    git -C "$here" worktree add -q --orphan -b "$evidence_branch" "$dir" >/dev/null 2>&1 || return 1
  fi
}
commit_evidence() {
  [ -e "$dir/.git" ] || return 0
  git -C "$dir" add -A >/dev/null 2>&1 && git -C "$dir" commit -q -m "$1" >/dev/null 2>&1 \
    || echo "sync-log: could not commit to the local $evidence_branch branch (the log is still saved)" >&2
}
# record_step FILE CODE: add the file to the hash chain, then commit the logs to the local-only branch.
record_step() {
  local f="$1" code="$2" fh prev ch
  fh=$(sha256sum "$f" | cut -d' ' -f1)
  mkdir -p "$(dirname "$chain")"
  prev=$(grep -v '^#' "$chain" 2>/dev/null | tail -n1 | sed 's/.*chain=//')
  local t; t=$(now)
  # The chain hash covers the previous chain hash and every other field of the line.
  ch=$(printf '%s %s %s exit=%s sha256=%s' "${prev:-$zero}" "$t" "$(basename "$f")" "$code" "$fh" | sha256sum | cut -d' ' -f1)
  printf '%s %s exit=%s sha256=%s chain=%s\n' "$t" "$(basename "$f")" "$code" "$fh" "$ch" >> "$chain"
  commit_evidence "$(basename "$f") (exit $code)"
}
verify_chain() {
  [ -f "$chain" ] || { echo "no chain yet ($chain)"; return 0; }
  local prev="$zero" bad=0 n=0 t name ex fh ch sha want
  while read -r t name ex fh ch; do
    case "$t" in '#'*|'') continue ;; esac
    n=$((n + 1)); local_fh=${fh#sha256=}; ch=${ch#chain=}
    want=$(printf '%s %s %s %s %s' "$prev" "$t" "$name" "$ex" "$fh" | sha256sum | cut -d' ' -f1)
    fh=$local_fh
    [ "$want" = "$ch" ] || { echo "BROKEN CHAIN at line $n ($name): an earlier line was changed, removed or reordered"; bad=1; }
    if [ -f "$dir/$name" ]; then
      sha=$(sha256sum "$dir/$name" | cut -d' ' -f1)
      [ "$sha" = "$fh" ] || { echo "CHANGED: $name does not match its recorded hash"; bad=1; }
    else
      echo "MISSING: $name (recorded in the chain, not in $dir)"; bad=1
    fi
    prev=$ch
  done < "$chain"
  for f in "$dir"/[0-9][0-9][0-9]-*.log; do
    [ -f "$f" ] && ! grep -q " $(basename "$f") " "$chain" && { echo "NOT CHAINED: $(basename "$f")"; bad=1; }
  done
  [ "$bad" = 0 ] && echo "ok: $n step(s) chained; every log matches"
  return "$bad"
}

case "${1:-}" in list|verify|""|-h|--help) ;; *) ensure_evidence; ;; esac
mkdir -p "$dir" || exit 1
now() { date -u +%Y-%m-%dT%H:%M:%SZ; }
next() { local n; n=$(find "$dir" -maxdepth 1 -name '[0-9][0-9][0-9]-*.log' | wc -l); printf '%03d' $((n + 1)); }
slug() { printf '%s' "$1" | tr -c 'A-Za-z0-9._-' '-' | cut -c1-60; }
# What must never be written down: GitHub token prefixes.
# A sync link (it carries the key) counts too: triplog://sync#... . So does a recovery record (JSON with the key as "secret").
token_re='(ghp_|gho_|ghu_|ghs_|ghr_|github_pat_)[A-Za-z0-9_]{8,}|triplog://[A-Za-z]*#|"secret"[[:space:]]*:|local-first-recovery/'

case "${1:-}" in
  verify) verify_chain; exit $? ;;
  list) cat "$dir/index.log" 2>/dev/null || echo "no steps logged yet in $dir"; exit 0 ;;
  note)
    [ $# -ge 3 ] || { echo "usage: sync-log.sh note LABEL TEXT..."; exit 2; }
    label=$(slug "$2"); shift 2; text="$*"
    if printf '%s' "$text" | grep -Eq "$token_re"; then echo "sync-log: the note looks like it holds a token or the sync key; not saved" >&2; exit 3; fi
    f="$dir/$(next)-$label.log"
    { echo "# note $(now)"; echo "$text"; } > "$f"
    printf '%s  %s  note  %s\n' "$(now)" "$(basename "$f")" "$text" | cut -c1-200 >> "$dir/index.log"
    record_step "$f" note
    echo "saved $f"; exit 0 ;;
  ""|-h|--help) sed -n '2,/^set -u/{/^set -u/!p}' "$0"; exit 2 ;;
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
  rm -f "$f"; echo "sync-log: the output looked like it held a token or the sync key, so the log was deleted (nothing saved)" >&2; exit 3
fi
printf '%s  %s  exit %s  %s\n' "$(now)" "$(basename "$f")" "$code" "$*" | cut -c1-200 >> "$dir/index.log"
record_step "$f" "$code"
echo "saved $f (exit $code)"
exit "$code"
