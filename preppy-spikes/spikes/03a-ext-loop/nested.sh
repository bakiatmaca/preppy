#!/bin/bash
# Loop (a): nested GNOME Shell, run in the foreground over SSH.
# Usage (on the VM): bash ~/spikes/03a-ext-loop/nested.sh <headless|devkit> [hold_seconds]
#
# Isolation (see the sources section of RESULT.md):
#   - dbus-run-session          : separate session bus (no conflict with the main org.gnome.Shell)
#   - GSETTINGS_BACKEND=memory  : enable/disable does not write to the main session's dconf
#   - XDG_DATA_HOME=<spike dir> : extension and shell state files are not under ~/.local/share
# Every process exits when the script ends: the shell is killed explicitly, then the bus is closed by dbus-run-session.
set -u
MODE=${1:?headless|devkit}
HOLD=${2:-3}
UUID=preppy-spike@local
BASE=$HOME/spikes/03a-ext-loop
export XDG_DATA_HOME=$BASE/nested-data
export XDG_RUNTIME_DIR=/run/user/$(id -u)
export GSETTINGS_BACKEND=memory
mkdir -p "$XDG_DATA_HOME/gnome-shell/extensions"
rm -rf "$XDG_DATA_HOME/gnome-shell/extensions/$UUID"
cp -r "$BASE/$UUID" "$XDG_DATA_HOME/gnome-shell/extensions/"

case $MODE in
  headless) FLAGS=(--headless --virtual-monitor 1280x800); unset WAYLAND_DISPLAY ;;
  devkit)   FLAGS=(--devkit); export WAYLAND_DISPLAY=wayland-0 ;;  # mutter-devkit viewer opens in the main session
  *) echo "bad mode"; exit 2 ;;
esac

LOG=$BASE/raw/nested-$MODE-$(date +%H%M%S).log
ts() { date +%H:%M:%S.%3N; }

export -f ts
export UUID HOLD LOG
T0=$(date +%s.%N)
dbus-run-session -- bash -c '
  echo "$(ts) start gnome-shell ${0} ${*}" >>"$LOG"
  gnome-shell --wayland --no-x11 "$@" >>"$LOG" 2>&1 &
  SP=$!
  if ! gdbus wait --session --timeout 60 org.gnome.Shell; then
    echo "$(ts) org.gnome.Shell did not appear" | tee -a "$LOG"; kill $SP; wait $SP; exit 1
  fi
  # org.gnome.Shell appears before extensions are loaded: wait for the extension to be listed
  for i in $(seq 1 100); do gnome-extensions list 2>/dev/null | grep -qx "$UUID" && break; sleep 0.1; done
  echo "$(ts) shell ready (pid $SP)" | tee -a "$LOG"
  echo "$(ts) gnome-extensions info:" | tee -a "$LOG"; gnome-extensions info "$UUID" 2>&1 | tee -a "$LOG"
  echo "$(ts) enable" | tee -a "$LOG";  gnome-extensions enable  "$UUID" 2>&1 | tee -a "$LOG"
  sleep "$HOLD"
  echo "$(ts) state after enable:" | tee -a "$LOG"; gnome-extensions info "$UUID" 2>&1 | grep -E "State|Enabled" | tee -a "$LOG"
  echo "$(ts) disable" | tee -a "$LOG"; gnome-extensions disable "$UUID" 2>&1 | tee -a "$LOG"
  sleep 1
  echo "$(ts) kill shell" | tee -a "$LOG"; kill $SP; wait $SP; echo "$(ts) shell exit=$?" | tee -a "$LOG"
' nested "${FLAGS[@]}"
echo "elapsed=$(awk -v a="$T0" -v b="$(date +%s.%N)" 'BEGIN{printf "%.1f", b-a}')s log=$LOG"
echo "--- extension lines:"; grep -n "\[Preppy Spike\]\|$UUID" "$LOG"
