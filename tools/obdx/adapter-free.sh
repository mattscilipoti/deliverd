#!/usr/bin/env bash
# adapter-free.sh: is this laptop leaving the OBD adapter alone? The adapter takes one Bluetooth
# connection at a time, so before the phone app (or anything else) connects, nothing on this machine may
# hold it. This checks everything here that can: the recorder service, any recorder or one-shot tool
# or coolmon process, the /tmp/obdx.lock holder, the resume service, and the old cron snapshot job.
# It only reads; it never stops anything, it prints the command that would. It cannot see other devices
# (a phone running Car Scanner, another laptop): close those yourself.
#
# Usage (on the laptop, not in the devcontainer): adapter-free.sh
# Exit status: 0 free (warnings allowed), 1 busy, 2 not checked (run in a container), so it can gate another command:
#   adapter-free.sh && echo go
# Lines: "ok   " nothing there; "BUSY " holds or may hold the adapter right now; "warn " could take it
# later (a scheduled job); "skip " could not be checked.

busy=0
warned_resume=0
warned_cron=0
ok()   { printf 'ok    %s\n' "$*"; }
skip() { printf 'skip  %s\n' "$*"; }
warn() { printf 'warn  %s\n' "$*"; }
bad()  { printf 'BUSY  %s\n' "$*"; busy=1; }

# In the devcontainer none of these checks mean anything (no systemd, no cron, not the laptop's processes),
# and a "FREE" from there would be false comfort. ADAPTER_FREE_FORCE=1 runs them anyway (for testing).
if { [ -f /.dockerenv ] || [ -n "${REMOTE_CONTAINERS:-}" ]; } && [ -z "${ADAPTER_FREE_FORCE:-}" ]; then
  echo "UNKNOWN: this is a container, not the laptop. Run adapter-free.sh on the laptop itself."
  exit 2
fi

# 1. The recorder service (systemd user unit installed by install-recorder.sh).
if command -v systemctl >/dev/null 2>&1; then
  state="$(systemctl --user is-active obdx-recorder 2>/dev/null)"
  case "$state" in
    active|activating|reloading) bad "recorder service is $state. Stop it: systemctl --user stop obdx-recorder" ;;
    inactive|failed|deactivating) ok "recorder service is $state" ;;
    *) skip "recorder service: systemctl --user gave no usable answer" ;;
  esac
else
  skip "recorder service: no systemctl here"
fi

# 2. Processes that connect to the adapter: a recorder started by hand, the one-shot tools, coolmon.
procs="$(pgrep -af 'obdx.* -(record|probe|sweep|scan|session|listen|canmap|odo|hybridlog|snapshot|startup|capabilities|buswatch)( |$)|(^|/)coolmon[^ /]*( |$)' 2>/dev/null | grep -v "$0" || true)"
if [ -n "$procs" ]; then
  bad "obdx or coolmon process running (stop it with Ctrl-C in its terminal, or kill the pid):"
  printf '        %s\n' "$procs"
else
  ok "no obdx recorder, tool or coolmon process running"
fi

# 3. The lock every recorder and forced run holds. flock -n fails at once when someone has it.
if command -v flock >/dev/null 2>&1; then
  if flock -n /tmp/obdx.lock true 2>/dev/null; then
    ok "/tmp/obdx.lock is not held"
  else
    holder="$(fuser /tmp/obdx.lock 2>/dev/null | tr -s ' ')"
    bad "/tmp/obdx.lock is held${holder:+ by pid$holder}"
  fi
else
  skip "lock: no flock command"
fi

# 4. The resume service (looks for the car when the laptop wakes from suspend).
if command -v systemctl >/dev/null 2>&1; then
  active="$(systemctl --user is-active obdx-resume.service 2>/dev/null)"
  enabled="$(systemctl --user is-enabled obdx-resume.service 2>/dev/null)"
  if [ "$active" = "active" ] || [ "$active" = "activating" ]; then
    bad "obdx-resume.service is running. Stop it: systemctl --user stop obdx-resume.service"
  elif [ "$enabled" = "enabled" ]; then
    warned_resume=1
    warn "obdx-resume.service is enabled: it may connect when the laptop wakes from suspend. Keep the laptop awake, or: systemctl --user disable --now obdx-resume.service"
  else
    case "$enabled" in
      disabled|static|masked|linked|not-found|"") ok "obdx-resume.service is not enabled" ;;
      *) skip "obdx-resume.service: systemctl --user gave no usable answer" ;;
    esac
  fi
fi

# 5. The old cron snapshot job. It connects every few minutes, and only the recorder's lock keeps it away.
if command -v crontab >/dev/null 2>&1; then
  if crontab -l 2>/dev/null | grep -F '# obdx-snapshot' | grep -qv '^[[:space:]]*#'; then
    warned_cron=1
    warn "cron snapshot job is active: it connects to the adapter every few minutes when no recorder holds the lock. Comment it out with: crontab -e"
  else
    ok "no active cron snapshot job"
  fi
else
  skip "cron: no crontab command"
fi

# 6. Is the logger on the phone running the current Go code? Informational: it never makes the adapter "busy".
if [ -x "$(dirname "$0")/android/check-installed.sh" ]; then
  "$(dirname "$0")/android/check-installed.sh" >/tmp/obdx-check-installed.$$ 2>&1; rc=$?
  case "$rc" in
    0) ok "the phone's logger runs the current Go source" ;;
    1) warn "the phone's logger is behind the Go source (details below)"; sed 's/^/        /' /tmp/obdx-check-installed.$$ ;;
    *) skip "phone check: $(head -1 /tmp/obdx-check-installed.$$)" ;;
  esac
  rm -f /tmp/obdx-check-installed.$$
fi

echo
if [ "$busy" -eq 0 ]; then
  echo "FREE: nothing on this machine is using the adapter. Also close Car Scanner or any other phone app that has connected to it."
  echo
  echo "When you are done with the phone: press Stop in the obdx logger app (the adapter takes one connection),"
  echo "then put the laptop recorder back and confirm it:"
  echo "  systemctl --user start obdx-recorder                 # resume the recorder service"
  echo "  systemctl --user is-active obdx-recorder             # should print: active"
  echo "  journalctl --user -u obdx-recorder --since '5 min ago' | tail   # should show it starting, then searching for the adapter"
  echo "  dist/obdx-linux-amd64 -ctl status                    # from tools/obdx: asks the running recorder for its state"
  echo "  dist/obdx-linux-amd64 -ctl wake                      # optional: look for the adapter now instead of waiting out the back-off"
  [ "$warned_resume" -eq 1 ] && echo "  (if you disabled it:) systemctl --user enable --now obdx-resume.service"
  [ "$warned_cron" -eq 1 ] && echo "  (if you commented it out:) crontab -e   # restore the line marked # obdx-snapshot"
else
  echo "BUSY: something on this machine holds or is starting to use the adapter (see BUSY lines above)."
fi
exit "$busy"
