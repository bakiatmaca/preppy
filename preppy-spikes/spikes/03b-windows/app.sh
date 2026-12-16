#!/bin/bash
# Launch a process into the nested session: bash app.sh [--x11] <command...>
# Environment: nested bus + nested Wayland (or Xwayland) display. The pid is written to run/pids; session.sh kills it on stop.
set -u
RUN=$HOME/spikes/03b-windows/run
[ -s "$RUN/bus" ] || { echo "no nested session"; exit 1; }
export DBUS_SESSION_BUS_ADDRESS=$(cat "$RUN/bus")
export XDG_RUNTIME_DIR=/run/user/$(id -u)
export XDG_DATA_HOME=$HOME/spikes/03b-windows/nested-data
export GSETTINGS_BACKEND=memory
export XDG_CURRENT_DESKTOP=GNOME
if [ "${1:-}" = "--x11" ]; then
  shift
  export GDK_BACKEND=x11
  export DISPLAY=${X11_DISPLAY:-$(cat "$RUN/x11" 2>/dev/null)}
  [ -n "$DISPLAY" ] || { echo "x11 display unknown (set X11_DISPLAY)"; exit 1; }
  unset WAYLAND_DISPLAY
else
  export WAYLAND_DISPLAY=$(cat "$RUN/wayland")
  export GDK_BACKEND=wayland
  unset DISPLAY
fi
OUT=$HOME/spikes/03b-windows/raw/app-$(basename "$1")-$(date +%H%M%S).out
setsid -f "$@" >"$OUT" 2>&1 < /dev/null
sleep 0.3
P=$(pgrep -n -f -- "$*")
echo "$P" >> "$RUN/pids"
echo "launched pid=$P env: WAYLAND_DISPLAY=${WAYLAND_DISPLAY:-} DISPLAY=${DISPLAY:-} out=$OUT"
