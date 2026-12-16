#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Spike 06 (placement): nested headless GNOME Shell with TWO virtual monitors on the
# test VM; the probe extension runs placement calls on the test app's window and logs
# the state after each ("[spike06]" lines). Isolation as in spike 05 / nested-test.sh:
# dbus-run-session, GSETTINGS_BACKEND=memory, XDG_DATA_HOME and XDG_RUNTIME_DIR (0700)
# under ~/spikes/06-placement/nested, --no-x11; deleted after the run.
# Usage (development machine): spikes/06-placement/run-nested.sh
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
HERE=$(cd "$(dirname "$0")" && pwd)
UUID=placement-probe@local
STAMP=$(date +%H%M%S)

main_state() {
    ssh "$HOST" '
        echo "enabled-extensions=$(gsettings get org.gnome.shell enabled-extensions)"
        echo "disabled-extensions=$(gsettings get org.gnome.shell disabled-extensions)"
        echo "xdg-document-portal=$(systemctl --user is-active xdg-document-portal.service)"'
}

echo "== main session before"
BEFORE=$(main_state) || { echo "ssh $HOST failed"; exit 1; }
echo "$BEFORE"
grep -qx 'xdg-document-portal=active' <<<"$BEFORE" || { echo "main xdg-document-portal not active"; exit 1; }

echo "== copy"
tar -C "$HERE" -cf - "$UUID" app.js | ssh "$HOST" '
    set -e
    B=~/spikes/06-placement
    mkdir -p $B/raw
    rm -rf $B/src && mkdir -p $B/src && tar -C $B/src -xf -' || { echo "copy failed"; exit 1; }

echo "== nested run"
ssh "$HOST" bash -s -- "$UUID" "$STAMP" <<'REMOTE'
set -u
UUID=$1 STAMP=$2
B=$HOME/spikes/06-placement
N=$B/nested
export XDG_DATA_HOME=$N/data XDG_RUNTIME_DIR=$N/runtime GSETTINGS_BACKEND=memory
export XDG_CURRENT_DESKTOP=GNOME GDK_BACKEND=wayland
unset DISPLAY WAYLAND_DISPLAY
export LOG=$B/raw/nested-$STAMP.shell.log UUID B
cleanup() {
    awk -v b="$N/" 'index($5, b) == 1 {print $5}' /proc/self/mountinfo | sort -r |
        while read -r m; do fusermount3 -u "$m" || fusermount3 -uz "$m"; done
    rm -rf "$N"
}
cleanup
mkdir -p "$XDG_DATA_HOME/gnome-shell/extensions"
mkdir -m 0700 "$XDG_RUNTIME_DIR"
cp -r "$B/src/$UUID" "$XDG_DATA_HOME/gnome-shell/extensions/"

SPIKE06=$STAMP dbus-run-session -- bash -c '
    gnome-shell --wayland --no-x11 --headless --virtual-monitor 1280x800 --virtual-monitor 1280x800 >>"$LOG" 2>&1 &
    SP=$!
    gdbus wait --session --timeout 60 org.gnome.Shell || { echo "no org.gnome.Shell"; kill -9 $SP; exit 1; }
    for i in $(seq 1 100); do timeout 3 gnome-extensions list 2>/dev/null | grep -qx "$UUID" && break; sleep 0.1; done
    export WAYLAND_DISPLAY=$(sed -n "s/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p" "$LOG" | head -1)
    timeout 5 gnome-extensions enable "$UUID"; sleep 1
    echo "state: $(timeout 3 gnome-extensions info "$UUID" | sed -n "s/^ *State: //p")"
    gjs -m "$B/src/app.js" >>"$LOG" 2>&1 &
    APP=$!
    for i in $(seq 1 120); do grep -q "\[spike06-app\] after fullscreen" "$LOG" && break; sleep 0.5; done
    kill $APP 2>/dev/null; wait $APP 2>/dev/null
    timeout 5 gnome-extensions disable "$UUID"
    kill $SP; for i in $(seq 1 20); do kill -0 $SP 2>/dev/null || break; sleep 0.25; done
    kill -9 $SP 2>/dev/null; wait $SP 2>/dev/null
    true
'
sp() { grep -lzx "SPIKE06=$STAMP" /proc/[0-9]*/environ 2>/dev/null; }
for i in $(seq 1 40); do [ -z "$(sp)" ] && break; sleep 0.25; done
for p in $(sp); do p=${p#/proc/}; kill "${p%/environ}"; done
sleep 1
cleanup
REMOTE

mkdir -p "$HERE/raw"
scp -q "$HOST:spikes/06-placement/raw/nested-$STAMP.shell.log" "$HERE/raw/" || echo "FAIL: fetch log"
echo "== [spike06] lines"
grep -o "\[spike06\].*" "$HERE/raw/nested-$STAMP.shell.log"
grep -E "JS ERROR|placement-probe.*rror" "$HERE/raw/nested-$STAMP.shell.log" | head -5
echo "== leftovers"
ssh "$HOST" 'pgrep -af "[g]nome-shell --wayland|[d]bus-run-session"; [ -e ~/spikes/06-placement/nested ] && echo "nested dir still exists"; true'
echo "== main session after"
AFTER=$(main_state); echo "$AFTER"
[ "$BEFORE" = "$AFTER" ] && echo "OK: main session unchanged" || echo "FAIL: main session changed"
