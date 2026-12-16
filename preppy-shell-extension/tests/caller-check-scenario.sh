#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Scenario for tools/nested-test.sh (T-034), run three times by tests/caller-check.sh.
# The expectation comes from the nested gnome-shell's own environment (SHELL_ENV reaches only
# that process): PREPPY_DEV_DAEMON non-empty -> mode=set, defined but empty -> mode=empty,
# absent -> mode=unset. Prints "caller-check mode=<mode>" so caller-check.sh can check it.
# Checks (FR-102; AC-102a, AC-102d, AC-102e, AC-102f, AC-102g):
#   gdbus                                   -> AccessDenied
#   copy at the dev path                    -> valid GetWindows reply (set) / AccessDenied
#   copy at the dev path, --unlink-self     -> valid GetWindows reply (set) / AccessDenied
#   copy at another path                    -> AccessDenied
# A valid reply: no error, type ((ut)aa{sv}), shell pid and starttime both non-zero.
# The window records themselves are checked by T-036 (tests/check-windows.js).
# Copies live in ~/preppy-nested/bin and are removed on exit.
set -uo pipefail
. "$(dirname "$0")/lib.sh"

DEST=org.gnome.Shell
OBJ=/org/gnome/Shell/Extensions/Preppy
CALL=($DEST $OBJ org.gnome.Shell.Extensions.Preppy1.GetWindows)
BIN=$HOME/preppy-nested/bin
DEFAULT_DEV=$BIN/preppyd-dev
OTHER=$BIN/preppyd-other
DENIED='"error":"org.freedesktop.DBus.Error.AccessDenied"'

FAILED=0
ok()   { echo "caller-check OK:   $*"; }
fail() { echo "caller-check FAIL: $*"; FAILED=1; }

# --- mode from the shell's environment
spid=$(timeout 10 gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus \
    --method org.freedesktop.DBus.GetConnectionUnixProcessID $DEST | sed -n 's/^(uint32 \([0-9]*\),)$/\1/p')
[ -n "$spid" ] || { echo "caller-check FAIL: no pid for $DEST"; exit 1; }
if ! envline=$(tr '\0' '\n' <"/proc/$spid/environ" | grep '^PREPPY_DEV_DAEMON='); then
    MODE=unset DEV=$DEFAULT_DEV
elif [ "$envline" = PREPPY_DEV_DAEMON= ]; then
    MODE=empty DEV=$DEFAULT_DEV
else
    MODE=set DEV=${envline#PREPPY_DEV_DAEMON=}
fi
echo "caller-check mode=$MODE shell_pid=$spid dev=$DEV"
case $DEV in "$BIN"/*) ;; *) echo "caller-check FAIL: dev path must be under $BIN"; exit 1 ;; esac
[ "$DEV" != "$OTHER" ] || { echo "caller-check FAIL: dev path equals $OTHER"; exit 1; }

created_bin=0; [ -d "$BIN" ] || created_bin=1
cleanup() {
    rm -f "$DEV" "$OTHER"
    [ "$created_bin" -eq 1 ] && rmdir "$BIN" 2>/dev/null
    true
}
trap cleanup EXIT

# expect <name> <output> <fixed string>
expect() {
    echo "$1: $2"
    grep -qF -- "$3" <<<"$2" && ok "$1" || fail "$1: want $3"
}
# expect_dev <name> <output>: a valid reply in mode=set, AccessDenied otherwise.
expect_dev() {
    if [ "$MODE" = set ]; then expect_reply "$1" "$2"; else expect "$1" "$2" "$DENIED"; fi
}
run_caller() { local exe=$1; shift; timeout 15 "$exe" -m "$CALLER_JS" "$@" "${CALL[@]}"; }

# --- gdbus
out=$(timeout 10 gdbus call --session --dest $DEST --object-path $OBJ \
    --method org.gnome.Shell.Extensions.Preppy1.GetWindows 2>&1)
expect "gdbus -> AccessDenied" "$out" 'GDBus.Error:org.freedesktop.DBus.Error.AccessDenied:'

# --- copy at the dev path
make_caller "$DEV"
expect_dev "dev path copy ($MODE)" "$(run_caller "$DEV")"

# --- copy at the dev path that deletes itself first -> exe "<dev> (deleted)"
make_caller "$DEV"
out=$(run_caller "$DEV" --unlink-self)
expect_dev "dev path copy --unlink-self ($MODE)" "$out"
[ ! -e "$DEV" ] && ok "--unlink-self removed $DEV" || fail "$DEV still exists"

# --- copy at another path
make_caller "$OTHER"
expect "other path copy -> AccessDenied" "$(run_caller "$OTHER")" "$DENIED"

exit "$FAILED"
