#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# T-034 verification (runs on the development machine).
#   1. Static: no Gio.Settings / getSettings in the extension source (FR-102: the dev path
#      comes only from the shell environment).
#   2. tools/nested-test.sh three times with SCENARIO=tests/caller-check-scenario.sh:
#        SHELL_ENV=PREPPY_DEV_DAEMON=<dev path>   -> scenario must report mode=set
#        no SHELL_ENV                             -> mode=unset
#        SHELL_ENV=PREPPY_DEV_DAEMON=             -> mode=empty
# Usage: tests/caller-check.sh      Env: PREPPY_VM (default preppy-vm)
# Exit:  0 if everything passed, 1 otherwise.
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
REPO=$(cd "$(dirname "$0")/.." && pwd)
FAILED=0
ok()   { echo "OK:   $*"; }
fail() { echo "FAIL: $*"; FAILED=1; }

echo "== static check"
if hits=$(cd "$REPO" && grep -nE 'Gio\.Settings|getSettings' -- *.js); then
    fail "settings use in extension source:"; echo "$hits"
else
    ok "no Gio.Settings / getSettings in $(cd "$REPO" && echo *.js)"
fi

VM_HOME=$(ssh "$HOST" 'echo $HOME') || { echo "ssh $HOST failed"; exit 1; }
DEV=$VM_HOME/preppy-nested/bin/preppyd-dev

run() {  # run <mode> [SHELL_ENV value]
    local mode=$1 out rc
    echo "== nested run: mode=$mode${2+ SHELL_ENV=$2}"
    if [ $# -ge 2 ]; then
        out=$(SHELL_ENV=$2 SCENARIO=tests/caller-check-scenario.sh "$REPO/tools/nested-test.sh" 2>&1)
    else
        out=$(env -u SHELL_ENV SCENARIO=tests/caller-check-scenario.sh "$REPO/tools/nested-test.sh" 2>&1)
    fi
    rc=$?
    grep -E '^(caller-check|OK:|FAIL:|RESULT:|log:)' <<<"$out"
    [ "$rc" -eq 0 ] && ok "mode=$mode: nested-test.sh passed" || fail "mode=$mode: nested-test.sh exit $rc"
    grep -qx "caller-check mode=$mode .*" <<<"$out" && ok "mode=$mode: scenario saw mode=$mode" \
        || fail "mode=$mode: scenario did not report mode=$mode"
}

run set "PREPPY_DEV_DAEMON=$DEV"
run unset
run empty "PREPPY_DEV_DAEMON="

[ "$FAILED" -eq 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
exit "$FAILED"
