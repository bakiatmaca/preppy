#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# T-041 run 1, scenario for tools/nested-test.sh (started by tools/integration-test.sh):
# the real extension and the real preppyd (built with -tags devtools) on the nested bus.
#   - tests/apps/windows.js with N windows: preppyd --check-extension -> Success,
#     N+1 records (AC-104); its shell identity == GetConnectionUnixProcessID("org.gnome.Shell")
#     and /proc/<pid>/stat field 22 (AC-105);
#   - gnome-extensions disable -> preppyd --check-extension -> ExtensionMissing (AC-109a).
set -uo pipefail
. "$(dirname "$0")/lib.sh"

N=3
integ_common real || exit 1

WAYLAND_DISPLAY=$(sed -n 's/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p' "$LOG" | head -1)
[ -n "$WAYLAND_DISPLAY" ] || { integ_fail "no Wayland display name in shell log"; exit 1; }
export WAYLAND_DISPLAY GDK_BACKEND=wayland

W=$XDG_RUNTIME_DIR/integration-real
mkdir -p "$W"
APP=
cleanup() {
    [ -n "$APP" ] && kill "$APP" 2>/dev/null && wait "$APP" 2>/dev/null
    rm -rf "$W"
    true
}
trap cleanup EXIT

gjs -m "$TESTS_DIR/apps/windows.js" "$N" "$W/ready" >"$W/app.out" 2>&1 &
APP=$!
for i in $(seq 1 100); do [ -e "$W/ready" ] && break; kill -0 "$APP" 2>/dev/null || break; sleep 0.1; done
if [ ! -e "$W/ready" ]; then
    integ_fail "test app not ready"; cat "$W/app.out"; exit 1
fi
integ_ok "test app pid=$APP ready ($N windows + 1 dialog)"

# --- AC-104, AC-105: success with N+1 records and the shell identity
integ_run_check real-success
integ_check '[ "$CHECK_RC" -eq 0 ]' "exit code $CHECK_RC == 0"
res=$(integ_field result); wins=$(integ_field windows); shell=$(integ_field shell)
integ_check '[ "$res" = Success ]' "result: $res == Success"
integ_check '[ "$wins" = $((N + 1)) ]' "windows: $wins == N+1 = $((N + 1)) (AC-104)"
want_shell="$SHELL_PID $(integ_starttime "$SHELL_PID")"
integ_check '[ "$shell" = "$want_shell" ]' \
    "shell: '$shell' == GetConnectionUnixProcessID + /proc/<pid>/stat f22 '$want_shell' (AC-105)"

# --- AC-109a: disabled extension
timeout 5 gnome-extensions disable "$UUID"
for i in $(seq 1 50); do
    s=$(timeout 3 gnome-extensions info "$UUID" 2>&1 | sed -n 's/^ *State: //p')
    [ "$s" = INACTIVE ] && break; sleep 0.1
done
integ_check '[ "$s" = INACTIVE ]' "extension state after disable: $s"
integ_run_check real-a
res=$(integ_field result)
integ_check '[ "$res" = ExtensionMissing ]' "result: $res == ExtensionMissing (AC-109a)"
integ_check '[ "$CHECK_RC" -ne 0 ]' "exit code $CHECK_RC != 0"

echo "--- app output"; cat "$W/app.out"
exit "$INTEG_FAILED"
