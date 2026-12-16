#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Scenario for tools/nested-test.sh (T-031): the caller pattern works on the nested bus.
# A gjs-console copy asks the bus for its own pid (GetConnectionUnixProcessID with its own
# unique name) and reads /proc/<pid>/exe: it must see the copy's path, and with
# --unlink-self the path with " (deleted)".
# Usage: SCENARIO=tests/caller-smoke.sh tools/nested-test.sh
set -uo pipefail
. "$(dirname "$0")/lib.sh"

# Under the nested XDG_RUNTIME_DIR, which nested-test.sh deletes after the run.
D=$XDG_RUNTIME_DIR/caller-smoke
trap 'rm -rf "$D"' EXIT
BUS=(org.freedesktop.DBus /org/freedesktop/DBus)
PID_OF_SELF=(org.freedesktop.DBus.GetConnectionUnixProcessID "('@SELF@',)")

FAILED=0
ok()   { echo "caller-smoke OK:   $*"; }
fail() { echo "caller-smoke FAIL: $*"; FAILED=1; }
# expect <name> <want-rc> <rc> <output> <fixed string>...: output must contain each string
expect() {
    local name=$1 want=$2 rc=$3 out=$4 s; shift 4
    echo "$name: rc=$rc $out"
    [ "$rc" -eq "$want" ] || { fail "$name: exit $rc, want $want"; return; }
    for s in "$@"; do grep -qF -- "$s" <<<"$out" || { fail "$name: missing $s"; return; }; done
    ok "$name"
}

make_caller "$D/preppyd-a"
out=$(timeout 15 "$D/preppyd-a" -m "$CALLER_JS" --exe-of-reply "${BUS[@]}" "${PID_OF_SELF[@]}"); rc=$?
expect "pid of own name -> copy path" 0 "$rc" "$out" \
    "\"self_exe\":\"$D/preppyd-a\"" "\"reply_exe\":\"$D/preppyd-a\""

make_caller "$D/preppyd-b"
out=$(timeout 15 "$D/preppyd-b" -m "$CALLER_JS" --unlink-self --exe-of-reply \
    "${BUS[@]}" "${PID_OF_SELF[@]}"); rc=$?
expect "--unlink-self -> path (deleted)" 0 "$rc" "$out" "\"reply_exe\":\"$D/preppyd-b (deleted)\""
[ ! -e "$D/preppyd-b" ] && ok "--unlink-self removed the copy" || fail "$D/preppyd-b still exists"

out=$(timeout 15 "$D/preppyd-a" -m "$CALLER_JS" "${BUS[@]}" org.freedesktop.DBus.NoSuchMethod); rc=$?
expect "error name is printed" 2 "$rc" "$out" '"error":"org.freedesktop.DBus.Error.UnknownMethod"'

out=$(timeout 15 "$D/preppyd-a" -m "$CALLER_JS" --exit-after-send "${BUS[@]}" "${PID_OF_SELF[@]}"); rc=$?
expect "--exit-after-send" 0 "$rc" "$out" '"sent":true'

exit "$FAILED"
