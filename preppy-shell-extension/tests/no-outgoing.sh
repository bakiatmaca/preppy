#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Scenario for tools/nested-test.sh (T-038, AC-107b): the extension makes no outgoing calls
# of its own and does not start the daemon.
# Usage: SCENARIO=tests/no-outgoing.sh tools/nested-test.sh
# The scenario starts with the extension ACTIVE, so it first disables it; then:
#   dbus-monitor --profile on the nested bus -> enable -> wait 5 s -> one GetWindows (gdbus)
#   -> wait 1 s -> stop the monitor.
# Checks, on method calls ("mc") whose sender is the unique name owning org.gnome.Shell
# (the extension shares gnome-shell's connection, so these include the shell's own calls):
#   all have destination org.freedesktop.DBus, and all come after the incoming GetWindows;
#   at least one such call follows GetWindows (the caller check; shows the monitor sees them);
#   no preppyd runs on the nested bus (a preppyd on another bus, e.g. the main session's
#   packaged preppyd.service, is not counted).
# Leaves the extension ACTIVE (nested-test.sh disables it afterwards).
set -uo pipefail

IFACE=org.gnome.Shell.Extensions.Preppy1
WAIT=5
FAILED=0
ok()   { echo "no-outgoing OK:   $*"; }
fail() { echo "no-outgoing FAIL: $*"; FAILED=1; }
state() { timeout 3 gnome-extensions info "$UUID" 2>&1 | sed -n 's/^ *State: //p'; }
wait_state() { local i; for i in $(seq 1 50); do [ "$(state)" = "$1" ] && return 0; sleep 0.1; done; return 1; }

command -v dbus-monitor >/dev/null || { echo "no-outgoing FAIL: dbus-monitor not installed"; exit 1; }
SHELL_NAME=$(timeout 10 gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus \
    --method org.freedesktop.DBus.GetNameOwner org.gnome.Shell | sed -n "s/^('\(:[0-9.]*\)',)$/\1/p")
[ -n "$SHELL_NAME" ] || { echo "no-outgoing FAIL: no owner for org.gnome.Shell"; exit 1; }
echo "no-outgoing shell unique name=$SHELL_NAME"

W=$XDG_RUNTIME_DIR/no-outgoing
mkdir -p "$W"
MON=
cleanup() { [ -n "$MON" ] && kill "$MON" 2>/dev/null && wait "$MON" 2>/dev/null; rm -rf "$W"; true; }
trap cleanup EXIT

gnome-extensions disable "$UUID"
wait_state INACTIVE && ok "disabled before monitoring" || fail "state after disable: $(state)"

dbus-monitor --session --profile >"$W/monitor.txt" 2>"$W/monitor.err" &
MON=$!
for i in $(seq 1 50); do [ -s "$W/monitor.txt" ] && break; sleep 0.1; done
sleep 0.5
kill -0 "$MON" 2>/dev/null && ok "dbus-monitor running (pid $MON)" || { fail "dbus-monitor exited"; cat "$W/monitor.err"; exit 1; }

gnome-extensions enable "$UUID"
wait_state ACTIVE && ok "enabled under monitoring" || fail "state after enable: $(state)"
sleep "$WAIT"
out=$(timeout 10 gdbus call --session --dest org.gnome.Shell --object-path /org/gnome/Shell/Extensions/Preppy \
    --method $IFACE.GetWindows 2>&1)
echo "GetWindows (gdbus): $out"
sleep 1
kill "$MON"; wait "$MON" 2>/dev/null; MON=

# --profile columns: type timestamp serial sender destination path interface member
calls=$(awk -v s="$SHELL_NAME" -v i="$IFACE" '
    $1 == "mc" && ($5 == s || $5 == "org.gnome.Shell") && $7 == i && $8 == "GetWindows" && !seen {
        seen = NR; print "IN " $0; next }
    $1 == "mc" && $4 == s { print (seen ? "AFTER " : "BEFORE ") $0 }' "$W/monitor.txt")
echo "monitor: $(grep -c . "$W/monitor.txt") lines; shell-related method calls:"
echo "$calls"
grep -q '^IN ' <<<"$calls" && ok "incoming GetWindows seen" || fail "incoming GetWindows not in monitor log"
before=$(grep '^BEFORE ' <<<"$calls")
[ -z "$before" ] && ok "no method call from $SHELL_NAME before GetWindows (enable + ${WAIT} s idle)" \
    || fail "method calls from $SHELL_NAME before GetWindows"
after=$(grep '^AFTER ' <<<"$calls")
[ -n "$after" ] && ok "$(grep -c . <<<"$after") call(s) from $SHELL_NAME after GetWindows" \
    || fail "no call from $SHELL_NAME after GetWindows (caller check not seen)"
other=$(awk '$1 != "IN" && $6 != "org.freedesktop.DBus"' <<<"$calls")
[ -z "$other" ] && ok "every call from $SHELL_NAME has destination org.freedesktop.DBus" \
    || fail "calls from $SHELL_NAME to other destinations"

p=$(for q in $(pgrep -x preppyd); do
        tr '\0' '\n' <"/proc/$q/environ" 2>/dev/null |
            grep -qxF "DBUS_SESSION_BUS_ADDRESS=$DBUS_SESSION_BUS_ADDRESS" && echo "$q"
    done)
[ -z "$p" ] && ok "no preppyd on the nested bus" || fail "preppyd running on the nested bus: $p"

gnome-extensions enable "$UUID" 2>/dev/null; wait_state ACTIVE || fail "not ACTIVE at the end"
exit "$FAILED"
