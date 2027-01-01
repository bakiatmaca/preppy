#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Run the GTK-free GJS unit tests (tests/unit/*.test.js) with `gjs -m`, without gnome-shell and
# without a session bus. The local machine has no gjs, so by default they run on the test VM.
#
# Usage: tools/unit-test.sh           on the development machine: copy to the VM and run there
#        tools/unit-test.sh --local   run here, in the repository (CI, a Fedora 45 container, the VM)
# Env:   PREPPY_VM   ssh host of the default mode (default: preppy-vm)
# Exit:  0 if every test file passed (and, by default, nothing was left on the VM), 1 otherwise.
#
# Default mode: the files go to ~/preppy-gui-unit/ on the VM (same relative layout as the repo) and
# the directory is deleted afterwards. In both modes DBUS_SESSION_BUS_ADDRESS is unset for the
# run so nothing can reach the session bus. Both modes run the same run_tests function on the
# same list (tests/unit/*.test.js; specs/ci-js-tests FR-1201, FR-1202).
set -uo pipefail

# The test loop, shared by both modes; the default mode sends its definition to the VM.
run_tests() {
    local rc=0 t r
    for t in tests/unit/*.test.js; do
        [ -e "$t" ] || { echo "no tests/unit/*.test.js"; return 1; }
        echo "--- gjs -m $t"
        env -u DBUS_SESSION_BUS_ADDRESS timeout 60 gjs -m "$t"; r=$?
        echo "--- $t exit=$r"
        [ "$r" -eq 0 ] || rc=1
    done
    return $rc
}

result() {
    [ "$1" -eq 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
    exit "$1"
}

LOCAL=0
case "${1-}" in
    --local) LOCAL=1 ;;
    "") ;;
    *) echo "usage: $0 [--local]" >&2; exit 2 ;;
esac

HOST=${PREPPY_VM:-preppy-vm}
REPO=$(cd "$(dirname "$0")/.." && pwd)
# Modules under test and the tests themselves (relative to the repo); add new modules here.
UNIT_FILES=(src tests/unit)

ls "$REPO"/tests/unit/*.test.js >/dev/null 2>&1 || { echo "no tests/unit/*.test.js"; exit 1; }

if [ "$LOCAL" -eq 1 ]; then
    echo "== run (local)"
    cd "$REPO" || result 1
    run_tests
    result $?
fi

echo "== copy to $HOST:~/preppy-gui-unit"
tar -C "$REPO" -cf - "${UNIT_FILES[@]}" | ssh "$HOST" '
    set -e
    rm -rf ~/preppy-gui-unit
    mkdir ~/preppy-gui-unit
    tar -C ~/preppy-gui-unit -xf -' || { echo "copy failed"; exit 1; }

echo "== run"
{
    declare -f run_tests
    cat <<'REMOTE'
cd ~/preppy-gui-unit || exit 1
run_tests; rc=$?
cd ~ && rm -rf ~/preppy-gui-unit
exit $rc
REMOTE
} | ssh "$HOST" bash -s
RC=$?

LEFT=$(ssh "$HOST" '[ -e ~/preppy-gui-unit ] && echo "~/preppy-gui-unit still exists"; true')
[ -z "$LEFT" ] || { echo "FAIL: $LEFT"; RC=1; }
result "$RC"
