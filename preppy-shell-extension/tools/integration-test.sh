#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# T-041: the real preppyd against the real extension, end to end, only in nested headless
# shells on the test VM (tools/nested-test.sh). preppyd runs only inside the nested
# dbus-run-session; nothing here calls the main session's bus.
#
# Usage (on the development machine): tools/integration-test.sh
# Env:   PREPPY_VM    ssh host (default: preppy-vm)
#        PREPPY_REPO  the preppy (Go) repository (default: ../preppy next to this repo)
#        NESTED_IMAGE optional podman image for the nested sessions (e.g.
#                     localhost/preppy-gnome50:44); passed on to tools/nested-test.sh through the
#                     environment (specs/gnome50-support FR-1306). Unset: the VM's gnome-shell.
#
# Steps:
#   0. Refuse to start (installing nothing) if ~/.local/share/gnome-shell/extensions/<uuid>
#      exists on the VM.
#   1. CGO_ENABLED=0 go build -tags devtools ./cmd/preppyd (--check-extension exists only
#      with this tag, T-040) for the VM's architecture; copy it to the VM at
#      ~/preppy-nested/bin/preppyd-dev, the path given to the nested shell as PREPPY_DEV_DAEMON.
#   2. Three nested-test.sh runs:
#        real         the repo's extension, SCENARIO=tests/integration-real.sh
#                     (AC-104, AC-105, AC-109a)
#        ext-error    EXT_SRC=tests/ext-error EXPECT_STATE=ERROR,
#                     SCENARIO=tests/integration-ext-error.sh (AC-109f)
#        out-of-date  EXT_SRC=tests/ext-out-of-date EXPECT_STATE=OUT_OF_DATE,
#                     SCENARIO=tests/integration-out-of-date.sh (AC-109g)
#   3. Across runs: every run passed; a separate XDG_RUNTIME_DIR in each run; the
#      out-of-date exit code differs from the disabled-extension (a) exit code.
#   4. Remove the preppyd copy; check that no preppyd, nested shell or bus process is left,
#      ~/preppy-nested/{data,runtime} are gone, ~/.local/share/gnome-shell/extensions/<uuid>
#      does not exist, and the main session state (enabled-extensions, disabled-extensions,
#      xdg-document-portal) is the same as before.
# Exit:  0 and "RESULT: PASS" only if every check passed; otherwise 1 and "RESULT: FAIL".
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
REPO=$(cd "$(dirname "$0")/.." && pwd)
PREPPY_REPO=${PREPPY_REPO:-$REPO/../preppy}
UUID=$(sed -n 's/^ *"uuid": *"\([^"]*\)".*/\1/p' "$REPO/metadata.json")
STAMP=$(date +%Y%m%d-%H%M%S)
OUT_DIR=$REPO/logs/integration-$STAMP

FAILED=0
ok()   { echo "OK:   $*"; }
fail() { echo "FAIL: $*"; FAILED=1; }
DEV_COPIED=0
finish() {
    if [ "$DEV_COPIED" -eq 1 ]; then remove_dev || fail "could not remove the preppyd copy"; fi
    [ "$FAILED" -eq 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
    exit "$FAILED"
}

[ -n "$UUID" ] || { echo "cannot read uuid from metadata.json"; FAILED=1; finish; }
[ -f "$PREPPY_REPO/go.mod" ] || { fail "PREPPY_REPO is not the preppy repository: $PREPPY_REPO"; finish; }

main_state() {
    ssh "$HOST" '
        echo "enabled-extensions=$(gsettings get org.gnome.shell enabled-extensions)"
        echo "disabled-extensions=$(gsettings get org.gnome.shell disabled-extensions)"
        echo "xdg-document-portal=$(systemctl --user is-active xdg-document-portal.service)"'
}
user_ext_exists() { ssh "$HOST" "test -e ~/.local/share/gnome-shell/extensions/$UUID"; }

# --- 0. preconditions (nothing is installed if they fail)
echo "== preconditions on $HOST${NESTED_IMAGE:+ (nested sessions in $NESTED_IMAGE)}"
VM_HOME=$(ssh "$HOST" 'echo "$HOME"') || { fail "ssh $HOST failed"; finish; }
if user_ext_exists; then
    fail "~/.local/share/gnome-shell/extensions/$UUID exists on $HOST before the run; nothing installed"
    finish
fi
ok "~/.local/share/gnome-shell/extensions/$UUID does not exist before the run"
BEFORE=$(main_state) || { fail "ssh $HOST failed"; finish; }
echo "$BEFORE"

# --- 1. build and copy preppyd
case $(ssh "$HOST" 'uname -m') in
    x86_64) GOARCH=amd64 ;;
    aarch64) GOARCH=arm64 ;;
    *) fail "unsupported VM architecture"; finish ;;
esac
BUILD=$(mktemp -d)
trap 'rm -rf "$BUILD"' EXIT
echo "== build preppyd -tags devtools ($PREPPY_REPO, linux/$GOARCH)"
(cd "$PREPPY_REPO" && CGO_ENABLED=0 GOOS=linux GOARCH=$GOARCH \
    go build -tags devtools -o "$BUILD/preppyd" ./cmd/preppyd) || { fail "go build"; finish; }
ok "built $(cd "$PREPPY_REPO" && git log -1 --format='%h' 2>/dev/null)$(cd "$PREPPY_REPO" &&
    [ -n "$(git status --porcelain -- . 2>/dev/null)" ] && echo ' (dirty)')"

DEV=$VM_HOME/preppy-nested/bin/preppyd-dev
echo "== copy preppyd to $HOST:$DEV"
CREATED_BIN=$(ssh "$HOST" '[ -d ~/preppy-nested/bin ] && echo 0 || echo 1')
remove_dev() {
    ssh "$HOST" "rm -f ~/preppy-nested/bin/preppyd-dev
        [ $CREATED_BIN = 1 ] && rmdir ~/preppy-nested/bin 2>/dev/null; true" && DEV_COPIED=0
}
DEV_COPIED=1
ssh "$HOST" 'mkdir -p ~/preppy-nested/bin && cat > ~/preppy-nested/bin/preppyd-dev &&
    chmod 0755 ~/preppy-nested/bin/preppyd-dev' <"$BUILD/preppyd" || { fail "copy preppyd"; finish; }
# --- 2. runs
mkdir -p "$OUT_DIR"
run() {  # run <name> <scenario> [EXT_SRC EXPECT_STATE]
    local name=$1 scenario=$2 ext=${3:-} expect=${4:-ACTIVE} rc
    echo "== run $name"
    SCENARIO=$scenario EXT_SRC=$ext EXPECT_STATE=$expect SHELL_ENV="PREPPY_DEV_DAEMON=$DEV" \
        PREPPY_VM=$HOST "$REPO/tools/nested-test.sh" 2>&1 | tee "$OUT_DIR/$name.out"
    rc=${PIPESTATUS[0]}
    if [ "$rc" -eq 0 ] && grep -qx 'RESULT: PASS' "$OUT_DIR/$name.out" &&
       ! grep -q '^integration FAIL' "$OUT_DIR/$name.out"; then
        ok "run $name"
    else
        fail "run $name (nested-test exit=$rc)"
    fi
}
run real tests/integration-real.sh
run ext-error tests/integration-ext-error.sh tests/ext-error ERROR
run out-of-date tests/integration-out-of-date.sh tests/ext-out-of-date OUT_OF_DATE

# --- 3. across runs
echo "== checks across runs"
RUNTIMES=$(cat "$OUT_DIR"/*.out | sed -n 's/^integration RUNTIME [^ ]* //p')
n=$(grep -c . <<<"$RUNTIMES"); n_uniq=$(sort -u <<<"$RUNTIMES" | grep -c .)
if [ "$n" -eq 3 ] && [ "$n_uniq" -eq 3 ]; then
    ok "separate XDG_RUNTIME_DIR in each run (inode birth: $(tr '\n' ';' <<<"$RUNTIMES"))"
else
    fail "XDG_RUNTIME_DIR per run: $n lines, $n_uniq distinct: $(tr '\n' ';' <<<"$RUNTIMES")"
fi
code() { sed -n "s/^integration CODE $1 //p" "$OUT_DIR"/*.out | head -1; }
CODE_A=$(code real-a); CODE_G=$(code out-of-date)
if [ -n "$CODE_A" ] && [ -n "$CODE_G" ] && [ "$CODE_A" != "$CODE_G" ]; then
    ok "out-of-date exit code $CODE_G differs from disabled (a) exit code $CODE_A (AC-109g)"
else
    fail "exit codes: a='$CODE_A', g='$CODE_G' (must both exist and differ)"
fi

# --- 4. cleanup and final state
echo "== cleanup and final checks"
remove_dev || fail "could not remove $DEV"
# A preppyd on the main session bus (e.g. the packaged preppyd.service) is not ours and is
# skipped; any other preppyd (the dev copy, or one activated on a nested bus) is a leftover.
LEFT=$(ssh "$HOST" '
    main_bus="DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$(id -u)/bus"
    for p in $(pgrep -x "preppyd|preppyd-dev"); do
        tr "\0" "\n" <"/proc/$p/environ" 2>/dev/null | grep -qxF "$main_bus" && continue
        ps -o pid=,args= -p "$p"
    done
    pgrep -af "[g]nome-shell --wayland|[d]bus-run-session"
    for d in data runtime; do [ -e ~/preppy-nested/$d ] && echo "~/preppy-nested/$d still exists"; done
    [ -e ~/preppy-nested/bin/preppyd-dev ] && echo "~/preppy-nested/bin/preppyd-dev still exists"
    true')
[ -z "$LEFT" ] && ok "no preppyd, nested shell or bus process; ~/preppy-nested/{data,runtime} deleted" \
               || { fail "leftovers on $HOST:"; echo "$LEFT"; }
if user_ext_exists; then
    fail "~/.local/share/gnome-shell/extensions/$UUID exists after the run"
else
    ok "~/.local/share/gnome-shell/extensions/$UUID does not exist after the run"
fi
AFTER=$(main_state)
echo "$AFTER"
[ "$BEFORE" = "$AFTER" ] && ok "main session gsettings and document portal unchanged" \
                         || { fail "main session state changed:"; diff <(echo "$BEFORE") <(echo "$AFTER"); }
echo "outputs: $OUT_DIR"
finish
