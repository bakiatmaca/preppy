#!/bin/bash
# Long-running nested shell (03b). Started in the foreground over SSH; ends when the stop file appears or at MAX seconds.
# Usage: bash session.sh <headless|devkit> <max_seconds> [WxH ...]   (one --virtual-monitor per WxH)
# Control: run/bus (nested bus address), run/wayland, run/x11, run/stop (stop request), run/pids (apps launched by app.sh)
# Isolation: same as 03a (dbus-run-session + GSETTINGS_BACKEND=memory + XDG_DATA_HOME).
set -u
MODE=${1:?headless|devkit}; MAX=${2:?max_seconds}; shift 2
MONS=("$@")
UUID=preppy-sensor@local
BASE=$HOME/spikes/03b-windows
RUN=$BASE/run
export XDG_DATA_HOME=$BASE/nested-data
export XDG_RUNTIME_DIR=/run/user/$(id -u)
export GSETTINGS_BACKEND=memory
rm -rf "$RUN"; mkdir -p "$RUN" "$XDG_DATA_HOME/gnome-shell/extensions" "$BASE/raw"
rm -rf "$XDG_DATA_HOME/gnome-shell/extensions/$UUID"
cp -r "$BASE/$UUID" "$XDG_DATA_HOME/gnome-shell/extensions/"

FLAGS=()
[ "${X11:-0}" = 1 ] || FLAGS+=(--no-x11)   # with X11 the nested shell hangs at startup (raw/session-headless-172600.log)
case $MODE in
  headless) FLAGS+=(--headless); unset WAYLAND_DISPLAY ;;
  devkit)   FLAGS+=(--devkit); [ -n "${DEVKIT_ARGS:-}" ] && FLAGS+=("--devkit-args=$DEVKIT_ARGS"); export WAYLAND_DISPLAY=wayland-0 ;;
  *) echo "bad mode"; exit 2 ;;
esac
for m in "${MONS[@]}"; do FLAGS+=(--virtual-monitor "$m"); done

LOG=$BASE/raw/session-$MODE-$(date +%H%M%S).log
echo "$LOG" > "$RUN/log"
ts() { date +%H:%M:%S.%3N; }
export -f ts
export UUID LOG RUN MAX

dbus-run-session -- bash -c '
  echo "$DBUS_SESSION_BUS_ADDRESS" > "$RUN/bus"
  echo "$(ts) start gnome-shell --wayland $*" | tee -a "$LOG"
  gnome-shell --wayland "$@" >>"$LOG" 2>&1 &
  SP=$!
  if ! gdbus wait --session --timeout 60 org.gnome.Shell; then
    echo "$(ts) org.gnome.Shell did not appear" | tee -a "$LOG"; kill $SP; wait $SP; exit 1
  fi
  for i in $(seq 1 100); do [ -e "$RUN/stop" ] && break; timeout 3 gnome-extensions list 2>/dev/null | grep -qx "$UUID" && break; sleep 0.1; done
  sed -n "s/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p" "$LOG" | head -1 > "$RUN/wayland"
  echo "$(ts) shell ready pid=$SP wayland=$(cat "$RUN/wayland")" | tee -a "$LOG"
  timeout 5 gnome-extensions enable "$UUID" 2>&1 | tee -a "$LOG"
  END=$(( $(date +%s) + MAX ))
  while [ ! -e "$RUN/stop" ] && [ "$(date +%s)" -lt "$END" ] && kill -0 $SP 2>/dev/null; do
    # Xwayland display (on demand): mutter writes it to the log once it starts
    [ -s "$RUN/x11" ] || sed -n "s/.*Using public X11 display \(:[0-9]*\).*/\1/p" "$LOG" | head -1 > "$RUN/x11"
    sleep 0.5
  done
  echo "$(ts) stopping (stopfile=$([ -e "$RUN/stop" ] && echo yes || echo no))" | tee -a "$LOG"
  timeout 5 gnome-extensions disable "$UUID" 2>&1 | tee -a "$LOG"; sleep 0.5
  if [ -s "$RUN/pids" ]; then
    for p in $(cat "$RUN/pids"); do kill "$p" 2>/dev/null && echo "$(ts) killed app pid $p" | tee -a "$LOG"; done
    sleep 1
  fi
  kill $SP 2>/dev/null; for i in $(seq 1 20); do kill -0 $SP 2>/dev/null || break; sleep 0.25; done; kill -9 $SP 2>/dev/null; wait $SP; echo "$(ts) shell exit=$?" | tee -a "$LOG"
' session "${FLAGS[@]}"
echo "log=$LOG"
