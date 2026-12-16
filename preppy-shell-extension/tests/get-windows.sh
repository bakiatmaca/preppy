#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Scenario for tools/nested-test.sh (T-036): GetWindows returns the field table.
# Usage:
#   SHELL_ENV=PREPPY_DEV_DAEMON=/home/preppy-onw/preppy-nested/bin/preppyd-dev \
#   SCENARIO=tests/get-windows.sh tools/nested-test.sh
# Starts tests/apps/windows.js (N NORMAL windows + 1 modal dialog) on the nested Wayland
# display, then runs tests/check-windows.js from the gjs-console copy at the dev path.
set -uo pipefail
. "$(dirname "$0")/lib.sh"

N=3
APP_ID=io.github.bakiatmaca.PreppyTestWindows

spid=$(timeout 10 gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus \
    --method org.freedesktop.DBus.GetConnectionUnixProcessID org.gnome.Shell | sed -n 's/^(uint32 \([0-9]*\),)$/\1/p')
[ -n "$spid" ] || { echo "get-windows FAIL: no pid for org.gnome.Shell"; exit 1; }
DEV=$(tr '\0' '\n' <"/proc/$spid/environ" | sed -n 's/^PREPPY_DEV_DAEMON=//p')
[ -n "$DEV" ] || { echo "get-windows FAIL: run with SHELL_ENV=PREPPY_DEV_DAEMON=<dev path>"; exit 1; }

WAYLAND_DISPLAY=$(sed -n 's/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p' "$LOG" | head -1)
[ -n "$WAYLAND_DISPLAY" ] || { echo "get-windows FAIL: no Wayland display name in shell log"; exit 1; }
export WAYLAND_DISPLAY GDK_BACKEND=wayland
echo "get-windows shell_pid=$spid dev=$DEV wayland=$WAYLAND_DISPLAY"

W=$XDG_RUNTIME_DIR/get-windows
mkdir -p "$W"
BIN=$(dirname "$DEV")
created_bin=0; [ -d "$BIN" ] || created_bin=1
APP=
cleanup() {
    [ -n "$APP" ] && kill "$APP" 2>/dev/null && wait "$APP" 2>/dev/null
    rm -rf "$W" "$DEV"
    [ "$created_bin" -eq 1 ] && rmdir "$BIN" 2>/dev/null
    true
}
trap cleanup EXIT
make_caller "$DEV"

gjs -m "$TESTS_DIR/apps/windows.js" "$N" "$W/ready" >"$W/app.out" 2>&1 &
APP=$!
for i in $(seq 1 100); do [ -e "$W/ready" ] && break; kill -0 "$APP" 2>/dev/null || break; sleep 0.1; done
if [ ! -e "$W/ready" ]; then
    echo "get-windows FAIL: test app not ready"; cat "$W/app.out"; exit 1
fi
echo "get-windows app pid=$APP ready"

timeout 30 "$DEV" -m "$TESTS_DIR/check-windows.js" "$APP" "$N" "$APP_ID"; rc=$?
echo "--- app output"; cat "$W/app.out"
exit "$rc"
