#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Run the GTK-free GJS unit tests (tests/unit/*.test.js) on the test VM with `gjs -m`,
# without gnome-shell and without a session bus. Local machine has no gjs (tasks.md).
#
# Usage (on the development machine): tools/unit-test.sh
# Env:   PREPPY_VM   ssh host (default: preppy-vm)
# Exit:  0 if every test file passed and nothing was left on the VM, 1 otherwise.
#
# The files go to ~/preppy-gui-unit/ on the VM (same relative layout as the repo) and the
# directory is deleted afterwards. DBUS_SESSION_BUS_ADDRESS is unset for the run so
# nothing can reach the main session bus.
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
REPO=$(cd "$(dirname "$0")/.." && pwd)
# Modules under test and the tests themselves (relative to the repo); add new modules here.
UNIT_FILES=(src tests/unit)

ls "$REPO"/tests/unit/*.test.js >/dev/null 2>&1 || { echo "no tests/unit/*.test.js"; exit 1; }

echo "== copy to $HOST:~/preppy-gui-unit"
tar -C "$REPO" -cf - "${UNIT_FILES[@]}" | ssh "$HOST" '
    set -e
    rm -rf ~/preppy-gui-unit
    mkdir ~/preppy-gui-unit
    tar -C ~/preppy-gui-unit -xf -' || { echo "copy failed"; exit 1; }

echo "== run"
ssh "$HOST" bash -s <<'REMOTE'
cd ~/preppy-gui-unit || exit 1
rc=0
for t in tests/unit/*.test.js; do
    echo "--- gjs -m $t"
    env -u DBUS_SESSION_BUS_ADDRESS timeout 60 gjs -m "$t"; r=$?
    echo "--- $t exit=$r"
    [ "$r" -eq 0 ] || rc=1
done
cd ~ && rm -rf ~/preppy-gui-unit
exit $rc
REMOTE
RC=$?

LEFT=$(ssh "$HOST" '[ -e ~/preppy-gui-unit ] && echo "~/preppy-gui-unit still exists"; true')
[ -z "$LEFT" ] || { echo "FAIL: $LEFT"; RC=1; }
[ "$RC" -eq 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
exit "$RC"
