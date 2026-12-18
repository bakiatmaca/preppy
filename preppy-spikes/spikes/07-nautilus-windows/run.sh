#!/bin/bash
# Spike 07: Nautilus window object paths and ShowFolders behaviour, in a nested headless shell (K11).
# Usage (on the VM): bash ~/spikes/07-nautilus-windows/run.sh <stage>   (1: ShowFolders, 2: org.gtk.Application.Open, 3: tabs after new windows)
# Isolation as 03a/03b: dbus-run-session + GSETTINGS_BACKEND=memory + XDG_DATA_HOME under the spike dir.
# Everything started here (nested shell, Nautilus) is stopped at the end. Folders used: dirs/ in the spike dir.
set -u
UUID=preppy-probe@local
BASE=$HOME/spikes/07-nautilus-windows
export XDG_DATA_HOME=$BASE/nested-data
export XDG_RUNTIME_DIR=/run/user/$(id -u)
export GSETTINGS_BACKEND=memory
mkdir -p "$BASE/raw" "$XDG_DATA_HOME/gnome-shell/extensions" "$BASE/dirs/a" "$BASE/dirs/b" "$BASE/dirs/c" "$BASE/dirs/d"
rm -rf "$XDG_DATA_HOME/gnome-shell/extensions/$UUID"
cp -r "$BASE/$UUID" "$XDG_DATA_HOME/gnome-shell/extensions/"
STAGE=${1:?stage 1|2|3}
LOG=$BASE/raw/session-$STAGE-$(date +%H%M%S).log
export UUID LOG BASE STAGE
unset WAYLAND_DISPLAY DISPLAY

dbus-run-session -- bash -c '
  ts() { date +%H:%M:%S.%3N; }
  say() { echo "$(ts) $*" | tee -a "$LOG"; }
  gnome-shell --wayland --headless --no-x11 --virtual-monitor 1280x800 >>"$LOG" 2>&1 &
  SP=$!
  gdbus wait --session --timeout 60 org.gnome.Shell || { say "no shell"; kill $SP; exit 1; }
  for i in $(seq 1 100); do timeout 3 gnome-extensions list 2>/dev/null | grep -qx "$UUID" && break; sleep 0.1; done
  WL=$(sed -n "s/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p" "$LOG" | head -1)
  say "shell pid=$SP wayland=$WL"
  timeout 5 gnome-extensions enable "$UUID" 2>&1 | tee -a "$LOG"

  # Nautilus as a service in the nested session (so ShowFolders reaches this instance, not D-Bus activation)
  # The pid comes from $! (not pgrep): the main session runs a Nautilus with the same argv.
  WAYLAND_DISPLAY=$WL GDK_BACKEND=wayland XDG_CURRENT_DESKTOP=GNOME nautilus --gapplication-service \
    >"$BASE/raw/nautilus.out" 2>&1 </dev/null &
  NP=$!; say "nautilus pid=$NP"
  gdbus wait --session --timeout 20 org.freedesktop.FileManager1 || say "no FileManager1"

  show() { say "ShowFolders $*"; gdbus call --session -d org.freedesktop.FileManager1 -o /org/freedesktop/FileManager1 \
    -m org.freedesktop.FileManager1.ShowFolders "$1" "" 2>&1 | tee -a "$LOG"; sleep 3; }
  owl() { say "OpenWindowsWithLocations ($1):"; gdbus call --session -d org.freedesktop.FileManager1 -o /org/freedesktop/FileManager1 \
    -m org.freedesktop.DBus.Properties.Get org.freedesktop.FileManager1 OpenWindowsWithLocations 2>&1 | tee -a "$LOG"; }

  D="file://$BASE/dirs"
  gopen() { say "org.gtk.Application.Open $1 hint=$2"; gdbus call --session -d org.gnome.Nautilus -o /org/gnome/Nautilus \
    -m org.gtk.Application.Open "$1" "$2" "{}" 2>&1 | tee -a "$LOG"; sleep 3; }
  case "$STAGE" in
  1)
    show "[\"$D/a\"]";             owl "after a"
    show "[\"$D/b\"]";             owl "after b"
    show "[\"$D/c\", \"$D/d\"]";   owl "after c+d in one call"
    show "[\"$D/a\"]";             owl "after a again" ;;
  2)
    show "[\"$D/a\"]";                       owl "after ShowFolders a"
    gopen "[\"$D/b\"]" "new-window";         owl "after Open b new-window"
    gopen "[\"$D/c\", \"$D/d\"]" "new-window"; owl "after Open c+d new-window"
    gopen "[\"$D/a\"]" "";                   owl "after Open a no hint" ;;
  3)
    gopen "[\"$D/a\"]" "new-window";         owl "after Open a new-window"
    gopen "[\"$D/b\"]" "new-window";         owl "after Open b new-window"
    show "[\"$D/c\", \"$D/d\"]";             owl "after ShowFolders c+d"
    gopen "[\"$D/a\"]" "new-window";         owl "after Open a new-window (already open)" ;;
  esac
  sleep 2

  say "stopping"
  timeout 5 gnome-extensions disable "$UUID" 2>&1 | tee -a "$LOG"
  [ -n "$NP" ] && kill "$NP" 2>/dev/null && say "killed nautilus $NP"
  sleep 1
  kill $SP 2>/dev/null; for i in $(seq 1 20); do kill -0 $SP 2>/dev/null || break; sleep 0.25; done; kill -9 $SP 2>/dev/null
  wait $SP; say "shell exit=$?"
'
echo "log=$LOG"
