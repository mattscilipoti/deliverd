#!/usr/bin/env bash
# perfcheck.sh: is this Linux laptop giving all the speed it can, on power and on battery? Read-only except for a short
# all-core load (a few seconds) to see what clock the CPU really reaches. Run it on the machine itself, not in a container.
#
#   tools/framework-laptop/perfcheck.sh                 power source, power profile, clock limits, a short load test, temperatures
#   tools/framework-laptop/perfcheck.sh --ollama        also: is Ollama using the machine well (threads, CPU used, swap, keep-alive, disk)
#   tools/framework-laptop/perfcheck.sh --no-load       skip the load test (the clock then shows idle speed, which is always low)
#   tools/framework-laptop/perfcheck.sh --secs 10       how long the load test runs (default 8)
#   tools/framework-laptop/perfcheck.sh --paste         only the plain-text block to paste into a chat, no colour
#   tools/framework-laptop/perfcheck.sh --plain         no colour on the screen
#   tools/framework-laptop/perfcheck.sh --temp-unit C   temperatures: the unit shown first (F or C; default F, or set DELIVERD_TEMP_UNIT=C). The other unit
#                                      follows in parentheses, e.g. 190 F (88 C); long lists show only the first unit.
#   tools/framework-laptop/perfcheck.sh --heat [SECS]   a heat test: full load for SECS (default 60) then 10 s of rest, sampled every second: temperature,
#                                      clock, CPU watts, fan speed and the CPU's thermal status. It says when the clock first fell,
#                                      when it first throttled, whether the fan was flat out while the CPU kept heating, and how fast
#                                      it cooled. Run with sudo (and msr-tools) to add the CPU's own thermal status and headroom.
#   tools/framework-laptop/perfcheck.sh --cap-test [W,W,..]   the same full load at several CPU sustained-power caps (default: the current one, then 80, 65
#                                      and 50% of it), to see whether a lower cap keeps the speed and runs cooler. Needs root: it changes
#                                      the limit through /sys and puts it back when it ends or is interrupted.
#   tools/framework-laptop/perfcheck.sh --thread-test [N,N,..]  the same load with several thread counts (default: all threads, then 12, 8, 6, 4)
#                                      Both tests use busy loops (a compute-only measure) unless you give --model NAME, which uses real
#                                      Ollama text generation and reports tokens per second. Also: --case-secs S (default 40; the last half
#                                      is measured), --threads N (threads for --cap-test; default all, or 12 with --model),
#                                      --tokens N (tokens per request with --model, default 128). They take several minutes.
#   tools/framework-laptop/perfcheck.sh --sudo          on a Framework laptop, let framework_tool ask for your sudo password (otherwise it is only
#                                      used when sudo needs no password, or when this script is run with sudo)
#   tools/framework-laptop/perfcheck.sh --power         only power: source, battery health, charge limit, power flow over time, charger, CPU watts
#   tools/framework-laptop/perfcheck.sh --watch [SECS] watch for changes (default 60 s): charger plugged and unplugged, battery state, power profile,
#                                      screen brightness, CPU clock. Use it when the screen dims and brightens by itself.
#   tools/framework-laptop/perfcheck.sh --out FILE      save the report here (a file name, or a folder to put it in)
#   tools/framework-laptop/perfcheck.sh --no-save       do not save a file
#
# On a Framework laptop with framework_tool installed (on the PATH or in ~/.cargo/bin), a section "Embedded controller" adds what
# the laptop's own controller says: charger input limit, fan and temperatures, battery charge limit, firmware image.
#
# The report is saved next to the script, in results/, as perfcheck-<charger or battery>-<date>-<time>.txt:
# the plain-text block plus the raw output of a few commands, so it can be reviewed later or shared. Run it once on the
# charger and once on battery and keep both files.
#
# Colour: green is as good as it gets, yellow is worth a look, red is costing you speed. On battery the machine is
# expected to be slower, so the same finding is yellow there and red on the charger.
# The plain-text block at the end ("PASTE THIS") has the same facts without colour; copy it from there.
# Run it twice, once on the charger and once on battery, to compare. Run it while a model is working for --ollama.

set -u

settings_help() {
  cat << 'HELP'

SETTINGS THAT DECIDE HOW FAST THE CPU RUNS (this script only reads them; the commands below change them, most need sudo)
Changes made by writing to /sys last until the next reboot. To keep one, set it in your power tool (power-profiles-daemon,
TLP, or the BIOS) instead.

  Power profile (power-profiles-daemon, the usual one on Ubuntu and Fedora)
    powerprofilesctl get                       the active profile: power-saver, balanced or performance
    powerprofilesctl list                      the profiles on offer, and whether one is being held back ("Degradation")
    powerprofilesctl set performance           use all the speed; on a laptop the fans run more and the battery drains faster
  Firmware profile (some laptops, instead of or as well as the above)
    cat /sys/firmware/acpi/platform_profile
    echo performance | sudo tee /sys/firmware/acpi/platform_profile       (low-power, balanced, performance)
  Energy preference (how much speed the CPU is asked for, per core; "performance" is the most)
    cat /sys/devices/system/cpu/cpu0/cpufreq/energy_performance_preference
    echo performance | sudo tee /sys/devices/system/cpu/cpu*/cpufreq/energy_performance_preference
  Governor (with intel_pstate "powersave" is normal and the preference above decides; with other drivers use performance)
    cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor
    echo performance | sudo tee /sys/devices/system/cpu/cpu*/cpufreq/scaling_governor
  Turbo boost (1 = turbo off, which caps the CPU at its base clock)
    cat /sys/devices/system/cpu/intel_pstate/no_turbo
    echo 0 | sudo tee /sys/devices/system/cpu/intel_pstate/no_turbo
  Maximum performance percentage (below 100 caps the clock)
    cat /sys/devices/system/cpu/intel_pstate/max_perf_pct
    echo 100 | sudo tee /sys/devices/system/cpu/intel_pstate/max_perf_pct
  Highest clock allowed (should equal the top clock this script prints)
    cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_max_freq
    cat /sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq
    echo "$(cat /sys/devices/system/cpu/cpu0/cpufreq/cpuinfo_max_freq)" | sudo tee /sys/devices/system/cpu/cpu*/cpufreq/scaling_max_freq
  What the CPU is really doing (watch it while a job runs; needs the linux-tools or turbostat package)
    sudo turbostat --quiet --interval 2        Bzy_MHz is the real clock, PkgWatt the power, and the last columns show limits
    watch -n1 "grep MHz /proc/cpuinfo | sort -t: -k2 -n | tail -3"
  Charger and firmware (when the clock is low but the CPU is cool, this is the usual cause)
    A charger below the laptop's rating makes the firmware slow the CPU: use the one it came with. Check the BIOS for a
    "power limit", "thermal management" or "battery charge limit" setting, and update the BIOS (fwupdmgr update).
  Heat: keep the vents clear, raise the back of the laptop, close heavy programs, and clean the fan if it is old.
  Ollama: keep the model loaded between requests and run one at a time
    sudo systemctl edit ollama             then add:   [Service]
                                                      Environment="OLLAMA_KEEP_ALIVE=60m"
                                                      Environment="OLLAMA_NUM_PARALLEL=1"
    sudo systemctl restart ollama
HELP
}

SECS=8 LOAD=1 OLLAMA=0 PASTE_ONLY=0 COLOR=1 SAVE=1 OUT= POWERONLY=0 WATCH=0 ASKSUDO=0 HEAT=0 CAPTEST=0 THREADTEST=0 CAPLIST= THRLIST= OLL_MODEL= CASE_SECS=40 BUSY_THREADS= OLL_TOKENS=128 TEMP_UNIT=${DELIVERD_TEMP_UNIT:-F}
while [ $# -gt 0 ]; do
  case $1 in
    --ollama) OLLAMA=1 ;;
    --no-load) LOAD=0 ;;
    --secs) shift; SECS=${1:-8} ;;
    --paste) PASTE_ONLY=1 ;;
    --plain | --no-color) COLOR=0 ;;
    --out) shift; OUT=${1:-} ;;
    --no-save) SAVE=0 ;;
    --sudo) ASKSUDO=1 ;;
    --cap-test) CAPTEST=1; case ${2:-} in '' | -*) ;; *) shift; CAPLIST=$1 ;; esac ;;
    --thread-test) THREADTEST=1; case ${2:-} in '' | -*) ;; *) shift; THRLIST=$1 ;; esac ;;
    --model) shift; OLL_MODEL=${1:-} ;;
    --case-secs) shift; CASE_SECS=${1:-40} ;;
    --threads) shift; BUSY_THREADS=${1:-} ;;
    --tokens) shift; OLL_TOKENS=${1:-128} ;;
    --heat) HEAT=60; case ${2:-} in '' | -*) ;; *) shift; HEAT=$1 ;; esac ;;
    --temp-unit) shift; TEMP_UNIT=${1:-F} ;;
    --power) POWERONLY=1 ;;
    --watch) WATCH=60; case ${2:-} in '' | -*) ;; *) shift; WATCH=$1 ;; esac ;;
    -h | --help) sed -n '2,/^$/p' "$0" | sed 's/^# \{0,1\}//'; settings_help; exit 0 ;;
    *) echo "unknown option $1 (try --help)" >&2; exit 2 ;;
  esac
  shift
done
case ${TEMP_UNIT^^} in F | C) TEMP_UNIT=${TEMP_UNIT^^} ;; *) echo "temperature unit must be F or C, not $TEMP_UNIT" >&2; exit 2 ;; esac
{ [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; } || COLOR=0
[ $PASTE_ONLY = 1 ] && COLOR=0

if [ $COLOR = 1 ]; then
  GREEN=$'\e[32m' YELLOW=$'\e[33m' RED=$'\e[31m' BOLD=$'\e[1m' DIM=$'\e[2m' OFF=$'\e[0m'
else
  GREEN= YELLOW= RED= BOLD= DIM= OFF=
fi

PASTE=()
SCREEN=()
TIPS=()
# tip TEXT: something to try. Printed together at the end; nothing is changed by this script.
tip() { TIPS+=("$1"); }

# say LEVEL LABEL VALUE [NOTE]: one finding. LEVEL is OK, WARN, BAD or INFO.
say() {
  local level=$1 label=$2 value=$3 note=${4:-} mark colour
  case $level in
    OK) mark="✓" colour=$GREEN ;;
    WARN) mark="!" colour=$YELLOW ;;
    BAD) mark="✗" colour=$RED ;;
    *) mark="·" colour=$DIM ;;
  esac
  SCREEN+=("$(printf '  %s%s%s %-26s %s%s%s' "$colour" "$mark" "$OFF" "$label" "$colour" "$value" "$OFF")${note:+  ${DIM}${note}${OFF}}")
  PASTE+=("$(printf '%-4s %-26s %s%s' "$level" "$label" "$value" "${note:+  ($note)}")")
}
section() { SCREEN+=("" "${BOLD}$1${OFF}"); PASTE+=("" "== $1"); }

have() { command -v "$1" > /dev/null 2>&1; }
read1() { cat "$1" 2> /dev/null | head -1; }

# framework_tool: the open-source tool that reads a Framework laptop's embedded controller (EC)
FT=
if have framework_tool; then FT=$(command -v framework_tool)
elif [ -x "$HOME/.cargo/bin/framework_tool" ]; then FT=$HOME/.cargo/bin/framework_tool; fi
# ft ARGS: framework_tool with root, which it needs to reach the controller. Without --sudo, only if sudo needs no password.
ft() {
  if [ "$(id -u)" = 0 ]; then "$FT" "$@"
  elif [ $ASKSUDO = 1 ]; then sudo "$FT" "$@"
  else sudo -n "$FT" "$@"; fi
}
# temp_fmt C: a temperature (given in degrees C) in the chosen unit first and the other in parentheses: 190 F (88 C)
temp_fmt() { awk -v c="$1" -v u="$TEMP_UNIT" 'BEGIN { f = int(c * 9 / 5 + 32 + 0.5); if (u == "F") printf "%d F (%d C)", f, c; else printf "%d C (%d F)", c, f }'; }
# temp_delta C: a temperature DIFFERENCE (degrees C) in the chosen unit first: 18 F (10 C)
temp_delta() { awk -v c="$1" -v u="$TEMP_UNIT" 'BEGIN { f = int(c * 9 / 5 + 0.5); if (u == "F") printf "%d F (%d C)", f, c; else printf "%d C (%d F)", c, f }'; }
# temp_short C: only the chosen unit, for lists where room is short
temp_short() { awk -v c="$1" -v u="$TEMP_UNIT" 'BEGIN { if (u == "F") printf "%d F", int(c * 9 / 5 + 32 + 0.5); else printf "%d C", c }'; }

# ---- the machine ----------------------------------------------------------------------------------------------------
CPU_MODEL=$(lscpu 2> /dev/null | sed -n 's/^Model name:[ \t]*//p' | head -1)
[ -n "$CPU_MODEL" ] || CPU_MODEL=$(sed -n 's/^model name[ \t]*: //p' /proc/cpuinfo | head -1)
LOGICAL=$(nproc 2> /dev/null || echo 1)
PHYSICAL=$(lscpu -p=CORE,SOCKET 2> /dev/null | grep -v '^#' | sort -u | wc -l)
[ "${PHYSICAL:-0}" -gt 0 ] || PHYSICAL=$LOGICAL
KERNEL=$(uname -r)
CPUDIR=/sys/devices/system/cpu
RAPL=/sys/class/powercap/intel-rapl:0
MAXKHZ=$(read1 $CPUDIR/cpu0/cpufreq/cpuinfo_max_freq)
if [ -z "$MAXKHZ" ]; then
  m=$(lscpu 2> /dev/null | sed -n 's/^CPU max MHz:[ \t]*//p' | head -1)
  [ -n "$m" ] && MAXKHZ=$(awk -v m="$m" 'BEGIN { printf "%d", m * 1000 }')
fi

# ---- power source ---------------------------------------------------------------------------------------------------
ON_AC=unknown
BATTERY_PCT=
BATDIR=
BATTERY_STATUS=
BATTERY_HEALTH=
for ps in /sys/class/power_supply/*; do
  [ -d "$ps" ] || continue
  type=$(read1 "$ps/type")
  if [ "$type" = Mains ] || [ "$type" = USB ]; then
    [ "$(read1 "$ps/online")" = 1 ] && ON_AC=yes
    [ "$ON_AC" = unknown ] && ON_AC=no
  elif [ "$type" = Battery ] && [ -z "$BATTERY_PCT" ]; then
    BATDIR=$ps
    BATTERY_PCT=$(read1 "$ps/capacity")
    BATTERY_STATUS=$(read1 "$ps/status")
    full=$(read1 "$ps/energy_full")
    design=$(read1 "$ps/energy_full_design")
    [ -z "$full" ] && full=$(read1 "$ps/charge_full") && design=$(read1 "$ps/charge_full_design")
    if [ -n "$full" ] && [ -n "${design:-}" ] && [ "$design" -gt 0 ] 2> /dev/null; then
      BATTERY_HEALTH=$(awk -v f="$full" -v d="$design" 'BEGIN { printf "%d", f * 100 / d }')
    fi
  fi
done
if [ "$ON_AC" = unknown ] && [ -n "$BATTERY_STATUS" ]; then
  case $BATTERY_STATUS in Discharging) ON_AC=no ;; *) ON_AC=yes ;; esac
fi
# batt_watts: how fast the battery is charging or discharging, in watts (empty when the machine does not say)
batt_watts() {
  [ -n "$BATDIR" ] || return
  local p v i
  p=$(read1 "$BATDIR/power_now")
  if [ -z "$p" ] || [ "$p" = 0 ]; then
    v=$(read1 "$BATDIR/voltage_now"); i=$(read1 "$BATDIR/current_now")
    [ -n "$v" ] && [ -n "$i" ] && p=$(awk -v v="$v" -v i="$i" 'BEGIN { printf "%d", v / 1e6 * i }')
  fi
  [ -n "$p" ] && awk -v p="$p" 'BEGIN { if (p < 0) p = -p; printf "%.1f", p / 1e6 }'
}
# pd_watts: the most a USB-C charger offers (its power-delivery source capabilities), in watts, when the kernel shows them
pd_watts() {
  local d v i best=0 w
  for d in /sys/class/typec/port*-partner/usb_power_delivery/source-capabilities/*/ /sys/class/usb_power_delivery/pd*/source-capabilities/*/; do
    [ -r "${d}voltage" ] && [ -r "${d}maximum_current" ] || continue
    v=$(tr -dc 0-9 < "${d}voltage"); i=$(tr -dc 0-9 < "${d}maximum_current")
    [ -n "$v" ] && [ -n "$i" ] || continue
    w=$((v * i / 1000000))
    [ "$w" -gt "$best" ] && best=$w
  done
  [ "$best" -gt 0 ] && echo "$best"
}
# a finding that costs speed: red on the charger, yellow on battery (where it is expected)
slow() { if [ "$ON_AC" = no ]; then echo WARN; else echo BAD; fi; }

# msr_pkg_therm: the CPU package's thermal status register (IA32_PACKAGE_THERM_STATUS) as a number; needs root and msr-tools
msr_pkg_therm() {
  have rdmsr && [ "$(id -u)" = 0 ] || return 1
  [ -e /dev/cpu/0/msr ] || modprobe msr 2> /dev/null
  local v; v=$(rdmsr -p 0 0x1b1 2> /dev/null) || return 1
  echo $((16#$v))
}
# therm_status: "NOW|EARLIER|HEADROOM": what the CPU says is limiting it right now, since the last reset of the log bits, and how many
# degrees C it is below the point where it starts to throttle. Returns 1 when it cannot be read.
therm_status() {
  local v bit now= log= head
  local -a names=([0]=thermal [2]=PROCHOT [4]=critical-temp [6]=threshold-1 [8]=threshold-2 [10]=power-limit)
  v=$(msr_pkg_therm) || return 1
  for bit in 0 2 4 6 8 10; do
    [ $(( (v >> bit) & 1 )) = 1 ] && now="${now:+$now, }${names[$bit]}"
    [ $(( (v >> (bit + 1)) & 1 )) = 1 ] && log="${log:+$log, }${names[$bit]}"
  done
  head=$(( (v >> 16) & 127 ))
  echo "${now:-none}|${log:-none}|$head"
}
# pcie_cooling_info: one tab-separated line for each PCIe link the kernel has slowed to shed heat or power: address, what it is, the facts
pcie_cooling_info() {
  local d type st mx addr short cur max w desc sec kids
  for d in /sys/class/thermal/cooling_device*; do
    type=$(read1 "$d/type"); case $type in PCIe_Port_Link_Speed_*) ;; *) continue ;; esac
    st=$(read1 "$d/cur_state"); [ "${st:-0}" -gt 0 ] 2> /dev/null || continue
    mx=$(read1 "$d/max_state"); addr=${type#PCIe_Port_Link_Speed_}; short=${addr#0000:}
    cur=$(read1 "/sys/bus/pci/devices/$addr/current_link_speed"); max=$(read1 "/sys/bus/pci/devices/$addr/max_link_speed"); w=$(read1 "/sys/bus/pci/devices/$addr/current_link_width")
    desc= kids=
    if have lspci; then
      desc=$(lspci -s "$short" 2> /dev/null | cut -d' ' -f2- | cut -c1-70)
      sec=$(lspci -v -s "$short" 2> /dev/null | sed -n 's/.*secondary=\([0-9a-f][0-9a-f]\).*/\1/p' | head -1)
      [ -n "$sec" ] && kids=$(lspci -s "$sec:" 2> /dev/null | cut -d' ' -f2- | cut -c1-70 | tr '\n' ';')
    fi
    printf '%s\t%s\t%s\n' "$short" "${desc:-PCIe port}" "link now ${cur:-?} x${w:-?} (up to ${max:-?}), slowed to step $st of $mx to shed heat or power${kids:+; behind it: $kids}"
  done
}
emit_pcie_notes() { # emit_pcie_notes TEXT (the output of pcie_cooling_info)
  local short desc note
  while IFS=$'\t' read -r short desc note; do [ -n "$short" ] && say INFO "Link slowed at $short" "$desc" "$note"; done <<< "$1"
}


section "Machine"
DMI=/sys/class/dmi/id
MODEL=$(printf '%s %s %s' "$(read1 $DMI/sys_vendor)" "$(read1 $DMI/product_name)" "$(read1 $DMI/product_version)")
[ -n "${MODEL// /}" ] && say INFO "Laptop" "$MODEL" "look up its charger rating (watts) and which USB-C ports charge at full power"
case $MODEL in
  *Framework*) [ -z "$FT" ] && tip "Framework laptop: the open-source framework_tool (cargo install framework_tool, or from github.com/FrameworkComputer/framework-system) reads the embedded controller: sudo framework_tool --pdports shows the charger it negotiated, --charge-limit the battery limit, --thermal the temperatures, --power the power state. Keep the BIOS current (fwupdmgr update) and use a 60 W or larger USB-C PD charger" ;;
esac
say INFO "CPU" "$CPU_MODEL" "$PHYSICAL cores, $LOGICAL threads, kernel $KERNEL"
[ -n "$MAXKHZ" ] && say INFO "Top clock" "$((MAXKHZ / 1000)) MHz" "the most one core can reach"

section "Power"
case $ON_AC in
  yes) say OK "Power source" "on the charger" ;;
  no) say WARN "Power source" "on battery" "slower is expected here; run again on the charger to see the best case" ;;
  *) say INFO "Power source" "unknown" "no battery or charger information visible (a desktop, or not the host)" ;;
esac
if [ -n "$BATTERY_PCT" ]; then
  lvl=INFO
  [ "$BATTERY_PCT" -lt 20 ] 2> /dev/null && lvl=WARN
  say $lvl "Battery" "$BATTERY_PCT% $BATTERY_STATUS"
  if [ -n "$BATTERY_HEALTH" ]; then
    lvl=OK
    [ "$BATTERY_HEALTH" -lt 80 ] && lvl=WARN
    say $lvl "Battery health" "$BATTERY_HEALTH% of its design capacity" "a worn battery can cut the power the CPU may draw"
    [ "$lvl" = WARN ] && tip "Battery holds $BATTERY_HEALTH% of its design capacity: a worn battery can make the firmware limit CPU power; a new battery may help"
  fi
fi

if [ -n "$BATTERY_PCT" ]; then
  bw=$(batt_watts)
  if [ -n "$bw" ]; then
    case $BATTERY_STATUS in
      Charging) say INFO "Battery flow" "charging at $bw W" "power going into the battery, on top of what the laptop uses" ;;
      Discharging) say INFO "Battery flow" "discharging at $bw W" "the laptop is running from the battery" ;;
      *) say INFO "Battery flow" "$BATTERY_STATUS, $bw W" ;;
    esac
  fi
fi
PDW=$(pd_watts)
[ -n "$PDW" ] && say INFO "USB-C charger offers" "up to $PDW W" "the most the charger can supply"
# chg_watts: what the charger is delivering right now, and the most it offers, in watts ("now max"; either may be empty)
chg_watts() {
  local ps type vn in vm im now= max=
  for ps in /sys/class/power_supply/*; do
    [ -d "$ps" ] || continue
    type=$(read1 "$ps/type")
    { [ "$type" = Mains ] || [ "$type" = USB ]; } || continue
    [ "$(read1 "$ps/online")" = 1 ] || continue
    vn=$(read1 "$ps/voltage_now"); in=$(read1 "$ps/current_now"); vm=$(read1 "$ps/voltage_max"); im=$(read1 "$ps/current_max")
    [ -n "$vn" ] && [ -n "$in" ] && [ "$vn" -gt 0 ] 2> /dev/null && now=$(awk -v v="$vn" -v i="$in" 'BEGIN { printf "%.1f", v / 1e6 * i / 1e6 }')
    [ -n "$vm" ] && [ -n "$im" ] && [ "$vm" -gt 0 ] 2> /dev/null && max=$(awk -v v="$vm" -v i="$im" 'BEGIN { printf "%.0f", v / 1e6 * i / 1e6 }')
  done
  echo "${now:--} ${max:--}"
}
for ps in /sys/class/power_supply/*; do
  [ -d "$ps" ] || continue
  type=$(read1 "$ps/type")
  { [ "$type" = Mains ] || [ "$type" = USB ]; } || continue
  say INFO "Charger ($(basename "$ps"))" "online=$(read1 "$ps/online")$(read1 "$ps/usb_type" | sed 's/^./, &/')" "$(read1 "$ps/voltage_now" | awk '{ if ($1 > 0) printf "%.1f V", $1 / 1e6 }') $(read1 "$ps/current_now" | awk '{ if ($1 > 0) printf "%.2f A", $1 / 1e6 }')"
done
read -r CHG_NOW CHG_MAX <<< "$(chg_watts)"
if [ "$CHG_NOW" != - ]; then
  say INFO "Charger delivering now" "$CHG_NOW W" "what the laptop draws from it, including charging the battery (a battery at its charge limit draws none)"
  HAVE_CHARGER_W=1
fi
if [ "$CHG_MAX" != - ]; then
  say INFO "Charger offers" "up to $CHG_MAX W" "the most the charger can supply"
  HAVE_CHARGER_W=1
fi
if [ "$ON_AC" = yes ] && [ -z "${HAVE_CHARGER_W:-}" ] && [ -z "$PDW" ]; then
  say INFO "Charger wattage" "not reported by this laptop" "read it from the charger label; the load test below shows whether it keeps up"
fi

# the CPU's sustained power limit and its averaging window (what a cap set by hand or by cpu-power-cap.service changes)
for c in ${RAPL:-/sys/class/powercap/intel-rapl:0}/constraint_*_name; do
  [ -r "$c" ] && [ "$(read1 "$c")" = long_term ] || continue
  plw=$(read1 "${c%_name}_power_limit_uw"); pwu=$(read1 "${c%_name}_time_window_us")
  if [ -n "$plw" ] && [ "$plw" -gt 0 ] 2> /dev/null; then
    plw=$((plw / 1000000)); pwu=$(awk -v w="${pwu:-0}" 'BEGIN { printf "%.3g", w / 1000000 }')
    if [ "$plw" -ge 100 ]; then
      say INFO "CPU power limit" "$plw W over $pwu s" "sustained limit as the BIOS set it; it does not hold the CPU back (a lower one can be set, see --cap-test)"
    else
      say INFO "CPU power limit" "$plw W over $pwu s" "sustained limit now set"
    fi
  fi
  break
done

# helpers used by more than one mode
freqs() { # one MHz figure per CPU
  local f out=
  for f in $CPUDIR/cpu[0-9]*/cpufreq/scaling_cur_freq; do
    [ -r "$f" ] && out="$out $(($(cat "$f") / 1000))"
  done
  if [ -z "$out" ]; then out=$(awk '/^cpu MHz/ { printf "%d ", $4 }' /proc/cpuinfo); fi
  echo $out
}
stats() { awk '{ for (i = 1; i <= NF; i++) { s += $i; if ($i > m) m = $i; n++ } } END { if (n) printf "%d %d", m, s / n; else printf "0 0" }'; } # max, average
temp_c() { # the hottest sensor, in degrees C
  local z t best=0
  for z in /sys/class/thermal/thermal_zone*/temp; do
    [ -r "$z" ] || continue
    t=$(($(cat "$z") / 1000))
    [ "$t" -gt "$best" ] && best=$t
  done
  if [ "$best" = 0 ] && have sensors; then best=$(sensors 2> /dev/null | grep -Eo '\+[0-9]+\.[0-9]+°C' | tr -d '+°C' | cut -d. -f1 | sort -n | tail -1); fi
  echo "${best:-0}"
}
throttles() { cat $CPUDIR/cpu*/thermal_throttle/*_throttle_count 2> /dev/null | awk '{ s += $1 } END { print s + 0 }'; }

section "What else may limit it"
for svc in thermald tlp auto-cpufreq power-profiles-daemon; do
  have systemctl && st=$(systemctl is-active "$svc" 2> /dev/null) && [ "$st" = active ] && say INFO "Service" "$svc is running" "it can set clock or power limits"
done
ST=$(read1 $CPUDIR/intel_pstate/status)
[ -n "$ST" ] && say INFO "intel_pstate mode" "$ST"
MINF=$(read1 $CPUDIR/cpu0/cpufreq/scaling_min_freq)
[ -n "$MINF" ] && [ -n "$MAXKHZ" ] && say INFO "Clock floor" "$((MINF / 1000)) MHz"
cooling_active() { # cooling devices that are working now (thermald and the kernel use them to hold the clock or power down)
  local d st
  for d in /sys/class/thermal/cooling_device*; do
    [ -r "$d/cur_state" ] || continue
    st=$(cat "$d/cur_state" 2> /dev/null)
    [ "${st:-0}" -gt 0 ] 2> /dev/null && echo "$(cat "$d/type" 2> /dev/null) $st/$(read1 "$d/max_state")"
  done | tr '\n' ';'
}
limit_reasons() { # why the CPU holds its clock back (the CPU's own report; needs root and msr-tools)
  have rdmsr && [ "$(id -u)" = 0 ] || return 1
  [ -e /dev/cpu/0/msr ] || modprobe msr 2> /dev/null
  local v names n out= bit
  v=$(rdmsr -p 0 0x64f 2> /dev/null) || return 1
  v=$((16#$v))
  names=(PROCHOT thermal "" "" residency "average-thermal" "VR-thermal" "VR-current" other "" PL1 PL2 max-turbo turbo-attenuation)
  for bit in 0 1 4 5 6 7 8 10 11 12 13; do
    [ $(( (v >> bit) & 1 )) = 1 ] && out="$out ${names[$bit]}(now)"
    [ $(( (v >> (bit + 16)) & 1 )) = 1 ] && out="$out ${names[$bit]}(earlier)"
  done
  echo "${out:-none}"
}
bd_prochot() { # is "bidirectional PROCHOT" on: the laptop controller or battery may then slow the CPU to its lowest clock (needs root and msr-tools)
  have rdmsr && [ "$(id -u)" = 0 ] || return 1
  [ -e /dev/cpu/0/msr ] || modprobe msr 2> /dev/null
  local v; v=$(rdmsr -p 0 0x1fc 2> /dev/null) || return 1
  [ $(( 16#$v & 1 )) = 1 ] && echo on || echo off
}
kernel_log() { dmesg 2> /dev/null || journalctl -k -b --no-pager 2> /dev/null; }
KPATTERN='throttl|prochot|power limit|thermal.*limit|thermal.*trip|mce'
kmsg=$(kernel_log | grep -iE "$KPATTERN" | tail -3)
if [ -n "$kmsg" ]; then
  say WARN "Kernel messages" "found" "$(echo "$kmsg" | tr '\n' '|' | cut -c1-300)"
else
  say OK "Kernel messages" "no throttling or limit messages" "dmesg may need sudo to read"
fi
zones=$(for z in /sys/class/thermal/thermal_zone*; do [ -r "$z/temp" ] && printf '%s %s; ' "$(read1 "$z/type")" "$(temp_short "$(($(cat "$z/temp") / 1000))")"; done 2> /dev/null)
[ -n "$zones" ] && say INFO "Thermal zones" "$zones" "$TEMP_UNIT only here, to save room"
cool=$(cooling_active)
if [ -n "$cool" ]; then say WARN "Cooling devices active" "$cool" "something is holding the clock or power down (thermald or the kernel)"; else say OK "Cooling devices active" "none"; fi
emit_pcie_notes "$(pcie_cooling_info)"
say INFO "Busiest now" "$(ps -eo pcpu,comm --sort=-pcpu 2> /dev/null | sed -n '2,4p' | awk '{ printf "%s %s%%; ", $2, $1 }')" "before the load test"
swapby=$(for f in /proc/[0-9]*/status; do awk '/^Name/ { n = $2 } /^VmSwap/ { print n, $2 }' "$f" 2> /dev/null; done | awk '{ a[$1] += $2 } END { for (k in a) if (a[k] > 51200) printf "%s %d MB\n", k, a[k] / 1024 }' | sort -k2 -n -r | head -6 | tr '\n' ';')
[ -n "$swapby" ] && say INFO "Most in swap" "$swapby" "programs with over 50 MB in swap, added up by name"

# ---- --watch: what changes over time ------------------------------------------------------------------------------------
watch_changes() {
  local secs=$1 end now i n=5 ac bs prof bright mhz
  local names=("charger online" "battery status" "power profile" "screen brightness" "fastest core MHz")
  local last=("" "" "" "" "") first=() cur events=() flips=0 bflips=0 profs=0 brights=0
  local acdir bl blmax
  for ps in /sys/class/power_supply/*; do
    case $(read1 "$ps/type") in Mains | USB) acdir=$ps; break ;; esac
  done
  for bl in /sys/class/backlight/*; do [ -d "$bl" ] && { blmax=$(read1 "$bl/max_brightness"); break; }; done
  [ $PASTE_ONLY = 1 ] || echo "  watching for $secs s; leave the machine as it is and note when the screen changes..." >&2
  end=$(( $(date +%s) + secs ))
  while [ "$(date +%s)" -lt "$end" ]; do
    cur=("$([ -n "${acdir:-}" ] && read1 "$acdir/online")" "$(read1 "${BATDIR:-/nonexistent}/status")" "$(have powerprofilesctl && powerprofilesctl get 2> /dev/null)"
      "$([ -n "${bl:-}" ] && echo "$(read1 "$bl/brightness")/${blmax:-?}")" "$(freqs | tr ' ' '\n' | sort -n | tail -1)")
    [ ${#first[@]} = 0 ] && first=("${cur[@]}")
    for ((i = 0; i < n; i++)); do
      [ "${cur[$i]}" = "${last[$i]}" ] && continue
      if [ -n "${last[$i]}" ] || [ "$i" = 4 ] && [ -n "${last[$i]}" ]; then
        # the clock changes constantly: only a drop to or from its lowest speed is worth a line
        if [ "$i" = 4 ]; then
          { [ "${cur[$i]:-0}" -le 800 ] 2> /dev/null && [ "${last[$i]:-0}" -gt 800 ] 2> /dev/null; } || { [ "${cur[$i]:-0}" -gt 800 ] 2> /dev/null && [ "${last[$i]:-0}" -le 800 ] 2> /dev/null; } || { last[$i]=${cur[$i]}; continue; }
        fi
        events+=("$(date +%H:%M:%S) ${names[$i]}: ${last[$i]} -> ${cur[$i]}")
        case $i in 0) flips=$((flips + 1)) ;; 1) bflips=$((bflips + 1)) ;; 2) profs=$((profs + 1)) ;; 3) brights=$((brights + 1)) ;; esac
      fi
      last[$i]=${cur[$i]}
    done
    sleep 0.3
  done
  section "Changes over $secs s"
  say INFO "Started with" "charger=${first[0]:-?} battery=${first[1]:-?} profile=${first[2]:-?} brightness=${first[3]:-?} fastest=${first[4]:-?} MHz"
  say INFO "Ended with" "charger=${last[0]:-?} battery=${last[1]:-?} profile=${last[2]:-?} brightness=${last[3]:-?} fastest=${last[4]:-?} MHz"
  local e
  for e in "${events[@]:0:40}"; do say INFO "change" "$e"; done
  [ ${#events[@]} = 0 ] && say OK "Changes" "none: the charger, battery, profile and brightness stayed the same"
  if [ $flips -gt 0 ]; then
    say BAD "Charger connection" "changed $flips times" "the laptop saw the charger come and go: a loose or faulty cable, port or charger"
    tip "The charger connection flipped $flips times: reseat the USB-C cable on both ends, try another port and cable, and try another charger. A charger that drops out makes the laptop switch to battery rules (dimmed screen, power-saver profile, slow CPU) and back"
  else
    say OK "Charger connection" "steady"
  fi
  if [ $bflips -gt 4 ] && [ "${last[0]:-}" = 1 ]; then
    say WARN "Battery status" "flipped $bflips times on the charger" "the laptop is using more than the charger gives at its peaks, so the battery tops it up and recharges again"
    tip "The battery flips between charging and discharging on the charger: under this load the laptop wants more power than the charger supplies. Use fewer threads (num_thread 8 ran as fast as 12 here and draws less), or a USB-C PD charger of 100 W if the laptop supports it"
  fi
  [ $profs -gt 0 ] && say WARN "Power profile" "changed $profs times" "something is switching profiles (often when the charger comes and goes)"
  [ $brights -gt 0 ] && say WARN "Screen brightness" "changed $brights times" "by you, automatic brightness, or a power rule"
  local k
  k=$( (journalctl -k -b --no-pager -o short-iso 2> /dev/null || dmesg 2> /dev/null) | grep -iE 'ac adapter|power.supply|ucsi|typec|charger|pd[0-9]+|plug|unplug|overcurrent|over-current|vbus' | tail -12)
  if [ -n "$k" ]; then
    say INFO "Kernel messages about power" "last lines" "events about the charger and USB-C ports"
    while IFS= read -r line; do say INFO "  kernel" "${line:0:200}"; done <<< "$k"
  fi
}

# ---- --power: only the power facts, sampled over time -----------------------------------------------------------------
power_detail() {
  section "Power detail"
  local f E0= E1= S0= S1=
  if [ -n "$BATDIR" ]; then
    local tech cyc volt temp lim thr nowE fullE desE
    tech=$(read1 "$BATDIR/technology"); cyc=$(read1 "$BATDIR/cycle_count"); volt=$(read1 "$BATDIR/voltage_now"); temp=$(read1 "$BATDIR/temp")
    [ -n "$cyc" ] && { lvl=INFO; [ "$cyc" -gt 800 ] 2> /dev/null && lvl=WARN; say $lvl "Battery cycles" "$cyc" "${tech:+$tech; }a battery is worn at roughly 500 to 1000 cycles"; }
    [ -n "$volt" ] && say INFO "Battery voltage" "$(awk -v v="$volt" 'BEGIN { printf "%.2f", v / 1e6 }') V"
    [ -n "$temp" ] && say INFO "Battery temperature" "$(temp_fmt "$((temp / 10))")"
    for f in charge_control_end_threshold charge_stop_threshold; do
      thr=$(read1 "$BATDIR/$f"); [ -n "$thr" ] && break
    done
    if [ -n "$thr" ]; then
      say INFO "Charge limit" "stops at $thr%" "the laptop stops charging there to save the battery; 'Not charging' on the charger at or above it is normal"
    else
      say INFO "Charge limit" "none readable" "a limit may still be set in the BIOS or the maker's app"
    fi
    nowE=$(read1 "$BATDIR/energy_now"); fullE=$(read1 "$BATDIR/energy_full"); desE=$(read1 "$BATDIR/energy_full_design")
    [ -n "$nowE" ] && [ -n "$fullE" ] && say INFO "Battery energy" "$(awk -v a="$nowE" -v b="$fullE" -v c="${desE:-0}" 'BEGIN { printf "%.1f of %.1f Wh (design %.1f Wh)", a / 1e6, b / 1e6, c / 1e6 }')"
    local n=10 i w st sum=0 cnt=0 min= max= disch=0 chg=0 sts=
    [ $PASTE_ONLY = 1 ] || echo "  sampling the battery for $n s..." >&2
    E0=$(read1 $RAPL/energy_uj); S0=$(date +%s.%N)
    for ((i = 0; i < n; i++)); do
      w=$(batt_watts); st=$(read1 "$BATDIR/status")
      case $st in Discharging) disch=$((disch + 1)) ;; Charging) chg=$((chg + 1)) ;; esac
      if [ -n "$w" ]; then
        sum=$(awk -v a="$sum" -v b="$w" 'BEGIN { print a + b }'); cnt=$((cnt + 1))
        [ -z "$min" ] || awk -v a="$w" -v b="$min" 'BEGIN { exit !(a < b) }' && min=$w
        [ -z "$max" ] || awk -v a="$w" -v b="$max" 'BEGIN { exit !(a > b) }' && max=$w
      fi
      sleep 1
    done
    E1=$(read1 $RAPL/energy_uj); S1=$(date +%s.%N)
    if [ "$cnt" -gt 0 ]; then
      local avg; avg=$(awk -v s="$sum" -v c="$cnt" 'BEGIN { printf "%.1f", s / c }')
      say INFO "Power flow over $n s" "$avg W average ($min to $max W)" "$([ $disch -gt $((n / 2)) ] && echo 'out of the battery' || { [ $chg -gt $((n / 2)) ] && echo 'into the battery' || echo 'little or no flow'; })"
      if [ $disch -gt $((n / 2)) ] && [ -n "$nowE" ] && awk -v a="$avg" 'BEGIN { exit !(a > 0.5) }'; then
        say INFO "Time left at this rate" "$(awk -v e="$nowE" -v w="$avg" 'BEGIN { h = e / 1e6 / w; printf "%d h %d min", h, (h - int(h)) * 60 }')"
      fi
      if [ "$ON_AC" = yes ] && [ $disch -gt 0 ]; then
        say BAD "Charger" "the battery discharged in $disch of $n samples while plugged in" "the charger is not supplying what the laptop uses"
        tip "The battery drained while on the charger: use the charger that came with the laptop (the wattage is printed on it); if the laptop has several USB-C ports, use one its manual says charges at full power"
      elif [ "$ON_AC" = yes ]; then
        say OK "Charger" "kept up for the whole sample"
      fi
    else
      say INFO "Power flow" "not reported" "this laptop does not show battery power"
    fi
  fi
  if [ -n "$E0" ] && [ -n "$E1" ] && [ "$E1" -gt "$E0" ] 2> /dev/null; then
    say INFO "CPU package power" "$(awk -v a="$E0" -v b="$E1" -v s="$S0" -v e="$S1" 'BEGIN { printf "%.1f", (b - a) / 1e6 / (e - s) }') W" "what the CPU alone drew over the same time"
  elif [ -d $RAPL ]; then
    say INFO "CPU package power" "not readable" "run with sudo to read it"
  fi
  say INFO "Reading this" "the charger's wattage minus the laptop's draw is what is left to charge the battery; a laptop that draws more than its charger gives drains the battery while plugged in"
}

rest_report() {
section "Power profile and limits"
PROFILE=
have powerprofilesctl && PROFILE=$(powerprofilesctl get 2> /dev/null)
PLATFORM=$(read1 /sys/firmware/acpi/platform_profile)
for p in "$PROFILE" "$PLATFORM"; do
  [ -n "$p" ] || continue
  src="power-profiles-daemon"
  [ "$p" = "$PLATFORM" ] && [ "$p" != "$PROFILE" ] && src="firmware"
  case $p in
    performance) say OK "Profile ($src)" "$p" ;;
    balanced | balanced-performance) say WARN "Profile ($src)" "$p" "performance would allow more on the charger"
      [ "$ON_AC" != no ] && tip "Profile is $p: for the most speed use  powerprofilesctl set performance  (or: echo performance | sudo tee /sys/firmware/acpi/platform_profile)" ;;
    power-saver | low-power | quiet) say "$(slow)" "Profile ($src)" "$p" "caps the clock to save power"
      [ "$ON_AC" != no ] && tip "Profile is $p, which caps the clock: powerprofilesctl set performance  (or: echo performance | sudo tee /sys/firmware/acpi/platform_profile)" ;;
    *) say INFO "Profile ($src)" "$p" ;;
  esac
done
[ -z "$PROFILE$PLATFORM" ] && say INFO "Profile" "not found" "no powerprofilesctl or firmware profile on this system"

DRIVER=$(read1 $CPUDIR/cpu0/cpufreq/scaling_driver)
GOV=$(read1 $CPUDIR/cpu0/cpufreq/scaling_governor)
EPP=$(read1 $CPUDIR/cpu0/cpufreq/energy_performance_preference)
SCALMAX=$(read1 $CPUDIR/cpu0/cpufreq/scaling_max_freq)
if [ -n "$DRIVER" ]; then
  say INFO "Frequency driver" "$DRIVER"
  case $GOV in
    performance) say OK "Governor" "$GOV" ;;
    powersave) if [ "$DRIVER" = intel_pstate ] || [ "$DRIVER" = amd-pstate-epp ]; then say INFO "Governor" "$GOV" "normal for this driver; the preference below decides"; else say "$(slow)" "Governor" "$GOV" "keeps the clock low"; tip "Governor is $GOV: echo performance | sudo tee $CPUDIR/cpu*/cpufreq/scaling_governor"; fi ;;
    *) say INFO "Governor" "$GOV" ;;
  esac
  if [ -n "$EPP" ]; then
    case $EPP in
      performance) say OK "Energy preference" "$EPP" ;;
      balance_performance) say WARN "Energy preference" "$EPP" "close to the best; performance is the maximum"
        [ "$ON_AC" != no ] && tip "Energy preference is $EPP: for the maximum, echo performance | sudo tee $CPUDIR/cpu*/cpufreq/energy_performance_preference  (until reboot; powerprofilesctl set performance does the same and lasts)" ;;
      *) say "$(slow)" "Energy preference" "$EPP" "favours saving power over speed"
        tip "Energy preference is $EPP, which favours saving power: echo performance | sudo tee $CPUDIR/cpu*/cpufreq/energy_performance_preference  (powerprofilesctl set performance does it and lasts)" ;;
    esac
  fi
  if [ -n "$SCALMAX" ] && [ -n "$MAXKHZ" ] && [ "$MAXKHZ" -gt 0 ]; then
    pct=$((SCALMAX * 100 / MAXKHZ))
    if [ "$pct" -ge 95 ]; then say OK "Clock ceiling" "$((SCALMAX / 1000)) MHz ($pct% of top)"; else say "$(slow)" "Clock ceiling" "$((SCALMAX / 1000)) MHz ($pct% of top)" "something limits the highest clock"; tip "Highest clock allowed is $((SCALMAX / 1000)) MHz of $((MAXKHZ / 1000)): echo $MAXKHZ | sudo tee $CPUDIR/cpu*/cpufreq/scaling_max_freq  (a power tool may be setting it: check tlp, thermald, auto-cpufreq)"; fi
  fi
else
  say INFO "Frequency control" "not visible" "no cpufreq information here"
fi
NOTURBO=$(read1 $CPUDIR/intel_pstate/no_turbo)
if [ -n "$NOTURBO" ]; then
  if [ "$NOTURBO" = 1 ]; then
    say "$(slow)" "Turbo boost" "off" "the CPU cannot go above its base clock"
    tip "Turbo is off: echo 0 | sudo tee $CPUDIR/intel_pstate/no_turbo  (or turn it on in the BIOS)"
  else
    say OK "Turbo boost" "on"
  fi
fi
MAXPERF=$(read1 $CPUDIR/intel_pstate/max_perf_pct)
if [ -n "$MAXPERF" ]; then
  if [ "$MAXPERF" -ge 100 ]; then
    say OK "Max performance setting" "$MAXPERF%"
  else
    say "$(slow)" "Max performance setting" "$MAXPERF%" "capped below 100%"
    tip "Maximum performance is $MAXPERF%: echo 100 | sudo tee $CPUDIR/intel_pstate/max_perf_pct"
  fi
fi

RAPL=/sys/class/powercap/intel-rapl:0
if [ -d $RAPL ]; then
  pl1=$(read1 $RAPL/constraint_0_power_limit_uw)
  pl2=$(read1 $RAPL/constraint_1_power_limit_uw)
  [ -n "$pl1" ] && say INFO "Sustained power limit" "$((pl1 / 1000000)) W" "the watts the CPU may draw for long"
  [ -n "$pl2" ] && say INFO "Burst power limit" "$((pl2 / 1000000)) W" "for short bursts"
fi

# ---- the load test --------------------------------------------------------------------------------------------------
section "Clock speed"
IDLE=$(freqs)
read -r idle_max idle_avg <<< "$(echo "$IDLE" | stats)"
if [ "$LOAD" = 1 ] && [ "$idle_max" -gt 0 ]; then
  T0=$(temp_c) TH0=$(throttles)
  E0=$(read1 $RAPL/energy_uj) START=$(date +%s.%N)
  pids=()
  trap 'kill "${pids[@]}" 2> /dev/null' EXIT
  for ((i = 0; i < LOGICAL; i++)); do (while :; do :; done) & pids+=($!); done
  [ $PASTE_ONLY = 1 ] || echo "  loading all $LOGICAL threads for $SECS s..." >&2
  sleep $((SECS > 2 ? SECS - 2 : 1))
  s1=$(freqs); sleep 1; s2=$(freqs); sleep 1; s3=$(freqs)
  BLS=$(read1 "${BATDIR:-/nonexistent}/status") BLW=$(batt_watts)
  COOLL=$(cooling_active); PCIEI=$(pcie_cooling_info); TSTAT=$(therm_status); LREAS=$(limit_reasons); read -r CHG_LOAD CHG_LOADMAX <<< "$(chg_watts)"
  E1=$(read1 $RAPL/energy_uj) END=$(date +%s.%N)
  T1=$(temp_c)
  kill "${pids[@]}" 2> /dev/null; wait 2> /dev/null; pids=()
  TH1=$(throttles)
  read -r load_max load_avg <<< "$(echo "$s1 $s2 $s3" | stats)"
  say INFO "Idle clock" "$idle_avg MHz average" "low at idle is normal"
  if [ -n "$MAXKHZ" ] && [ "$MAXKHZ" -gt 0 ]; then
    top=$((MAXKHZ / 1000))
    pct=$((load_avg * 100 / top))
    lvl=OK; [ "$pct" -lt 55 ] && lvl=WARN; [ "$pct" -lt 30 ] && lvl=$(slow)
    say $lvl "Clock under full load" "$load_avg MHz average, $load_max MHz fastest" "$pct% of the $top MHz top clock (all cores busy sits well below it normally; under 30% is throttled)"
  else
    say INFO "Clock under full load" "$load_avg MHz average, $load_max MHz fastest"
  fi
  if [ -n "${E0:-}" ] && [ -n "${E1:-}" ] && [ "$E1" -gt "$E0" ] 2> /dev/null; then
    watts=$(awk -v a="$E0" -v b="$E1" -v s="$START" -v e="$END" 'BEGIN { printf "%.0f", (b - a) / 1e6 / (e - s) }')
    say INFO "CPU power under load" "$watts W" "compare with the sustained limit above"
  elif [ -d $RAPL ]; then
    say INFO "CPU power under load" "not readable" "run with sudo to read it"
  fi
  if [ "${CHG_LOAD:--}" != - ]; then
    mx=$CHG_LOADMAX; [ "$mx" = - ] && mx=$CHG_MAX
    if [ "$mx" != - ] && [ "$mx" -gt 0 ] 2> /dev/null && awk -v a="$CHG_LOAD" -v m="$mx" 'BEGIN { exit !(a >= m * 0.9) }'; then
      say BAD "Charger power under load" "$CHG_LOAD W of the $mx W it offers" "the charger is at its limit: the laptop wants more than it gets"
      tip "The charger delivers its full $mx W under load: use a charger with the wattage the laptop is rated for (printed on its label or in the manual)"
    else
      say INFO "Charger power under load" "$CHG_LOAD W${mx:+ of ${mx} W offered}" "idle was ${CHG_NOW:-?} W; if the clock is low while this stays low, the laptop is not asking for more power"
    fi
  fi
  if [ -n "${COOLL:-}" ]; then say WARN "Cooling devices under load" "$COOLL" "thermald or the kernel is holding the clock or power down"; fi
  emit_pcie_notes "${PCIEI:-}"
  if [ -n "${TSTAT:-}" ]; then
    IFS='|' read -r ts_now ts_log ts_head <<< "$TSTAT"
    lvl=OK
    case $ts_now in none) ;; *thermal* | *PROCHOT* | *critical*) lvl=BAD ;; *) lvl=WARN ;; esac
    say $lvl "Throttle status under load" "$ts_now" "the CPU's own report right now; since its log was last cleared: $ts_log; $(temp_delta "$ts_head") below the throttle point"
  fi
  if [ -n "${LREAS:-}" ]; then
    case $LREAS in
      none) say OK "CPU limit reasons" "none reported" ;;
      *) say BAD "CPU limit reasons" "$LREAS" "PROCHOT is an outside signal (charger, battery or the laptop controller); PL1/PL2 are power limits; thermal is heat"
         tip "The CPU reports why it holds its clock back: $LREAS" ;;
    esac
    BDP=$(bd_prochot)
    case $BDP in
      on) say WARN "BD PROCHOT" "on" "the laptop controller or battery can slow the CPU to its lowest clock (a charger or battery fault, or a charger below the rating, often triggers it)"
          tip "Bidirectional PROCHOT is on. With a faulty or too-small charger or a bad battery the controller uses it to hold the CPU at its lowest clock. Try the original charger, another cable, or removing the charger and running on battery; a BIOS update can help. Some tools can turn it off (turning it off removes a protection, so only do that on purpose)" ;;
      off) say OK "BD PROCHOT" "off" ;;
    esac
  else
    say INFO "CPU limit reasons" "not read" "run this script with sudo, with msr-tools installed (sudo apt install msr-tools), to read the CPU's own reason"
  fi
  if [ -n "${BLS:-}" ]; then
    if [ "$ON_AC" = yes ] && [ "$BLS" = Discharging ]; then
      say BAD "Charger under load" "the battery drained at ${BLW:-?} W while plugged in" "the charger cannot supply what the laptop needs under load"
      tip "The battery was discharging while the charger was connected under load: the charger is too small or the cable or port limits it. Use the charger that came with the laptop (the wattage is printed on it); if the laptop has several USB-C ports, use one its manual says charges at full power"
    elif [ "$ON_AC" = yes ]; then
      say OK "Charger under load" "$BLS${BLW:+, $BLW W}" "the charger kept up (the battery did not drain)"
    else
      say INFO "Battery under load" "$BLS${BLW:+, $BLW W}" "on battery"
    fi
  fi
  if [ "$T1" -le 0 ]; then
    say INFO "Temperature under load" "not readable" "no thermal sensors visible (install lm-sensors)"
  else
    lvl=OK; [ "$T1" -ge 80 ] && lvl=WARN; [ "$T1" -ge 92 ] && lvl=BAD
    say $lvl "Temperature under load" "$(temp_fmt "$T1")" "was $(temp_fmt "$T0") before; over $(temp_fmt 90) means the cooling is the limit"
  fi
  if [ -n "${load_avg:-}" ] && [ -n "$MAXKHZ" ] && [ $((load_avg * 100 / (MAXKHZ / 1000))) -lt 30 ] && [ "$TH1" -le "$TH0" ] && [ "$T1" -lt 80 ]; then
    say BAD "Diagnosis" "slow clock without heat" "not thermal: look at the charger wattage, the BIOS power/thermal settings, and the services above"
    tip "The clock is low and the CPU is cool, so the limit is power or firmware: use the charger that came with the laptop (the wattage is printed on it; if the laptop has several USB-C ports, use one its manual says charges at full power), look in the BIOS for power limit / thermal / battery-charge-limit settings, update the BIOS (fwupdmgr update), and watch the limits with  sudo turbostat --quiet --interval 2"
  fi
  if [ "$TH1" -gt "$TH0" ]; then say BAD "Heat throttling" "yes, $((TH1 - TH0)) events during the test" "clear the vents, raise the laptop, cut other load"; tip "The CPU hit its heat limit: clear the vents, raise the back of the laptop, close other heavy programs, clean the fan"; else say OK "Heat throttling" "none during the test"; fi
else
  say INFO "Clock now" "$idle_avg MHz average, $idle_max MHz fastest" "at idle; run without --no-load to test under load"
fi

section "Memory"
avail=$(awk '/^MemAvailable/ { printf "%.1f", $2 / 1048576 }' /proc/meminfo)
total=$(awk '/^MemTotal/ { printf "%.1f", $2 / 1048576 }' /proc/meminfo)
swap_used=$(awk '/^SwapTotal/ { t = $2 } /^SwapFree/ { f = $2 } END { printf "%d", (t - f) / 1024 }' /proc/meminfo)
say INFO "Memory" "$avail GB free of $total GB"
if [ "$swap_used" -gt 500 ]; then say WARN "Swap in use" "$swap_used MB" "memory is short; models and programs slow down"; tip "$swap_used MB is in swap: close memory-hungry programs (see Most in swap above), or free it with  sudo swapoff -a && sudo swapon -a  once memory is free"; else say OK "Swap in use" "$swap_used MB"; fi
read -r l1 _ < /proc/loadavg
say INFO "Load average" "$l1" "$LOGICAL threads"

# ---- Ollama ---------------------------------------------------------------------------------------------------------
cpu_pct() { # PID SECONDS: the share of one CPU the process used over the time (100 = one core)
  local pid=$1 secs=$2 a b hz
  hz=$(getconf CLK_TCK 2> /dev/null || echo 100)
  a=$(awk '{ print $14 + $15 }' /proc/"$pid"/stat 2> /dev/null) || return
  sleep "$secs"
  b=$(awk '{ print $14 + $15 }' /proc/"$pid"/stat 2> /dev/null) || return
  awk -v a="$a" -v b="$b" -v h="$hz" -v s="$secs" 'BEGIN { printf "%d", (b - a) * 100 / h / s }'
}
if [ $OLLAMA = 1 ]; then
  section "Ollama"
  if ! have ollama; then
    say INFO "ollama" "not installed here" "run this on the machine that runs Ollama"
  else
    say INFO "Version" "$(ollama --version 2> /dev/null | head -1)"
    PS=$(ollama ps 2> /dev/null)
    if [ -z "$PS" ]; then
      say WARN "Server" "not answering" "is the service running? (systemctl status ollama)"
    else
      models=$(echo "$PS" | tail -n +2 | grep -c .)
      if [ "$models" = 0 ]; then
        say INFO "Loaded models" "none" "start your work, then run this again, so a model is loaded and busy"
      else
        while IFS= read -r line; do say INFO "Model" "$line"; done < <(echo "$PS" | tail -n +2)
        [ "$models" -gt 1 ] && say WARN "Loaded models" "$models" "each takes memory; one at a time is faster"
        echo "$PS" | grep -q "100% CPU" && say INFO "Where it runs" "CPU only" "normal without a supported GPU"
        mins=$(echo "$PS" | sed -n 's/.* \([0-9][0-9]*\) minutes\{0,1\} from now.*/\1/p' | head -1)
        if echo "$PS" | grep -qE 'hour|Forever'; then
          say OK "Keep-alive" "long"
        elif [ -n "$mins" ] && [ "$mins" -le 5 ]; then
          say WARN "Keep-alive" "$mins min left, probably the 5-minute default" "a pause longer than that unloads the model, and loading takes minutes"
          tip "Ollama unloads the model after 5 idle minutes: sudo systemctl edit ollama, add  [Service] Environment=\"OLLAMA_KEEP_ALIVE=60m\"  then sudo systemctl restart ollama (the reader lab also asks for keep_alive 60m itself)"
        elif [ -n "$mins" ]; then
          say OK "Keep-alive" "$mins minutes left" "longer than the 5-minute default"
        fi
      fi
    fi
    RUNNER=$(pgrep -f 'llama-server|ollama runner|ollama_llama_server' 2> /dev/null | head -1)
    if [ -z "$RUNNER" ]; then
      say INFO "Runner process" "none" "a model is only running while it is loaded"
    else
      args=$(tr '\0' ' ' < /proc/"$RUNNER"/cmdline 2> /dev/null)
      threads=$(echo "$args" | sed -n 's/.*\(--threads\|-t\)[ =]\([0-9][0-9]*\).*/\2/p')
      nlwp=$(awk '/^Threads/ { print $2 }' /proc/"$RUNNER"/status 2> /dev/null)
      if [ -n "$threads" ]; then
        if [ "$threads" -ge $((PHYSICAL)) ] || [ "$threads" -ge 8 ]; then say OK "Threads used" "$threads" "of $PHYSICAL cores / $LOGICAL threads"; else say WARN "Threads used" "$threads" "of $PHYSICAL cores / $LOGICAL threads; num_thread 8 was faster on a 12-core laptop"; tip "Ollama uses $threads threads: ask for more with the num_thread option (8 to 12 on this class of CPU) in the request or the model's Modelfile"; fi
      else
        say INFO "Threads used" "not shown" "${nlwp:+$nlwp OS threads in the runner}"
      fi
      [ $PASTE_ONLY = 1 ] || echo "  measuring the runner for 3 s..." >&2
      cpu=$(cpu_pct "$RUNNER" 3)
      if [ -n "$cpu" ]; then
        use=${threads:-$LOGICAL}
        full=$((use * 100))
        pct=$((cpu * 100 / full))
        if [ "$cpu" -lt 50 ]; then
          say INFO "Runner CPU" "${cpu}% (one core is 100)" "nearly idle: no request is running, or it is stuck"
        else
          lvl=OK; [ "$pct" -lt 70 ] && lvl=WARN
          say $lvl "Runner CPU" "${cpu}% (one core is 100)" "$pct% of its $use threads; below 70% usually means the CPU is waiting (memory, heat or a low clock)"
        fi
      fi
      rss=$(awk '/^VmRSS/ { printf "%.1f", $2 / 1048576 }' /proc/"$RUNNER"/status 2> /dev/null)
      vmswap=$(awk '/^VmSwap/ { printf "%d", $2 / 1024 }' /proc/"$RUNNER"/status 2> /dev/null)
      [ -n "$rss" ] && say INFO "Runner memory" "$rss GB in RAM"
      if [ -n "$vmswap" ] && [ "$vmswap" -gt 100 ]; then say BAD "Runner swapped out" "$vmswap MB" "part of the model is on disk: free memory or use a smaller model"; tip "Part of the Ollama model is in swap: close other programs, or use a smaller model or a smaller context (num_ctx)"; elif [ -n "$vmswap" ]; then say OK "Runner swapped out" "no"; fi
    fi
    env=$(systemctl show ollama -p Environment 2> /dev/null | sed 's/^Environment=//' | tr ' ' '\n' | grep '^OLLAMA_' | tr '\n' ' ')
    say INFO "Service settings" "${env:-none of the OLLAMA_ settings}" "OLLAMA_NUM_PARALLEL=1 and OLLAMA_KEEP_ALIVE=60m suit long single-user runs"
    om=$(echo "$env" | sed -n 's/.*OLLAMA_MODELS=\([^ ]*\).*/\1/p')
    dir=${om:-${OLLAMA_MODELS:-$HOME/.ollama/models}}
    if [ -d "$dir" ]; then
      size=$(du -sh "$dir" 2> /dev/null | cut -f1)
      dev=$(df --output=source "$dir" 2> /dev/null | tail -1)
      free=$(df -h --output=avail "$dir" 2> /dev/null | tail -1 | tr -d ' ')
      rota=
      have lsblk && rota=$(lsblk -no ROTA "$dev" 2> /dev/null | head -1 | tr -d ' ')
      lvl=OK; [ "$rota" = 1 ] && lvl=WARN && tip "Models are on a spinning disk: move OLLAMA_MODELS to a solid-state drive so a model loads in seconds"
      say $lvl "Model storage" "$size on $dev, $free free" "${rota:+$([ "$rota" = 1 ] && echo 'a spinning disk: loading a model is slow' || echo 'solid state')}"
    fi
  fi
fi

}

# ---- Framework laptops: what the embedded controller says (through framework_tool) ------------------------------------
EC_RAW=
ec_section() {
  case $MODEL in *Framework*) ;; *) return ;; esac
  section "Embedded controller (framework_tool)"
  if [ -z "$FT" ]; then
    say INFO "framework_tool" "not installed" "reads the laptop's own controller: cargo install framework_tool, or github.com/FrameworkComputer/framework-system/releases"
    return
  fi
  local pwr thm chg ver pdp rc inma rpm mx hot ecac image line
  pwr=$(ft --power 2>&1); rc=$?
  EC_RAW="--- framework_tool --power"$'\n'"$pwr"
  if [ $rc != 0 ] || ! printf '%s\n' "$pwr" | grep -q 'AC is'; then
    if printf '%s\n' "$pwr" | grep -qi 'sudo'; then
      say INFO "EC" "not read: framework_tool needs root" "run this script with sudo, or with --sudo to be asked for your password"
    else
      say WARN "EC" "framework_tool could not read it" "$(printf '%s' "$pwr" | head -1 | cut -c1-160)"
    fi
    return
  fi
  ecac=$(printf '%s\n' "$pwr" | sed -n 's/.*AC is:[[:space:]]*//p' | head -1)
  case $ecac in
    connected) if [ "$ON_AC" = no ]; then say WARN "Charger (EC)" "connected" "Linux says on battery but the controller sees a charger"; else say OK "Charger (EC)" "connected"; fi ;;
    *) if [ "$ON_AC" = yes ]; then say WARN "Charger (EC)" "$ecac" "Linux says on the charger but the controller does not see one"; else say INFO "Charger (EC)" "$ecac"; fi ;;
  esac
  inma=$(printf '%s\n' "$pwr" | sed -n 's/.*Chg Input Current:[[:space:]]*\([0-9][0-9]*\)mA.*/\1/p' | head -1)
  [ -n "$inma" ] && say INFO "Charger input limit" "$inma mA (about $((inma * 20 / 1000)) W at 20 V)" "the most the controller lets the charger supply; a low figure with a good charger points at the cable or port"
  thm=$(ft --thermal 2>&1)
  EC_RAW="$EC_RAW"$'\n'"--- framework_tool --thermal"$'\n'"$thm"
  rpm=$(printf '%s\n' "$thm" | sed -n 's/.*Fan:[[:space:]]*\([0-9][0-9]*\) RPM.*/\1/p' | sort -n | tail -1)
  mx=$(printf '%s\n' "$thm" | sed -n 's/.*:[[:space:]]*\([0-9][0-9]*\) C$/\1/p' | sort -n | tail -1)
  if [ -n "$mx" ]; then
    hot=$(printf '%s\n' "$thm" | grep -E ":[[:space:]]*$mx C$" | head -1 | sed 's/^[[:space:]]*//; s/:.*//')
    if [ "$mx" -ge 100 ]; then say BAD "Hottest sensor (EC)" "$(temp_fmt "$mx")" "$hot: at its limit the controller cuts the clock"
    elif [ "$mx" -ge 90 ]; then say WARN "Hottest sensor (EC)" "$(temp_fmt "$mx")" "$hot: close to where the clock is cut"
    else say OK "Hottest sensor (EC)" "$(temp_fmt "$mx")" "$hot"; fi
  fi
  if [ -n "$rpm" ]; then
    if [ "$rpm" -gt 3000 ] && [ -n "$mx" ] && [ "$mx" -lt 60 ]; then
      say WARN "Fan" "$rpm RPM" "fast for a sensor that is only at $(temp_fmt "$mx"): the controller is cooling harder than the temperatures call for"
    else say INFO "Fan" "$rpm RPM"; fi
  fi
  chg=$(ft --charge-limit 2>&1)
  EC_RAW="$EC_RAW"$'\n'"--- framework_tool --charge-limit"$'\n'"$chg"
  line=$(printf '%s\n' "$chg" | sed -n 's/.*Maximum[[:space:]]*\([0-9][0-9]*\)%.*/\1/p' | head -1)
  [ -n "$line" ] && say INFO "Charge limit (EC)" "stops at $line%" "'Not charging' on the charger at or above it is normal"
  ver=$(ft --versions 2>&1)
  EC_RAW="$EC_RAW"$'\n'"--- framework_tool --versions"$'\n'"$ver"
  image=$(printf '%s\n' "$ver" | sed -n 's/.*Current image:[[:space:]]*//p' | head -1)
  [ -n "$image" ] && say INFO "EC image" "$image" "RO was seen on this model both while the CPU was stuck at 400 MHz and after it was fixed, so it is not the cause"
  pdp=$(ft --pdports 2>&1)
  EC_RAW="$EC_RAW"$'\n'"--- framework_tool --pdports"$'\n'"$pdp"
  if printf '%s\n' "$pdp" | grep -qE 'InvalidCommand|ERROR'; then
    say INFO "USB-C ports" "controller does not answer" "seen on the 12th Gen model even when it ran normally; the input limit above is what it allows"
  else
    while IFS= read -r line; do [ -n "${line// /}" ] && say INFO "USB-C ports" "${line:0:160}"; done <<< "$(printf '%s\n' "$pdp" | head -12)"
  fi
}

# ---- --heat: a load and rest test sampled every second --------------------------------------------------------------------
fan_hwmon() { # the fan speed from the kernel's fan sensor, if there is one
  local f v
  for f in /sys/class/hwmon/hwmon*/fan*_input; do
    [ -r "$f" ] || continue
    v=$(cat "$f" 2> /dev/null); [ "${v:-0}" -gt 0 ] 2> /dev/null && { echo "$v"; return; }
  done
}
fan_ec() { ft --thermal 2> /dev/null | sed -n 's/.*Fan:[[:space:]]*\([0-9][0-9]*\) RPM.*/\1/p' | sort -n | tail -1; }
heat_test() {
  local secs=$1 rest=10 i k n=0 th0 ep et en tt dt fansrc= v mx avg ref pcie= ts
  [ "$secs" -ge 10 ] 2> /dev/null || secs=10
  local -a T=() C=() W=() R=() TH=() HN=() HD=() TS=()
  section "Heat test ($secs s of full load, then $rest s of rest)"
  v=$(fan_hwmon)
  if [ -n "$v" ]; then fansrc=hwmon; elif [ -n "$FT" ] && [ -n "$(fan_ec)" ]; then fansrc=ec; fi
  if [ -z "$(temp_c | grep -v '^0$')" ]; then say INFO "Temperature" "not readable" "no thermal sensors visible (install lm-sensors); the test would show nothing useful"; return; fi
  th0=$(throttles); ep=$(read1 $RAPL/energy_uj); et=$(date +%s.%N)
  pids=(); trap 'kill "${pids[@]}" 2> /dev/null' EXIT
  [ $PASTE_ONLY = 1 ] || echo "  loading all $LOGICAL threads for $secs s, then resting $rest s; sampling every second..." >&2
  T[0]=$(temp_c)
  for ((i = 1; i <= secs + rest; i++)); do
    [ $i = 1 ] && for ((k = 0; k < LOGICAL; k++)); do (while :; do :; done) & pids+=($!); done
    if [ $i = $((secs + 1)) ]; then kill "${pids[@]}" 2> /dev/null; wait 2> /dev/null; pids=(); fi
    sleep 1
    T[$i]=$(temp_c)
    read -r mx avg <<< "$(freqs | stats)"; C[$i]=${avg:-0}
    en=$(read1 $RAPL/energy_uj); tt=$(date +%s.%N)
    if [ -n "$ep" ] && [ -n "$en" ] && [ "$en" -ge "$ep" ] 2> /dev/null; then W[$i]=$(awk -v a="$ep" -v b="$en" -v s="$et" -v e="$tt" 'BEGIN { printf "%.0f", (b - a) / 1e6 / (e - s) }'); else W[$i]=; fi
    ep=$en; et=$tt
    TH[$i]=$(throttles)
    case $fansrc in hwmon) R[$i]=$(fan_hwmon) ;; ec) R[$i]=$(fan_ec) ;; *) R[$i]= ;; esac
    if ts=$(therm_status); then HN[$i]=${ts%%|*}; HD[$i]=${ts##*|}; else HN[$i]=; HD[$i]=; fi
    [ $i = $secs ] && pcie=$(pcie_cooling_info)
  done
  local peak=0 peaki=0 first_thr=0 fall=0 run=0 r head5=0 hn
  for ((i = 1; i <= secs; i++)); do
    [ "${T[$i]:-0}" -gt "$peak" ] && { peak=${T[$i]}; peaki=$i; }
    [ "$first_thr" = 0 ] && [ "${TH[$i]:-0}" -gt "$th0" ] && first_thr=$i
  done
  # the clock: the best of the first 5 s is the reference; it "fell" when 3 seconds in a row are under 85% of it
  ref=0; for ((i = 1; i <= 5 && i <= secs; i++)); do [ "${C[$i]:-0}" -gt "$ref" ] && ref=${C[$i]}; done
  for ((i = 1; i <= secs; i++)); do
    if [ "${C[$i]:-0}" -lt $((ref * 85 / 100)) ]; then run=$((run + 1)); [ $run = 3 ] && [ $fall = 0 ] && fall=$((i - 2)); else run=0; fi
  done
  local w10=$((secs < 20 ? secs / 2 : 10)) a=0 b=0
  for ((i = 1; i <= w10; i++)); do a=$((a + ${C[$i]:-0})); b=$((b + ${C[$((secs - w10 + i))]:-0})); done
  a=$((a / w10)); b=$((b / w10))
  say INFO "Temperature" "$(temp_fmt "${T[0]}") at the start, peak $(temp_fmt "$peak") after $peaki s" "the hottest sensor Linux shows"
  lvl=OK; [ "$peak" -ge 90 ] && lvl=WARN; [ "$peak" -ge 100 ] && lvl=BAD
  say $lvl "Peak temperature" "$(temp_fmt "$peak")" "over $(temp_fmt 90) means the cooling is the limit"
  lvl=OK; [ $((b * 100)) -lt $((a * 90)) ] && lvl=WARN; [ $((b * 100)) -lt $((a * 70)) ] && lvl=$(slow)
  say $lvl "Clock" "$a MHz in the first $w10 s, $b MHz in the last $w10 s" "all-thread average; a fall means the CPU is holding its clock back as it heats"
  if [ $fall != 0 ]; then say WARN "Clock first fell" "after $fall s, at $(temp_fmt "${T[$fall]}")" "3 seconds in a row under 85% of the early clock ($ref MHz)"; else say OK "Clock first fell" "not during the test"; fi
  if [ $first_thr != 0 ]; then say BAD "First heat throttle" "after $first_thr s, at $(temp_fmt "${T[$first_thr]}")" "the kernel's throttle counter rose ($((TH[$secs] - th0)) events by the end)"; else say OK "First heat throttle" "none during the test"; fi
  if [ -n "${W[$secs]:-}" ]; then
    local wa=0 wb=0; for ((i = 1; i <= w10; i++)); do wa=$((wa + ${W[$i]:-0})); wb=$((wb + ${W[$((secs - w10 + i))]:-0})); done
    say INFO "CPU power" "$((wa / w10)) W in the first $w10 s, $((wb / w10)) W in the last $w10 s" "package power; heat makes the CPU settle lower than it starts"
  fi
  if [ -n "$fansrc" ]; then
    local fmax=0 flast=99999 rise
    for ((i = 1; i <= secs; i++)); do [ "${R[$i]:-0}" -gt "$fmax" ] && fmax=${R[$i]}; done
    for ((i = secs - 4; i <= secs; i++)); do [ "${R[$i]:-0}" -lt "$flast" ] && flast=${R[$i]:-0}; done
    rise=$((T[secs] - T[secs > 10 ? secs - 10 : 0]))
    say INFO "Fan" "$fmax RPM at most, at least $flast RPM over the last 5 s" "read from ${fansrc/ec/framework_tool}"
    if [ "$flast" -ge $((fmax * 97 / 100)) ] && [ "$fmax" -gt 0 ] && [ "$rise" -ge 1 ]; then
      say BAD "Cooling" "the fan is flat out and the CPU is still heating (+$(temp_delta "$rise") in the last 10 s)" "no cooling headroom left"
      tip "The fan ran at its highest speed ($fmax RPM) while the CPU kept heating: clear the vents and fan of dust, raise the back of the laptop on a hard surface, and cut the load (fewer threads) so it settles"
    elif { [ "$first_thr" != 0 ] || [ "$peak" -ge 95 ]; } && [ "$flast" -ge $((fmax * 97 / 100)) ]; then
      say WARN "Cooling" "the fan is flat out and the CPU settled at $(temp_fmt "${T[$secs]}")" "the cooling is at its limit: the CPU is held back to stay at that temperature"
      tip "The fan ran at its highest speed ($fmax RPM) and the CPU still settled at $(temp_fmt "${T[$secs]}"): clear the vents and fan of dust, raise the back of the laptop on a hard surface, and cut the load (fewer threads, a lower power cap)"
    elif [ "$first_thr" != 0 ] || [ "$peak" -ge 95 ]; then
      say WARN "Cooling" "it throttled or came close while the fan was below the highest speed it reached" "the fan curve or a software rule (thermald, the power profile) may be holding the fan back"
    else
      say OK "Cooling" "held: the temperature levelled off"
    fi
  else
    say INFO "Fan" "not readable" "no fan sensor in Linux; install framework_tool on a Framework laptop and use --sudo"
  fi
  if [ -n "${HN[1]:-}" ]; then
    local nowc=0 minh=999 sec0=0 hmax
    for ((i = 1; i <= secs; i++)); do
      [ "${HN[$i]}" != none ] && nowc=$((nowc + 1))
      [ "${HD[$i]:-999}" -lt "$minh" ] && minh=${HD[$i]}
      [ "${HD[$i]:-1}" = 0 ] && [ $sec0 = 0 ] && sec0=$i
    done
    lvl=OK; [ "$nowc" -gt 0 ] && lvl=WARN; [ "$sec0" != 0 ] && lvl=BAD
    say $lvl "CPU thermal status" "reported something in $nowc of $secs seconds; last: ${HN[$secs]}" "the CPU's own flags (thermal, PROCHOT, power-limit)"
    say $lvl "Headroom" "least $(temp_delta "$minh") below the throttle point${sec0:+$([ $sec0 != 0 ] && echo ", reached it after $sec0 s")}" "0 means the CPU is at the point where it cuts its clock"
  else
    say INFO "CPU thermal status" "not read" "run this script with sudo, with msr-tools installed (sudo apt install msr-tools)"
  fi
  emit_pcie_notes "$pcie"
  local drop=$((T[secs] - T[secs + rest]))
  say INFO "Cooling down" "$(temp_delta "$drop") lower after $rest s of rest ($(temp_fmt "${T[$((secs + rest))]}"))" "a slow fall points at poor airflow; a quick one at a hot spot in the CPU only"
  for ((i = 5; i <= secs + rest; i += 5)); do
    say INFO "t=${i}s$([ $i -gt $secs ] && echo ' (rest)')" "$(temp_short "${T[$i]}"), ${C[$i]} MHz${W[$i]:+, ${W[$i]} W}${R[$i]:+, fan ${R[$i]}}${HD[$i]:+, headroom $(temp_delta "${HD[$i]}")}"
  done
}

# ---- --cap-test and --thread-test: the same load at several CPU power caps or thread counts ----------------------------------
# One case = the load for CASE_SECS (the last half is measured), then a wait for the temperature to fall back. The load is either
# busy loops (a compute-only proxy: counts loop passes per second) or, with --model, real Ollama text generation (tokens per second).
PL1_FILE= PL1_ORIG= TW_FILE= TW_ORIG= SWEEP_DIR=
sweep_cleanup() {
  [ ${#pids[@]} -gt 0 ] && kill "${pids[@]}" 2> /dev/null
  if [ -n "$PL1_FILE" ] && [ -n "$PL1_ORIG" ]; then echo "$PL1_ORIG" > "$PL1_FILE" 2> /dev/null; fi
  if [ -n "$TW_FILE" ] && [ -n "$TW_ORIG" ]; then echo "$TW_ORIG" > "$TW_FILE" 2> /dev/null; fi
  [ -n "$SWEEP_DIR" ] && rm -rf "$SWEEP_DIR"
  return 0
}
pl1_file() { # the sysfs file holding the long-term (sustained) package power limit, in microwatts
  local c
  for c in $RAPL/constraint_*_name; do
    [ -r "$c" ] && [ "$(read1 "$c")" = long_term ] && { echo "${c%_name}_power_limit_uw"; return; }
  done
}
work_start() { # work_start N: N busy loops, each writing "passes time" to a file once a second
  local k; pids=()
  for ((k = 0; k < $1; k++)); do
    (
      n=0 s=$SECONDS f=$SWEEP_DIR/w$k
      while :; do
        ((n++))
        if ((SECONDS != s)); then s=$SECONDS; printf '%s %s\n' "$n" "$(date +%s.%N)" > "$f.tmp" && mv "$f.tmp" "$f"; fi
      done
    ) &
    pids+=($!)
  done
}
work_snap() { local f; for f in "$SWEEP_DIR"/w[0-9]*; do case $f in *.tmp) continue ;; esac; [ -r "$f" ] && echo "$(basename "$f") $(cat "$f")"; done; }
work_rate() { # work_rate SNAP_BEFORE SNAP_AFTER: loop passes per second, all workers added up
  awk -v A="$1" -v B="$2" 'BEGIN { na = split(A, a, "\n"); nb = split(B, b, "\n")
    for (i = 1; i <= na; i++) { split(a[i], x, " "); n0[x[1]] = x[2]; t0[x[1]] = x[3] }
    for (i = 1; i <= nb; i++) { split(b[i], y, " "); if ((y[1] in n0) && y[3] > t0[y[1]]) r += (y[2] - n0[y[1]]) / (y[3] - t0[y[1]]) }
    printf "%.0f", r }'
}
win_begin() { W_E0=$(read1 $RAPL/energy_uj); W_T0=$(date +%s.%N); W_TH0=$(throttles); W_CLKS=0 W_CLKN=0 W_TMAX=0 W_TLAST=0; }
win_sample() {
  local mx avg t
  read -r mx avg <<< "$(freqs | stats)"; W_CLKS=$((W_CLKS + ${avg:-0})); W_CLKN=$((W_CLKN + 1))
  t=$(temp_c); W_TLAST=$t; [ "$t" -gt "$W_TMAX" ] && W_TMAX=$t
}
win_end() { # sets W_CLK (MHz), W_WATTS, W_THR (heat throttle events in the window)
  local e1 t1; e1=$(read1 $RAPL/energy_uj); t1=$(date +%s.%N)
  W_CLK=$((W_CLKN > 0 ? W_CLKS / W_CLKN : 0))
  if [ -n "$W_E0" ] && [ -n "$e1" ] && [ "$e1" -ge "$W_E0" ] 2> /dev/null; then W_WATTS=$(awk -v a="$W_E0" -v b="$e1" -v s="$W_T0" -v e="$t1" 'BEGIN { printf "%.1f", (b - a) / 1e6 / (e - s) }'); W_PWR=1; else W_WATTS=0; W_PWR=0; fi
  W_THR=$(($(throttles) - W_TH0))
}
ollama_url() { local h=${OLLAMA_HOST:-127.0.0.1:11434}; case $h in *://*) echo "$h" ;; *) echo "http://$h" ;; esac; }
ollama_body() { # ollama_body MODEL THREADS TOKENS
  printf '{"model":"%s","prompt":"Write a story of about 300 words about a delivery driver caught in a snowstorm.","stream":false,"keep_alive":"30m","options":{"num_thread":%s,"num_predict":%s,"temperature":0}}' "$1" "$2" "$3"
}
# run_case THREADS: runs one load and measures it; sets CASE_PERF (loop passes per second, or tokens per second)
run_case() {
  local threads=$1 win=$((CASE_SECS / 2)) A B i out cpid ec ed
  if [ -n "$OLL_MODEL" ]; then
    curl -s --max-time 600 -d "$(ollama_body "$OLL_MODEL" "$threads" 48)" "$(ollama_url)/api/generate" > /dev/null 2>&1   # warm-up: loads the model with these threads and runs it for a few seconds
    curl -s --max-time 600 -d "$(ollama_body "$OLL_MODEL" "$threads" "$OLL_TOKENS")" "$(ollama_url)/api/generate" > "$SWEEP_DIR/out" 2> /dev/null &
    cpid=$!; pids=($cpid)
    win_begin
    while kill -0 "$cpid" 2> /dev/null; do sleep 1; win_sample; done
    win_end
    out=$(cat "$SWEEP_DIR/out" 2> /dev/null)
    ec=$(printf '%s' "$out" | grep -o '"eval_count":[0-9]*' | head -1 | cut -d: -f2)
    ed=$(printf '%s' "$out" | grep -o '"eval_duration":[0-9]*' | head -1 | cut -d: -f2)
    if [ -n "$ec" ] && [ -n "$ed" ] && [ "$ed" -gt 0 ] 2> /dev/null; then CASE_PERF=$(awk -v c="$ec" -v d="$ed" 'BEGIN { printf "%.2f", c / (d / 1e9) }'); else CASE_PERF=0; fi
  else
    rm -f "$SWEEP_DIR"/w*
    work_start "$threads"
    sleep $((CASE_SECS - win))
    A=$(work_snap); win_begin
    for ((i = 0; i < win; i++)); do sleep 1; win_sample; done
    B=$(work_snap); win_end
    CASE_PERF=$(work_rate "$A" "$B")
    kill "${pids[@]}" 2> /dev/null; wait 2> /dev/null; pids=()
  fi
}
cooldown() { # cooldown TARGET_C: wait (up to 90 s) for the hottest sensor to fall to the target
  local i t
  for ((i = 0; i < 90; i++)); do t=$(temp_c); [ "$t" -le "$1" ] && return; sleep 1; done
}
# sweep_test cap|threads
sweep_test() {
  local kind=$1 list label unit i v base got thr n best=0 bi=0 rel ppw auto=0 w
  local -a PWRK=() CAPNOTE=() LAB=() PERF=() WATT=() CLK=() TEND=() TMAXA=() THRA=() VAL=()
  section "$([ "$kind" = cap ] && echo 'Power-cap test' || echo 'Thread-count test')"
  if [ -n "$OLL_MODEL" ]; then
    have curl || { say INFO "Test" "curl is not installed" "needed to talk to Ollama"; return; }
    curl -s --max-time 5 "$(ollama_url)/api/tags" > /dev/null 2>&1 || { say INFO "Ollama" "not answering at $(ollama_url)" "start it, or set OLLAMA_HOST; without --model the test uses busy loops"; return; }
    unit="tokens/s"
  else
    unit="Mpasses/s"
  fi
  if [ "$kind" = cap ]; then
    [ "$(id -u)" = 0 ] || { say INFO "Power-cap test" "needs root" "it changes the CPU's sustained power limit for a while and puts it back: run this script with sudo"; return; }
    PL1_FILE=$(pl1_file)
    [ -n "$PL1_FILE" ] && [ -w "$PL1_FILE" ] || { say INFO "Power-cap test" "no writable power limit" "this machine does not offer the sustained limit under $RAPL"; PL1_FILE=; return; }
    PL1_ORIG=$(read1 "$PL1_FILE")
    # The CPU holds the sustained limit as an average over a time window (often 28 s) and lets power go above it until the average
    # catches up, so a short test never sees the cap. Shorten the window for the test (put back at the end).
    TW_FILE=${PL1_FILE%_power_limit_uw}_time_window_us; TW_ORIG=$(read1 "$TW_FILE")
    local pl2f=${PL1_FILE/constraint_0_/constraint_1_} pl2 twtest=${CAP_WINDOW_US:-2000000}
    pl2=$(read1 "$pl2f")
    say INFO "Limits as set" "sustained $((PL1_ORIG / 1000000)) W averaged over $((${TW_ORIG:-0} / 1000)) ms${pl2:+, burst $((pl2 / 1000000)) W}" "the CPU may draw above the sustained limit until its average catches up"
    if [ -n "$TW_ORIG" ] && [ -w "$TW_FILE" ]; then
      echo "$twtest" > "$TW_FILE" 2> /dev/null
      say INFO "Averaging window" "$((twtest / 1000)) ms during the test" "shortened so a cap bites within seconds; put back to $((TW_ORIG / 1000)) ms at the end"
    else
      TW_FILE=; say WARN "Averaging window" "cannot be changed" "a cap may not take effect within a short case"
    fi
    list=${CAPLIST:-}
    if [ -z "$list" ]; then
      # no list given: the first case runs at the limit as it is; the caps to try are then set from the power it really drew
      auto=1; list=$((PL1_ORIG / 1000000))
    fi
  else
    list=${THRLIST:-}
    if [ -z "$list" ]; then
      list=$LOGICAL; for n in 12 8 6 4; do [ "$n" -lt "$LOGICAL" ] && list="$list,$n"; done
    fi
  fi
  IFS=',' read -r -a VAL <<< "$list"
  SWEEP_DIR=$(mktemp -d 2> /dev/null) || { say WARN "Test" "could not make a temporary folder"; return; }
  pids=(); trap 'sweep_cleanup; exit 130' INT TERM; trap sweep_cleanup EXIT
  local thr_default=$LOGICAL; [ -n "$OLL_MODEL" ] && thr_default=$((LOGICAL < 12 ? LOGICAL : 12))
  [ -n "$BUSY_THREADS" ] && thr_default=$BUSY_THREADS
  base=$(temp_c)
  [ $PASTE_ONLY = 1 ] || echo "  $([ "$auto" = 1 ] && echo 4 || echo ${#VAL[@]}) cases of $CASE_SECS s each, plus up to 90 s between them for the temperature to fall back: about $(( ($([ "$auto" = 1 ] && echo 4 || echo ${#VAL[@]})) * (CASE_SECS + 45) / 60 )) minutes. The settings are put back when it ends or is interrupted." >&2
  for ((i = 0; i < ${#VAL[@]}; i++)); do
    v=${VAL[$i]}
    if [ "$kind" = cap ]; then
      echo $((v * 1000000)) > "$PL1_FILE" 2> /dev/null; sleep 1
      got=$(( $(read1 "$PL1_FILE") / 1000000 )); thr=$thr_default
      LAB[$i]="Cap $v W"; [ "$got" != "$v" ] && LAB[$i]="Cap $v W (got $got)"; [ "$auto" = 1 ] && [ $i = 0 ] && LAB[$i]="Cap $v W (as set)"
    else
      thr=$v; LAB[$i]="Threads $v"
    fi
    [ $PASTE_ONLY = 1 ] || echo "  case $((i + 1)) of ${#VAL[@]}: ${LAB[$i]}..." >&2
    run_case "$thr"
    CAPNOTE[$i]=
    if [ "$kind" = cap ]; then
      got=$(( $(read1 "$PL1_FILE") / 1000000 ))
      [ "$got" != "$v" ] && CAPNOTE[$i]="the limit was changed to $got W during the case (thermald or the firmware); "
      awk -v w="$W_WATTS" -v c="$v" 'BEGIN { exit !(w > c * 1.15) }' && CAPNOTE[$i]="${CAPNOTE[$i]}drew $W_WATTS W against the $v W cap, so the cap did not hold; "
    fi
    PWRK[$i]=$W_PWR; PERF[$i]=$CASE_PERF; WATT[$i]=$W_WATTS; CLK[$i]=$W_CLK; TEND[$i]=$W_TLAST; TMAXA[$i]=$W_TMAX; THRA[$i]=$W_THR
    awk -v a="${PERF[$i]}" -v b="$best" 'BEGIN { exit !(a > b) }' && { best=${PERF[$i]}; bi=$i; }
    if [ "$auto" = 1 ] && [ $i = 0 ]; then
      w=$(awk -v a="$W_WATTS" 'BEGIN { printf "%d", a + 0.5 }')
      if [ "$w" -ge 8 ]; then VAL+=($((w * 80 / 100)) $((w * 65 / 100)) $((w * 50 / 100))); fi
      say INFO "Caps tried" "${VAL[*]} W" "the limit was ${VAL[0]} W, but the CPU really drew $W_WATTS W, so the caps are 80%, 65% and 50% of that"
    fi
    [ $i -lt $((${#VAL[@]} - 1)) ] && cooldown $((base + 3))
  done
  sweep_cleanup; SWEEP_DIR=; PL1_FILE=; TW_FILE=; trap - EXIT INT TERM
  [ "$kind" = cap ] && say INFO "Power limit" "put back to $((PL1_ORIG / 1000000)) W over $((${TW_ORIG:-0} / 1000)) ms" "the sustained limit and window before the test"
  local show
  for ((i = 0; i < ${#VAL[@]}; i++)); do
    rel=$(awk -v a="${PERF[$i]}" -v b="$best" 'BEGIN { printf "%d", (b > 0) ? a * 100 / b : 0 }')
    show=${PERF[$i]}; [ -z "$OLL_MODEL" ] && show=$(awk -v a="${PERF[$i]}" 'BEGIN { printf "%.1f", a / 1e6 }')
    lvl=INFO; [ "${TMAXA[$i]}" -ge 90 ] && lvl=WARN; [ "${TMAXA[$i]}" -ge 100 ] && lvl=BAD
    case ${CAPNOTE[$i]} in *"did not hold"*) lvl=WARN ;; esac
    say $lvl "${LAB[$i]}" "$rel% speed ($show $unit), ${CLK[$i]} MHz, $([ "${PWRK[$i]}" = 1 ] && echo "${WATT[$i]} W" || echo "power not read"), $(temp_short "${TEND[$i]}") at the end (hottest $(temp_short "${TMAXA[$i]}"))" "${CAPNOTE[$i]}$([ "${THRA[$i]}" -gt 0 ] && echo "${THRA[$i]} heat-throttle events; ")$([ -n "$OLL_MODEL" ] && echo "model $OLL_MODEL" || echo "busy loops, a compute-only measure")"
  done
  # the cheapest case that still keeps 95% of the best speed
  local pick=-1 pw=999999
  for ((i = 0; i < ${#VAL[@]}; i++)); do
    awk -v a="${PERF[$i]}" -v b="$best" 'BEGIN { exit !(b > 0 && a >= b * 0.95) }' || continue
    awk -v a="${WATT[$i]}" -v b="$pw" 'BEGIN { exit !(a <= b) }' && { pw=${WATT[$i]}; pick=$i; }
  done
  if [ "$pick" -ge 0 ]; then
    local d=$((TMAXA[0] - TMAXA[pick])); rel=$(awk -v a="${PERF[$pick]}" -v b="${PERF[0]}" 'BEGIN { printf "%d", (b > 0) ? a * 100 / b : 0 }')
    local wsave; wsave=$(awk -v a="${WATT[$pick]}" -v b="${WATT[0]}" 'BEGIN { print (b > 0 && a <= b * 0.95) ? 1 : 0 }')
    if [ "$pick" != 0 ] && { [ "$d" -ge 2 ] || [ "$wsave" = 1 ]; }; then
      say OK "Best trade" "${LAB[$pick]}: $rel% of the first case's speed${PWRK[$pick]:+$([ "${PWRK[$pick]}" = 1 ] && echo " at ${WATT[$pick]} W instead of ${WATT[0]} W")}, $(temp_delta "$d") cooler at its hottest" "the cheapest case within 5% of the fastest"
      if [ "$kind" = cap ]; then tip "A lower power cap kept the speed: ${LAB[$pick]} ran at $rel% of the speed of ${LAB[0]} and ran $(temp_delta "$d") cooler. To try it: echo $((${VAL[$pick]} * 1000000)) | sudo tee $(pl1_file)   (lasts until reboot; thermald or the power profile may set it back)"
      else tip "Fewer threads kept the speed: ${LAB[$pick]} ran at $rel% of the speed of ${LAB[0]} and ran $(temp_delta "$d") cooler. Use it in the reader settings (num_thread ${VAL[$pick]})"; fi
    elif [ "$bi" != 0 ]; then
      local gain; gain=$(awk -v a="${PERF[$bi]}" -v b="${PERF[0]}" 'BEGIN { printf "%d", (b > 0) ? (a * 100 / b) - 100 : 0 }')
      say OK "Fastest" "${LAB[$bi]}: $gain% faster than ${LAB[0]}" "the best speed of the cases; no cheaper case kept 95% of it and was clearly cooler"
      if [ "$kind" = cap ]; then tip "${LAB[$bi]} was the fastest: echo $((${VAL[$bi]} * 1000000)) | sudo tee $(pl1_file)   (lasts until reboot)"
      else tip "${LAB[$bi]} was the fastest ($gain% faster than ${LAB[0]}): num_thread ${VAL[$bi]} in the reader settings"; fi
    else
      say INFO "Best trade" "${LAB[0]} is the setting to keep" "it was the fastest, and no other case kept 95% of its speed while clearly cooler or cheaper (2 C or 5% less power)"
    fi
  fi
}

if [ $WATCH -gt 0 ]; then watch_changes $WATCH; elif [ $HEAT -gt 0 ]; then heat_test $HEAT; ec_section; elif [ $CAPTEST = 1 ]; then sweep_test cap; ec_section; elif [ $THREADTEST = 1 ]; then sweep_test threads; ec_section; elif [ $POWERONLY = 1 ]; then power_detail; ec_section; else rest_report; ec_section; fi

if [ ${#TIPS[@]} -gt 0 ]; then
  section "Suggestions (nothing was changed; run --help for what each setting does)"
  for t in "${TIPS[@]}"; do say INFO "try" "$t"; done
fi

# ---- output ---------------------------------------------------------------------------------------------------------
STAMP=$(date '+%Y-%m-%d %H:%M')
BLOCK=$(
  echo "=== PASTE THIS ==="
  echo "perfcheck $STAMP  on AC: $ON_AC"
  printf '%s\n' "${PASTE[@]}"
  echo "=== END ==="
)
if [ $PASTE_ONLY = 0 ]; then
  printf '%s\n' "${BOLD}perfcheck $STAMP${OFF}"
  printf '%s\n' "${SCREEN[@]}"
  echo
  echo "${DIM}Green is as good as it gets, yellow is worth a look, red costs you speed. Copy the block below to share.${OFF}"
fi
echo
echo "$BLOCK"

# the file: the block, then the raw output of a few commands for a closer look later
if [ $SAVE = 1 ]; then
  HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
  case $ON_AC in yes) src=charger ;; no) src=battery ;; *) src=unknown-power ;; esac
  name="perfcheck-$src$([ $POWERONLY = 1 ] && echo -power)$([ $WATCH -gt 0 ] && echo -watch)$([ $HEAT -gt 0 ] && echo -heat)$([ $CAPTEST = 1 ] && echo -captest)$([ $THREADTEST = 1 ] && echo -threadtest)$([ $OLLAMA = 1 ] && echo -ollama)-$(date '+%Y%m%d-%H%M%S').txt"
  if [ -z "$OUT" ]; then dest="$HERE/results/$name"
  elif [ -d "$OUT" ] || [ "${OUT%/}" != "$OUT" ]; then dest="${OUT%/}/$name"
  else dest=$OUT; fi
  if mkdir -p "$(dirname "$dest")" 2> /dev/null && {
    echo "$BLOCK"
    echo
    echo "=== RAW OUTPUT (for a closer look) ==="
    raw() { echo; echo "--- $1"; shift; "$@" 2>&1 | head -${RAWLINES:-40}; }
    raw "lscpu" lscpu
    raw "uptime" uptime
    raw "free -h" free -h
    raw "frequencies now (MHz, fastest 6)" bash -c "grep MHz /proc/cpuinfo | sort -t: -k2 -n | tail -6"
    have powerprofilesctl && raw "powerprofilesctl list" powerprofilesctl list
    raw "power supplies" bash -c 'for d in /sys/class/power_supply/*; do echo "== $d"; for f in type online status capacity power_now voltage_now current_now voltage_max current_max energy_full energy_full_design; do [ -r "$d/$f" ] && echo "$f=$(cat "$d/$f")"; done; done'
    raw "busiest processes" bash -c "ps -eo pcpu,pmem,rss,comm --sort=-pcpu | head -8"
    RAWLINES=80 raw "thermal zones and trip points" bash -c 'for z in /sys/class/thermal/thermal_zone*; do echo "== $(basename $z) $(cat $z/type) temp=$(cat $z/temp) policy=$(cat $z/policy 2>/dev/null)"; for t in $z/trip_point_*_temp; do [ -r "$t" ] && echo "   trip $(basename $t .txt) $(cat $t) $(cat ${t%_temp}_type 2>/dev/null)"; done; done'
    RAWLINES=80 raw "cooling devices (type cur/max)" bash -c 'for d in /sys/class/thermal/cooling_device*; do echo "$(basename $d) $(cat $d/type) $(cat $d/cur_state)/$(cat $d/max_state)"; done' 
    [ -n "$EC_RAW" ] && { echo; echo "=== framework_tool (the controller) ==="; echo "$EC_RAW"; }
    if [ $OLLAMA = 1 ]; then
      have ollama && raw "ollama ps" ollama ps
      raw "ollama processes" bash -c "ps -eo pid,pcpu,nlwp,rss,args | grep -E 'ollama|llama-server' | grep -v grep"
    fi
  } > "$dest" 2> /dev/null; then
    echo "Saved: $dest" >&2
  else
    echo "Could not save to $dest (use --out FILE, or --no-save)" >&2
  fi
fi
