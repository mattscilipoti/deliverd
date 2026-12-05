#!/usr/bin/env bash
# framework-check.sh: what a Framework Laptop's embedded controller and firmware say about power, the charger, temperatures
# and limits. It asks the laptop's own controller through the open-source framework_tool, and adds the matching facts
# from Linux (clock, cooling devices, services, BIOS). Read-only: it changes nothing. Run it on the Framework itself.
#
#   tools/framework-laptop/framework-check.sh              everything, to the screen and to a file
#   tools/framework-laptop/framework-check.sh --updates    also ask fwupd for firmware updates (needs the network)
#   tools/framework-laptop/framework-check.sh --out FILE   save here (a file name, or a folder to put it in)
#   tools/framework-laptop/framework-check.sh --no-save    do not save a file
#   tools/framework-laptop/framework-check.sh --no-sudo    do not use sudo (framework_tool then only works if you are root)
#   tools/framework-laptop/framework-check.sh --temp-unit C   temperatures: the unit shown first (F or C; default F, or set DELIVERD_TEMP_UNIT=C); the
#                                      other follows in parentheses, e.g. 190 F (88 C). Same setting as perfcheck.sh.
#   tools/framework-laptop/framework-check.sh --plain      no colour on the screen
#
# The report is saved next to the script, in results/, as framework-check-<date>-<time>.txt, as plain text,
# so it can be reviewed later or shared. framework_tool needs root to read the controller; the script uses sudo for those
# commands and will ask for your password once.
#
# Needs framework_tool: https://github.com/FrameworkComputer/framework-system
#   cargo install framework_tool       (or download a release binary and put it on your PATH)
# Without it the script still prints the Linux-side facts and says how to install it.

set -u

COLOR=1 SAVE=1 OUT= SUDO=1 UPDATES=0 TEMP_UNIT=${DELIVERD_TEMP_UNIT:-F}
while [ $# -gt 0 ]; do
  case $1 in
    --updates) UPDATES=1 ;;
    --out) shift; OUT=${1:-} ;;
    --no-save) SAVE=0 ;;
    --no-sudo) SUDO=0 ;;
    --temp-unit) shift; TEMP_UNIT=${1:-F} ;;
    --plain | --no-color) COLOR=0 ;;
    -h | --help) sed -n '2,/^$/p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown option $1 (try --help)" >&2; exit 2 ;;
  esac
  shift
done
case ${TEMP_UNIT^^} in F | C) TEMP_UNIT=${TEMP_UNIT^^} ;; *) echo "temperature unit must be F or C, not $TEMP_UNIT" >&2; exit 2 ;; esac
{ [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; } || COLOR=0
if [ $COLOR = 1 ]; then
  GREEN=$'\e[32m' YELLOW=$'\e[33m' RED=$'\e[31m' BOLD=$'\e[1m' DIM=$'\e[2m' OFF=$'\e[0m'
else
  GREEN= YELLOW= RED= BOLD= DIM= OFF=
fi

FILE_TEXT=()
# temp_fmt C: a temperature (given in degrees C) in the chosen unit first and the other in parentheses: 190 F (88 C)
temp_fmt() { awk -v c="$1" -v u="$TEMP_UNIT" 'BEGIN { f = int(c * 9 / 5 + 32 + 0.5); if (u == "F") printf "%d F (%d C)", f, c; else printf "%d C (%d F)", c, f }'; }
# temps_in_text: rewrites framework_tool's "NAME: 49 C" lines to the chosen unit first, the other in parentheses
temps_in_text() {
  awk -v u="$TEMP_UNIT" '{ if (match($0, /: *[0-9]+ C$/)) {
      c = $0; sub(/^.*: */, "", c); sub(/ C$/, "", c); f = int(c * 9 / 5 + 32 + 0.5)
      pre = $0; sub(/[0-9]+ C$/, "", pre)
      if (u == "F") printf "%s%d F (%d C)\n", pre, f, c; else printf "%s%d C (%d F)\n", pre, c, f
    } else print }'
}
have() { command -v "$1" > /dev/null 2>&1; }
read1() { cat "$1" 2> /dev/null | head -1; }

# the same text goes to the screen (with colour) and into the file (plain)
emit() { printf '%s\n' "$1"; FILE_TEXT+=("$(printf '%s' "$1" | sed $'s/\e\\[[0-9;]*m//g')"); }
heading() { emit ""; emit "${BOLD}== $1${OFF}"; [ -n "${2:-}" ] && emit "${DIM}   $2${OFF}"; }
note() { emit "   $1"; }
# finding LEVEL TEXT: OK, WARN, BAD or INFO
finding() {
  local c=$DIM m="·"
  case $1 in OK) c=$GREEN m="✓" ;; WARN) c=$YELLOW m="!" ;; BAD) c=$RED m="✗" ;; esac
  emit "  ${c}${m} $2${OFF}"
}
# run CMD...: the command's output, indented; says so when it fails
run() {
  local out rc
  out=$("$@" 2>&1); rc=$?
  if [ -n "$out" ]; then emit "$(printf '%s\n' "$out" | sed 's/^/   /')"; fi
  [ $rc != 0 ] && finding WARN "that command exited with $rc: $(echo "$*" | sed 's/^ft /framework_tool /') (an older framework_tool may not have this option)"
  return $rc
}

FT=
if have framework_tool; then FT=framework_tool
elif [ -x "$HOME/.cargo/bin/framework_tool" ]; then FT=$HOME/.cargo/bin/framework_tool; fi
ft() { # framework_tool with root, since it reads the controller
  if [ "$(id -u)" = 0 ] || [ $SUDO = 0 ]; then "$FT" "$@"; else sudo "$FT" "$@"; fi
}

emit "${BOLD}framework-check $(date '+%Y-%m-%d %H:%M')${OFF}"

# ---- the machine --------------------------------------------------------------------------------------------------
DMI=/sys/class/dmi/id
heading "Machine"
emit "   $(read1 $DMI/sys_vendor) $(read1 $DMI/product_name) $(read1 $DMI/product_version)"
emit "   CPU: $(lscpu 2> /dev/null | sed -n 's/^Model name:[ \t]*//p' | head -1)   kernel $(uname -r)"
BIOS=$(read1 $DMI/bios_version); BDATE=$(read1 $DMI/bios_date)
emit "   BIOS $BIOS ($BDATE)"
case $(read1 $DMI/sys_vendor) in
  *Framework*) ;;
  *) finding WARN "this does not look like a Framework laptop (vendor: $(read1 $DMI/sys_vendor)); the controller commands below may not work" ;;
esac
if [ -n "$BDATE" ]; then
  d=$(date -d "$(echo "$BDATE" | awk -F/ '{ print $3 "-" $1 "-" $2 }')" +%s 2> /dev/null)
  if [ -n "$d" ]; then
    age=$((($(date +%s) - d) / 86400))
    if [ $age -gt 365 ]; then finding WARN "the BIOS is $age days old: check for a newer one (fwupdmgr get-updates, or the Framework BIOS page)"
    else finding OK "the BIOS is $age days old"; fi
  fi
fi

# ---- power state from Linux ---------------------------------------------------------------------------------------
heading "Power as Linux sees it"
for ps in /sys/class/power_supply/*; do
  [ -d "$ps" ] || continue
  t=$(read1 "$ps/type")
  case $t in
    Mains | USB) emit "   $(basename "$ps"): $t, online=$(read1 "$ps/online")" ;;
    Battery) emit "   $(basename "$ps"): $(read1 "$ps/capacity")% $(read1 "$ps/status"), $(awk -v v="$(read1 "$ps/voltage_now")" 'BEGIN { printf "%.2f V", v / 1e6 }'), cycles $(read1 "$ps/cycle_count")" ;;
  esac
done
have powerprofilesctl && emit "   power profile: $(powerprofilesctl get 2> /dev/null)"
EPP=$(read1 /sys/devices/system/cpu/cpu0/cpufreq/energy_performance_preference); GOV=$(read1 /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor)
[ -n "$EPP$GOV" ] && emit "   energy preference: ${EPP:-?}, governor ${GOV:-?}"
for svc in thermald tlp auto-cpufreq power-profiles-daemon; do
  have systemctl && [ "$(systemctl is-active "$svc" 2> /dev/null)" = active ] && emit "   service running: $svc"
done

# ---- the clock now ------------------------------------------------------------------------------------------------
heading "CPU clock right now" "all cores at about 400 MHz while busy means the CPU is being held to its lowest speed"
FREQS=$(awk '/^cpu MHz/ { printf "%d\n", $4 }' /proc/cpuinfo | sort -n)
lo=$(echo "$FREQS" | head -1); hi=$(echo "$FREQS" | tail -1); n=$(echo "$FREQS" | wc -l)
emit "   $n threads, slowest $lo MHz, fastest $hi MHz"
read -r l1 _ < /proc/loadavg
emit "   load average $l1; busiest: $(ps -eo pcpu,comm --sort=-pcpu 2> /dev/null | sed -n '2,4p' | awk '{ printf "%s %s%%; ", $2, $1 }')"
if [ "$hi" -le 800 ]; then finding BAD "every core is at its lowest clock ($hi MHz at most)"
elif [ "$hi" -le 1500 ]; then finding WARN "the fastest core is only at $hi MHz"
else finding OK "the clock reaches $hi MHz"; fi

# ---- thermal zones and cooling devices in Linux -------------------------------------------------------------------
heading "Temperatures and cooling devices in Linux" "a cooling device above 0 means a temperature rule is holding something down"
for z in /sys/class/thermal/thermal_zone*; do
  [ -r "$z/temp" ] && emit "   $(read1 "$z/type"): $(temp_fmt "$(($(cat "$z/temp") / 1000))")"
done
active=0
for d in /sys/class/thermal/cooling_device*; do
  [ -r "$d/cur_state" ] || continue
  st=$(cat "$d/cur_state"); [ "${st:-0}" -gt 0 ] 2> /dev/null || continue
  active=1; finding WARN "cooling device active: $(read1 "$d/type") $st of $(read1 "$d/max_state")"
done
[ $active = 0 ] && finding OK "no cooling device is active"

# ---- the controller, through framework_tool ------------------------------------------------------------------------
if [ -z "$FT" ]; then
  heading "Embedded controller (framework_tool)"
  finding WARN "framework_tool is not installed, so the controller was not read"
  note "install it:   cargo install framework_tool"
  note "or download a release from https://github.com/FrameworkComputer/framework-system/releases and put it on your PATH"
  note "then run this script again"
else
  heading "Firmware versions" "BIOS, embedded controller and USB-C power controller versions"
  VERS=$(ft --versions 2>&1); emit "$(printf '%s\n' "$VERS" | sed 's/^/   /')"
  if printf '%s\n' "$VERS" | grep -Eq 'Current image:[[:space:]]*RO'; then
    finding WARN "the embedded controller reports its RO (read-only) image as the current one"
    note "On a 12th Gen Framework this reading was RO both while the CPU was stuck at 400 MHz and after a power cycle fixed it,"
    note "so it is probably normal for this controller and not the cause of a slow CPU. It does explain why the USB-C port"
    note "query (--pdports) fails with InvalidCommand: this controller and tool version do not offer it."
  elif printf '%s\n' "$VERS" | grep -Eq 'Current image:[[:space:]]*RW'; then
    finding OK "the embedded controller is running its normal RW image"
  fi
  heading "USB-C ports and the charger" "find the port the charger is on: its voltage, current and watts; a 60 W or larger charger is recommended"
  PDP=$(ft --pdports 2>&1); emit "$(printf '%s\n' "$PDP" | sed 's/^/   /')"
  if printf '%s\n' "$PDP" | grep -q InvalidCommand; then
    finding INFO "the controller does not answer the USB-C port query (InvalidCommand): the charger cannot be read this way"
    note "seen on this 12th Gen model even when the laptop ran normally; the Power section below shows the input current the controller allows"
  fi
  heading "Power" "battery state, whether a charger is present, charge or discharge rate"
  PWR=$(ft --power 2>&1); emit "$(printf '%s\n' "$PWR" | sed 's/^/   /')"
  inma=$(printf '%s\n' "$PWR" | sed -n 's/.*Chg Input Current:[[:space:]]*\([0-9][0-9]*\)mA.*/\1/p' | head -1)
  if [ -n "$inma" ]; then
    finding INFO "the controller allows the charger input up to $inma mA (about $((inma * 20 / 1000)) W at 20 V): this is the limit it set for the charger it sees"
  fi
  heading "Temperatures and fans (controller)" "any sensor near its limit, and whether the fan is spinning"
  THM=$(ft --thermal 2>&1); emit "$(printf '%s\n' "$THM" | temps_in_text | sed 's/^/   /')"
  rpm=$(printf '%s\n' "$THM" | sed -n 's/.*Fan:[[:space:]]*\([0-9][0-9]*\) RPM.*/\1/p' | sort -n | tail -1)
  mx=$(printf '%s\n' "$THM" | sed -n 's/.*:[[:space:]]*\([0-9][0-9]*\) C$/\1/p' | sort -n | tail -1)
  if [ -n "$rpm" ] && [ -n "$mx" ] && [ "$rpm" -gt 3000 ] && [ "$mx" -lt 60 ]; then
    finding WARN "the fan runs at $rpm RPM while the hottest sensor is only $(temp_fmt "$mx"): the controller is cooling harder than the temperatures call for"
  fi
  heading "Battery charge limit" "the percent the battery stops charging at (a 90% limit explains Not charging at 90%)"
  run ft --charge-limit
  heading "Power-delivery controller details" "what each USB-C port negotiated with its partner"
  run ft --pd-info
fi

# ---- firmware updates ----------------------------------------------------------------------------------------------
if [ $UPDATES = 1 ]; then
  heading "Firmware updates (fwupd)" "needs the network"
  if have fwupdmgr; then run fwupdmgr get-updates --no-reboot-check; else finding WARN "fwupdmgr is not installed"; fi
fi

# ---- what to look at ----------------------------------------------------------------------------------------------
heading "How to read this"
note "1. Charger: in the USB-C ports section, the charger port should show 20 V and a power of 60 W or more. A lower"
note "   wattage, or a port that shows no charger, points at the charger or cable; try another port and cable."
note "2. Temperatures: a hot sensor in the controller's list (not only the CPU) can make it hold the CPU down."
note "3. BIOS and firmware versions: old versions have had power and fan fixes; update from fwupd or Framework's site."
note "4. If the clock is stuck near 400 MHz while the temperatures are low, paste this whole report: the charger,"
note "   charge-limit and controller sections are what show whether the controller is limiting the CPU."

# ---- save ---------------------------------------------------------------------------------------------------------
if [ $SAVE = 1 ]; then
  HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
  name="framework-check-$(date '+%Y%m%d-%H%M%S').txt"
  if [ -z "$OUT" ]; then dest="$HERE/results/$name"
  elif [ -d "$OUT" ] || [ "${OUT%/}" != "$OUT" ]; then dest="${OUT%/}/$name"
  else dest=$OUT; fi
  if mkdir -p "$(dirname "$dest")" 2> /dev/null && printf '%s\n' "${FILE_TEXT[@]}" > "$dest" 2> /dev/null; then
    echo "Saved: $dest" >&2
  else
    echo "Could not save to $dest (use --out FILE, or --no-save)" >&2
  fi
fi
