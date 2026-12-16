#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Scenario for tools/nested-test.sh (T-032): org.gnome.Shell.Extensions.Preppy1 is published.
# Checks (AC-101, AC-103a, AC-103b, AC-106 introspection part, AC-107a):
#   - introspection of /org/gnome/Shell/Extensions/Preppy has Preppy1;
#   - Version is type "u", access "read"; the Preppy1 interface has no <signal>;
#   - Preppy1 has only the GetWindows and PlaceWindow (v1.1) methods and the Version
#     property, nothing about titles;
#   - Properties.Get Version from gdbus succeeds and is uint32 1 (v1.1, restore T-302);
#   - GetWindows and PlaceWindow from gdbus -> AccessDenied (gdbus is not an allowed
#     caller, FR-102, docs/protocol.md §2.2);
#   - well-known names on the bus are the same with the extension enabled and disabled.
# The scenario starts with the extension ACTIVE. For the name comparison it disables and
# re-enables it, and leaves it ACTIVE (nested-test.sh disables it afterwards).
# Usage: SCENARIO=tests/interface.sh tools/nested-test.sh
set -uo pipefail

DEST=org.gnome.Shell
OBJ=/org/gnome/Shell/Extensions/Preppy
IFACE=org.gnome.Shell.Extensions.Preppy1

FAILED=0
ok()   { echo "interface OK:   $*"; }
fail() { echo "interface FAIL: $*"; FAILED=1; }

introspect() { timeout 10 gdbus introspect --session --xml --dest $DEST --object-path $OBJ; }
# Well-known names only (unique names :1.N change with every connection).
names() {
    timeout 10 gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus \
        --method org.freedesktop.DBus.ListNames | grep -o "'[^']*'" | tr -d "'" | grep -v '^:' | sort
}
state() { timeout 3 gnome-extensions info "$UUID" 2>&1 | sed -n 's/^ *State: //p'; }
wait_state() {  # wait_state <STATE>: up to 5 s
    local i
    for i in $(seq 1 50); do [ "$(state)" = "$1" ] && return 0; sleep 0.1; done
    return 1
}

# --- introspection
xml=$(introspect); rc=$?
echo "$xml"
[ "$rc" -eq 0 ] || fail "introspect exit $rc"
block=$(awk -v i="<interface name=\"$IFACE\">" 'index($0, i) {on=1} on {print} on && /<\/interface>/ {exit}' <<<"$xml")
[ -n "$block" ] && ok "introspection has $IFACE" || fail "introspection has no $IFACE"

ver=$(grep -E '<property [^>]*name="Version"' <<<"$block")
grep -q 'type="u"' <<<"$ver" && grep -q 'access="read"' <<<"$ver" \
    && ok "Version: type u, access read ($(echo $ver))" || fail "Version property: '$ver'"
grep -q '<signal' <<<"$block" && fail "$IFACE has a <signal>" || ok "$IFACE has no <signal>"

methods=$(grep -o '<method name="[^"]*"' <<<"$block" | sed 's/.*name="//; s/"$//' | sort | tr '\n' ' ')
props=$(grep -o '<property [^>]*' <<<"$block" | grep -o 'name="[^"]*"' | sed 's/name="//; s/"$//' |
        sort | tr '\n' ' ')
[ "$methods" = "GetWindows PlaceWindow " ] && ok "methods: $methods" \
    || fail "methods: '$methods', want 'GetWindows PlaceWindow'"
[ "$props" = "Version " ] && ok "properties: $props" || fail "properties: '$props', want 'Version'"
grep -qi 'title' <<<"$block" && fail "$IFACE mentions a title" || ok "no title method/property/arg"

# --- Version from gdbus (not preppyd)
out=$(timeout 10 gdbus call --session --dest $DEST --object-path $OBJ \
    --method org.freedesktop.DBus.Properties.Get $IFACE Version 2>&1); rc=$?
echo "Properties.Get Version: rc=$rc $out"
[ "$rc" -eq 0 ] && [ "$out" = "(<uint32 1>,)" ] && ok "Version = uint32 1" \
    || fail "Properties.Get Version: rc=$rc '$out', want '(<uint32 1>,)'"

# --- GetWindows from gdbus -> AccessDenied (gdbus is not an allowed caller, FR-102)
out=$(timeout 10 gdbus call --session --dest $DEST --object-path $OBJ --method $IFACE.GetWindows 2>&1); rc=$?
echo "GetWindows: rc=$rc $out"
[ "$rc" -ne 0 ] && grep -qF 'GDBus.Error:org.freedesktop.DBus.Error.AccessDenied:' <<<"$out" \
    && ok "GetWindows -> AccessDenied" || fail "GetWindows: rc=$rc, want AccessDenied"

# --- PlaceWindow from gdbus -> AccessDenied before anything else is checked (§2.2)
out=$(timeout 10 gdbus call --session --dest $DEST --object-path $OBJ --method $IFACE.PlaceWindow \
    '(0, 0)' '1' '{}' 2>&1); rc=$?
echo "PlaceWindow: rc=$rc $out"
[ "$rc" -ne 0 ] && grep -qF 'GDBus.Error:org.freedesktop.DBus.Error.AccessDenied:' <<<"$out" \
    && ok "PlaceWindow -> AccessDenied" || fail "PlaceWindow: rc=$rc, want AccessDenied"

# --- no bus name owned: enabled / disabled / enabled again
with=$(names)
gnome-extensions disable "$UUID"
wait_state INACTIVE && ok "disabled for name comparison" || fail "state after disable: $(state)"
without=$(names)
introspect | grep -qF "<interface name=\"$IFACE\">" && fail "$IFACE still exported after disable" \
    || ok "$IFACE gone after disable"
gnome-extensions enable "$UUID"
wait_state ACTIVE && ok "enabled again" || fail "state after re-enable: $(state)"
again=$(names)
introspect | grep -qF "<interface name=\"$IFACE\">" && ok "$IFACE exported again after re-enable" \
    || fail "$IFACE missing after re-enable"
echo "well-known names (disabled): $(echo $without)"
if [ "$with" = "$without" ] && [ "$again" = "$without" ]; then
    ok "ListNames identical enabled/disabled/enabled"
else
    fail "ListNames differ:"
    diff <(echo "$without") <(echo "$with"); diff <(echo "$without") <(echo "$again")
fi

exit "$FAILED"
