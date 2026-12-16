#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Run Go tests that need a real D-Bus (build tag vmbus) on the test VM, each test
# binary on its own private session bus. Isolation and checks follow
# ../preppy-shell-extension/tools/nested-test.sh.
#
# Usage (on the development machine, not on the VM): tools/vm-bus-test.sh <package>...
#        e.g. tools/vm-bus-test.sh ./internal/bus
# Env:   PREPPY_VM   ssh host (default: preppy-vm)
# Exit:  0 if every test and every check passed, 1 otherwise.
#
# Build:  CGO_ENABLED=0 go test -c -tags vmbus, one binary per package, locally.
# On the VM (main session is not touched), under ~/preppy-bustest:
#   bin/                      test binaries
#   dbus-run-session          separate session bus; no gnome-shell on it. Its config
#                             (bus.conf) has only the empty services/ directory: an
#                             installed preppy package (D-Bus activation of
#                             /usr/libexec/preppyd) or any other service is never
#                             started on the test bus
#   XDG_RUNTIME_DIR           ~/preppy-bustest/runtime (0700), not /run/user/<uid>
#   GSETTINGS_BACKEND=memory  nothing activated on the bus writes the main dconf
#   PREPPY_BUSTEST=<stamp>    marks every process of the run (leftover check);
#                             the tests refuse to run without it
# ~/preppy-bustest is deleted after the run (FUSE mounts under it are unmounted first).
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
REPO=$(cd "$(dirname "$0")/.." && pwd)
STAMP=$(date +%Y%m%d-%H%M%S)
REMOTE_DIR=preppy-bustest   # relative to the VM user's home

FAILED=0
ok()   { echo "OK:   $*"; }
fail() { echo "FAIL: $*"; FAILED=1; }

[ $# -gt 0 ] || { echo "usage: $0 <package>..."; exit 1; }

# --- build ---------------------------------------------------------------------------
BUILD=$(mktemp -d) || exit 1
trap 'rm -rf "$BUILD"' EXIT
mkdir "$BUILD/bin"

echo "== build (tags vmbus)"
PKGS=$(cd "$REPO" && go list -tags vmbus "$@") || { echo "go list failed"; exit 1; }
for pkg in $PKGS; do
    bin=$(tr '/.' '__' <<<"$pkg").test
    (cd "$REPO" && CGO_ENABLED=0 go test -c -tags vmbus -o "$BUILD/bin/$bin" "$pkg") ||
        { echo "build failed: $pkg"; exit 1; }
    # go test -c writes nothing for a package without test files: that is an error here,
    # otherwise the run would pass without testing anything.
    [ -f "$BUILD/bin/$bin" ] || { echo "no test files: $pkg"; exit 1; }
    echo "built $pkg -> $bin"
done

# --- main session state --------------------------------------------------------------
main_state() {
    ssh "$HOST" '
        echo "enabled-extensions=$(gsettings get org.gnome.shell enabled-extensions)"
        echo "disabled-extensions=$(gsettings get org.gnome.shell disabled-extensions)"
        echo "xdg-document-portal=$(systemctl --user is-active xdg-document-portal.service)"'
}

echo "== main session before"
BEFORE=$(main_state) || { echo "ssh $HOST failed"; exit 1; }
echo "$BEFORE"
grep -qx 'xdg-document-portal=active' <<<"$BEFORE" || {
    echo "FAIL: main session xdg-document-portal is not active; isolation cannot be checked"
    exit 1; }

# --- copy ----------------------------------------------------------------------------
echo "== copy test binaries to $HOST:~/$REMOTE_DIR/bin"
tar -C "$BUILD" -cf - bin | ssh "$HOST" "
    set -e
    [ ! -e ~/$REMOTE_DIR ] || { echo '~/$REMOTE_DIR already exists (previous run?)'; exit 1; }
    mkdir -p ~/$REMOTE_DIR
    tar -C ~/$REMOTE_DIR -xf -" || { echo "copy failed"; exit 1; }

# --- run -----------------------------------------------------------------------------
echo "== run"
ssh "$HOST" bash -s -- "$REMOTE_DIR" "$STAMP" <<'REMOTE'
set -u
BASE=$HOME/$1 STAMP=$2
export XDG_RUNTIME_DIR=$BASE/runtime
export GSETTINGS_BACKEND=memory
unset DISPLAY WAYLAND_DISPLAY DBUS_SESSION_BUS_ADDRESS
cleanup() {  # unmount FUSE mounts under BASE before deleting it
    awk -v b="$BASE/" 'index($5, b) == 1 {print $5}' /proc/self/mountinfo | sort -r |
        while read -r m; do fusermount3 -u "$m" || fusermount3 -uz "$m"; done
    rm -rf "$BASE"
}
mkdir -m 0700 "$XDG_RUNTIME_DIR"
mkdir -m 0700 "$BASE/services"
cat >"$BASE/bus.conf" <<CONF
<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <keep_umask/>
  <listen>unix:dir=$XDG_RUNTIME_DIR</listen>
  <auth>EXTERNAL</auth>
  <servicedir>$BASE/services</servicedir>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
CONF

RC=0
cd "$BASE/bin" || exit 1
for t in ./*.test; do
    echo "--- $t"
    PREPPY_BUSTEST=$STAMP timeout 120 dbus-run-session --config-file="$BASE/bus.conf" -- "$t" -test.v -test.count=1 -test.timeout=90s
    r=$?
    echo "--- $t exit=$r"
    [ "$r" -eq 0 ] || RC=1
done
cd "$HOME"

# Services activated on the private bus exit after it closes; wait for them.
# (The marker is set only on the test command, so this grep does not match itself.)
run_procs() { grep -lzx "PREPPY_BUSTEST=$STAMP" /proc/[0-9]*/environ 2>/dev/null; }
for i in $(seq 1 40); do [ -z "$(run_procs)" ] && break; sleep 0.25; done
cleanup
exit $RC
REMOTE
RUN_RC=$?

# --- checks --------------------------------------------------------------------------
echo "== checks"
[ "$RUN_RC" -eq 0 ] && ok "tests passed" || fail "test run exit=$RUN_RC"

# Leftovers: any process carrying this run's marker, mounts or files under ~/preppy-bustest.
LEFT=$(ssh "$HOST" bash -s -- "$REMOTE_DIR" "$STAMP" <<'REMOTE'
BASE=$HOME/$1 STAMP=$2
for p in /proc/[0-9]*; do
    grep -qzx "PREPPY_BUSTEST=$STAMP" "$p/environ" 2>/dev/null &&
        echo "${p#/proc/} $(tr '\0' ' ' <"$p/cmdline")"
done
awk -v b="$BASE/" 'index($5, b) == 1 {print "mount " $5}' /proc/self/mountinfo
[ -e "$BASE" ] && echo "$BASE still exists"
true
REMOTE
)
[ -z "$LEFT" ] && ok "no leftover processes or files on $HOST" \
               || { fail "leftovers on $HOST:"; echo "$LEFT"; }

echo "== main session after"
AFTER=$(main_state)
echo "$AFTER"
[ "$BEFORE" = "$AFTER" ] && ok "main session gsettings and document portal unchanged" \
                         || { fail "main session state changed:"; diff <(echo "$BEFORE") <(echo "$AFTER"); }

[ "$FAILED" -eq 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
exit "$FAILED"
