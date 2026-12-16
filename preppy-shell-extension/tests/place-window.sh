#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Scenario for tools/nested-test.sh (restore T-302): PlaceWindow (extension 1.1,
# docs/protocol.md §2.6, §5.1) on two virtual monitors. Steps of Spike 06 through
# PlaceWindow, checked with GetWindows; every error name of §5.1 once (AccessDenied is
# in tests/interface.sh).
# Usage:
#   VIRTUAL_MONITORS="1280x800 1280x800" \
#   SHELL_ENV="PREPPY_DEV_DAEMON=/home/<user>/preppy-nested/bin/preppyd-dev" \
#   SCENARIO=tests/place-window.sh tools/nested-test.sh
# Steps:
#   1. tests/apps/windows.js opens 2 NORMAL windows and a dialog;
#   2. the dev copy runs tests/place-window.js main (placement, flags, activate, unknown
#      keys, ShellChanged, WindowNotFound, InvalidArgs);
#   3. tests/apps/late-window.js opens a window and holds its first buffer back; the
#      dev copy runs tests/place-window.js notshown on it (NotShown after ~5 s).
set -uo pipefail
. "$(dirname "$0")/lib.sh"

FAILED=0
ok()   { echo "place OK:   $*"; }
fail() { echo "place FAIL: $*"; FAILED=1; }

spid=$(integ_shell_pid)
[ -n "$spid" ] || { fail "no pid for org.gnome.Shell"; exit 1; }
DEV=$(tr '\0' '\n' <"/proc/$spid/environ" | sed -n 's/^PREPPY_DEV_DAEMON=//p')
[ -n "$DEV" ] || { fail "shell needs PREPPY_DEV_DAEMON (SHELL_ENV)"; exit 1; }

WAYLAND_DISPLAY=$(sed -n 's/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p' "$LOG" | head -1)
[ -n "$WAYLAND_DISPLAY" ] || { fail "no Wayland display name in shell log"; exit 1; }
export WAYLAND_DISPLAY GDK_BACKEND=wayland

W=$XDG_RUNTIME_DIR/place-window
mkdir -p "$W"
BIN=$(dirname "$DEV")
created_bin=0; [ -d "$BIN" ] || created_bin=1
APP= LATE=
cleanup() {
    for p in $APP $LATE; do kill "$p" 2>/dev/null && wait "$p" 2>/dev/null; done
    rm -rf "$W" "$DEV"
    [ "$created_bin" -eq 1 ] && rmdir "$BIN" 2>/dev/null
    true
}
trap cleanup EXIT

make_caller "$DEV"
DRIVER=$TESTS_DIR/place-window.js

# --- 1. windows
gjs -m "$TESTS_DIR/apps/windows.js" 2 "$W/ready" >"$W/app.out" 2>&1 &
APP=$!
for i in $(seq 1 100); do [ -e "$W/ready" ] && break; kill -0 "$APP" 2>/dev/null || break; sleep 0.1; done
[ -e "$W/ready" ] || { fail "test app not ready"; cat "$W/app.out"; exit 1; }

# --- 2. main steps
timeout 90 "$DEV" -m "$DRIVER" main; rc=$?
[ "$rc" -eq 0 ] && ok "main steps" || fail "main steps exit=$rc"

# --- 3. NotShown
timeout 15 "$DEV" -m "$DRIVER" ids >"$W/ids" || fail "ids"
gjs -m "$TESTS_DIR/apps/late-window.js" "$W/late-ready" 10000 >"$W/late.out" 2>&1 &
LATE=$!
for i in $(seq 1 100); do [ -e "$W/late-ready" ] && break; kill -0 "$LATE" 2>/dev/null || break; sleep 0.1; done
if [ -e "$W/late-ready" ]; then
    timeout 30 "$DEV" -m "$DRIVER" notshown "$W/ids"; rc=$?
    [ "$rc" -eq 0 ] && ok "NotShown" || fail "NotShown exit=$rc"
else
    fail "late window app not ready"; cat "$W/late.out"
fi

# The shell is still there after all of it.
[ -n "$(integ_shell_pid)" ] && ok "gnome-shell still running" || fail "gnome-shell gone"

echo "--- app output"; cat "$W/app.out"
echo "--- late app output"; cat "$W/late.out"
exit "$FAILED"
