#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Scenario for tools/nested-test.sh (T-035, AC-102c): a caller that exits during the call
# is denied without an exception, and the shell keeps running.
# Usage:
#   SHELL_ENV=PREPPY_DEV_DAEMON=/home/preppy-onw/preppy-nested/bin/preppyd-dev \
#   SCENARIO=tests/caller-exit.sh tools/nested-test.sh
# The caller sits at the allowed dev path, so the only reason to deny is that it is gone.
# To make that deterministic the nested gnome-shell is stopped (SIGSTOP) while the caller
# sends GetWindows (--exit-after-send) and exits; after SIGCONT the shell handles a call
# whose sender has already left the bus, so GetConnectionUnixProcessID fails.
# Checks: "[Preppy] caller denied: <reason>" in the shell log (reason not "exe not allowed"),
# no JS exception line in the log, shell still running and answering, the dev copy still
# gets past the check. "Gets past the check" = a valid GetWindows reply (lib.sh expect_reply).
set -uo pipefail
. "$(dirname "$0")/lib.sh"

DEST=org.gnome.Shell
OBJ=/org/gnome/Shell/Extensions/Preppy
IFACE=org.gnome.Shell.Extensions.Preppy1
CALL=($DEST $OBJ $IFACE.GetWindows)

FAILED=0
ok()   { echo "caller-exit OK:   $*"; }
fail() { echo "caller-exit FAIL: $*"; FAILED=1; }

spid=$(timeout 10 gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus \
    --method org.freedesktop.DBus.GetConnectionUnixProcessID $DEST | sed -n 's/^(uint32 \([0-9]*\),)$/\1/p')
[ -n "$spid" ] || { echo "caller-exit FAIL: no pid for $DEST"; exit 1; }
DEV=$(tr '\0' '\n' <"/proc/$spid/environ" | sed -n 's/^PREPPY_DEV_DAEMON=//p')
[ -n "$DEV" ] || { echo "caller-exit FAIL: run with SHELL_ENV=PREPPY_DEV_DAEMON=<dev path>"; exit 1; }
echo "caller-exit shell_pid=$spid dev=$DEV"

BIN=$(dirname "$DEV")
created_bin=0; [ -d "$BIN" ] || created_bin=1
cleanup() {
    kill -CONT "$spid" 2>/dev/null
    rm -f "$DEV"
    [ "$created_bin" -eq 1 ] && rmdir "$BIN" 2>/dev/null
    true
}
trap cleanup EXIT
make_caller "$DEV"

# Baseline: the dev copy passes the check (so a denial below is caused by the exit).
out=$(timeout 15 "$DEV" -m "$CALLER_JS" "${CALL[@]}")
expect_reply "baseline: dev copy passes the check" "$out"

denials_before=$(grep -c '\[Preppy\] caller denied: ' "$LOG")

# Caller exits while the shell is stopped.
kill -STOP "$spid"
out=$(timeout 15 "$DEV" -m "$CALLER_JS" --exit-after-send "${CALL[@]}"); rc=$?
echo "exit-after-send: rc=$rc $out"
[ "$rc" -eq 0 ] && grep -qF '"sent":true' <<<"$out" && ok "caller sent and exited" \
    || fail "caller: rc=$rc"
sleep 0.5   # let the bus process the disconnect before the shell runs again
kill -CONT "$spid"

line=
for i in $(seq 1 50); do
    line=$(grep '\[Preppy\] caller denied: ' "$LOG" | tail -n +"$((denials_before + 1))" | head -1)
    [ -n "$line" ] && break
    sleep 0.1
done
echo "denial line: ${line:-<none>}"
if [ -z "$line" ]; then
    fail "no '[Preppy] caller denied:' line after the caller exited"
elif grep -qF 'exe not allowed' <<<"$line"; then
    fail "denied for the wrong reason"
else
    ok "denial logged with reason"
fi

errs=$(grep -c 'JS ERROR' "$LOG")
[ "$errs" -eq 0 ] && ok "no JS exception lines in shell log" || fail "$errs JS exception line(s) in shell log"
kill -0 "$spid" 2>/dev/null && ok "gnome-shell $spid still running" || fail "gnome-shell $spid gone"
out=$(timeout 10 gdbus call --session --dest $DEST --object-path $OBJ \
    --method org.freedesktop.DBus.Properties.Get $IFACE Version 2>&1)
[ "$out" = "(<uint32 1>,)" ] && ok "shell answers: Version $out" || fail "Version after exit: $out"
out=$(timeout 15 "$DEV" -m "$CALLER_JS" "${CALL[@]}")
expect_reply "dev copy still passes the check" "$out"

exit "$FAILED"
