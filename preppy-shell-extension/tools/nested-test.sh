#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Load the extension into a nested headless GNOME Shell on the test VM
# (design.md K11), enable and disable it, fetch the log, and check the result.
# Adapted from preppy-spikes 03a-ext-loop/nested.sh and 04-snapshot-model/run.sh.
#
# Usage (on the development machine, not on the VM): tools/nested-test.sh
# Env:   PREPPY_VM   ssh host (default: preppy-vm)
#        HOLD        seconds between enable and disable (default: 2)
#        SCENARIO    optional script under tests/ (e.g. tests/smoke.sh). It runs after enable,
#                    only while the extension is ACTIVE, inside the nested dbus-run-session
#                    (so the session bus is the nested one), with cwd ~/preppy-nested/src and
#                    UUID set. Its output goes to the log; a non-zero exit fails the run.
#        SCENARIO_TIMEOUT  seconds before the scenario is killed (default: 120)
#        VIRTUAL_MONITORS  space-separated WxH sizes, one --virtual-monitor each, in order
#                    (default: "1280x800"). E.g. "1280x800 1280x800" for two monitors
#                    (restore T-302, AC-306b).
#        SHELL_ENV   optional "K=V K2=V2 ..." given only to the nested gnome-shell process
#                    (not to the scenario). Values may be empty; whitespace and shell
#                    metacharacters are not allowed.
#        EXT_SRC     optional directory under tests/ (e.g. tests/ext-error) whose files are
#                    installed instead of the repo's EXT_FILES. Its metadata.json must have
#                    the repo's uuid. Used for test variants of the extension (T-041).
#        EXPECT_STATE  extension state expected after enable (default: ACTIVE). The scenario
#                    runs only in this state. When it is not ACTIVE (e.g. ERROR, OUT_OF_DATE)
#                    disable leaves the state unchanged (gnome-shell 51 extensionSystem.js
#                    _callExtensionDisableWithRebase returns unless ACTIVE), so the same
#                    state is expected after disable, the "[<name>] enable/disable" log
#                    lines are not required, and with ERROR the log lines that carry
#                    PREPPY-TEST-ERROR (the variant's own error) are not counted as errors.
#        NESTED_IMAGE  optional podman image on the VM (e.g. localhost/preppy-gnome50:44, built
#                    by tools/build-gnome50-image.sh) in which the nested session runs instead
#                    of the VM's own gnome-shell (specs/gnome50-support FR-1306). Unset: the
#                    VM's gnome-shell, as before. See "NESTED_IMAGE" below.
# Exit:  0 if every check passed, 1 otherwise.
#
# The extension files (EXT_FILES) go to ~/preppy-nested/src/<uuid>, the tests/ directory
# to ~/preppy-nested/src/tests.
#
# Isolation on the VM (main session is not touched):
#   dbus-run-session          separate session bus, no clash with the main org.gnome.Shell
#   GSETTINGS_BACKEND=memory  enable/disable does not write the main session's dconf
#   XDG_DATA_HOME             extension and shell state live under ~/preppy-nested/data
#   XDG_RUNTIME_DIR           ~/preppy-nested/runtime (0700). With the shared /run/user/<uid>
#                             the nested bus's xdg-document-portal collided with the main
#                             one on <runtime>/doc and the main one exited 21 (Spike 04, K11)
#   --no-x11                  an X11-enabled nested shell hangs on this VM (Spike 03b)
# data/ and runtime/ are deleted after the run (FUSE mounts under them are unmounted first).
# The main session's xdg-document-portal must be active before the run and is compared
# afterwards; the script never restarts it.
#
# NESTED_IMAGE (test VM only; user decision of 2027-01-01, specs/gnome50-support): the remote
# part runs in `podman run --rm` with
#   --userns=keep-id            the VM user's uid, so the caller checks, logind and the file
#                               owners are the same as without an image
#   --tmpfs $HOME, -v $HOME/preppy-nested   the same paths as on the VM (PREPPY_DEV_DAEMON,
#                               caller copies, logs); nothing else of the VM's home is visible
#   -v /run/dbus/system_bus_socket          gnome-shell needs logind at start-up
#                               (misc/loginManager.js) and a container has no system bus
#   --security-opt label=disable            SELinux denies a container the VM's system bus
# Risk: SELinux confinement is off for this container, and the VM's system bus is reachable
# with the VM user's rights: the same rights as a nested shell started on the VM without an
# image, not more. Use it only on the test VM, never on a desktop in daily use.
# The leftover and main-session checks still run on the VM itself (they see the container's
# processes and mounts). Shell and preppyd run in the same container, so they share a mount
# namespace (docs/protocol.md §2.2 step 6).
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
HOLD=${HOLD:-2}
REPO=$(cd "$(dirname "$0")/.." && pwd)
SCENARIO=${SCENARIO:-}
SCENARIO_TIMEOUT=${SCENARIO_TIMEOUT:-120}
SHELL_ENV=${SHELL_ENV:-}
EXT_SRC=${EXT_SRC:-}
EXPECT_STATE=${EXPECT_STATE:-ACTIVE}
VIRTUAL_MONITORS=${VIRTUAL_MONITORS:-1280x800}
NESTED_IMAGE=${NESTED_IMAGE:-}
# Files and directories of the installed extension (relative to the repo); add new modules here.
EXT_FILES=(metadata.json extension.js callerCheck.js placement.js placeWindow.js)
UUID=$(sed -n 's/^ *"uuid": *"\([^"]*\)".*/\1/p' "$REPO/metadata.json")
NAME=$(sed -n 's/^ *"name": *"\([^"]*\)".*/\1/p' "$REPO/metadata.json")
STAMP=$(date +%Y%m%d-%H%M%S)
LOCAL_LOG=$REPO/logs/nested-$STAMP.log

FAILED=0
ok()   { echo "OK:   $*"; }
fail() { echo "FAIL: $*"; FAILED=1; }

[ -n "$UUID" ] && [ -n "$NAME" ] || { echo "cannot read uuid/name from metadata.json"; exit 1; }

if [ -n "$SCENARIO" ]; then
    case $SCENARIO in
        tests/*) ;;
        *) echo "SCENARIO must be a path under tests/: $SCENARIO"; exit 1 ;;
    esac
    case /$SCENARIO/ in */../*|*/./*) echo "SCENARIO must not contain . or ..: $SCENARIO"; exit 1 ;; esac
    [ -f "$REPO/$SCENARIO" ] || { echo "SCENARIO not found: $REPO/$SCENARIO"; exit 1; }
fi
if [ -n "$EXT_SRC" ]; then
    EXT_SRC=${EXT_SRC%/}
    case $EXT_SRC in
        tests/*) ;;
        *) echo "EXT_SRC must be a directory under tests/: $EXT_SRC"; exit 1 ;;
    esac
    case /$EXT_SRC/ in */../*|*/./*) echo "EXT_SRC must not contain . or ..: $EXT_SRC"; exit 1 ;; esac
    [ -f "$REPO/$EXT_SRC/metadata.json" ] || { echo "EXT_SRC has no metadata.json: $REPO/$EXT_SRC"; exit 1; }
    src_uuid=$(sed -n 's/^ *"uuid": *"\([^"]*\)".*/\1/p' "$REPO/$EXT_SRC/metadata.json")
    [ "$src_uuid" = "$UUID" ] || { echo "EXT_SRC uuid '$src_uuid' is not $UUID"; exit 1; }
fi
[[ $EXPECT_STATE =~ ^[A-Z_]+$ ]] || { echo "EXPECT_STATE must be a state name (e.g. ACTIVE)"; exit 1; }
[[ $SCENARIO_TIMEOUT =~ ^[1-9][0-9]*$ ]] || { echo "SCENARIO_TIMEOUT must be a positive integer"; exit 1; }
[[ $VIRTUAL_MONITORS =~ ^[1-9][0-9]*x[1-9][0-9]*( [1-9][0-9]*x[1-9][0-9]*)*$ ]] \
    || { echo "VIRTUAL_MONITORS must be WxH sizes separated by single spaces: '$VIRTUAL_MONITORS'"; exit 1; }
[ -z "$NESTED_IMAGE" ] || [[ $NESTED_IMAGE =~ ^[a-z0-9][a-z0-9./:_-]*$ ]] \
    || { echo "NESTED_IMAGE must be an image name ([a-z0-9./:_-]): '$NESTED_IMAGE'"; exit 1; }
read -ra SHELL_ENV_ITEMS <<<"$SHELL_ENV"
for kv in "${SHELL_ENV_ITEMS[@]}"; do
    [[ $kv =~ ^[A-Za-z_][A-Za-z0-9_]*=[A-Za-z0-9_./:,@%+=-]*$ ]] \
        || { echo "invalid SHELL_ENV item: $kv"; exit 1; }
done

# Main-session state that must not change: gsettings keys and the document portal.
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

if [ -n "$EXT_SRC" ]; then
    echo "== copy $UUID ($EXT_SRC) to $HOST:~/preppy-nested/src"
    ext_tar() { tar -C "$REPO/$EXT_SRC" -cf - .; }
else
    echo "== copy $UUID to $HOST:~/preppy-nested/src"
    ext_tar() { tar -C "$REPO" -cf - "${EXT_FILES[@]}"; }
fi
ext_tar | ssh "$HOST" "
    set -e
    rm -rf ~/preppy-nested/src/$UUID
    mkdir -p ~/preppy-nested/src/$UUID ~/preppy-nested/raw
    tar -C ~/preppy-nested/src/$UUID -xf -" || { echo "copy failed"; exit 1; }
echo "== copy tests/ to $HOST:~/preppy-nested/src/tests"
if [ -d "$REPO/tests" ]; then
    tar -C "$REPO" -cf - tests | ssh "$HOST" "
        set -e
        rm -rf ~/preppy-nested/src/tests
        tar -C ~/preppy-nested/src -xf -" || { echo "copy failed"; exit 1; }
else
    ssh "$HOST" 'rm -rf ~/preppy-nested/src/tests' || { echo "ssh $HOST failed"; exit 1; }
fi

echo "== nested run${NESTED_IMAGE:+ in $NESTED_IMAGE}"
# ssh joins its arguments into one remote command line: quote each one.
REMOTE_ARGS=$(printf ' %q' "$UUID" "$STAMP" "$HOLD" "$SCENARIO" "$SCENARIO_TIMEOUT" "$EXPECT_STATE" \
    "$VIRTUAL_MONITORS" "${SHELL_ENV_ITEMS[@]}")
REMOTE_CMD="bash -s --$REMOTE_ARGS"
if [ -n "$NESTED_IMAGE" ]; then  # see "NESTED_IMAGE" at the top; \$HOME expands on the VM
    REMOTE_CMD="podman run --rm -i --userns=keep-id --security-opt label=disable \
--tmpfs \$HOME -e HOME=\$HOME -v \$HOME/preppy-nested:\$HOME/preppy-nested \
-v /run/dbus/system_bus_socket:/run/dbus/system_bus_socket $NESTED_IMAGE $REMOTE_CMD"
fi
ssh "$HOST" "$REMOTE_CMD" <<'REMOTE'
set -u
UUID=$1 STAMP=$2 HOLD=$3 SCENARIO=$4 SCENARIO_TIMEOUT=$5 EXPECT_STATE=$6 VIRTUAL_MONITORS=$7
shift 7   # the rest: SHELL_ENV items for the nested gnome-shell only
BASE=$HOME/preppy-nested
export XDG_DATA_HOME=$BASE/data
export XDG_RUNTIME_DIR=$BASE/runtime
export GSETTINGS_BACKEND=memory
export XDG_CURRENT_DESKTOP=GNOME
unset DISPLAY WAYLAND_DISPLAY
export LOG=$BASE/raw/nested-$STAMP.log
export UUID HOLD SCENARIO SCENARIO_TIMEOUT EXPECT_STATE VIRTUAL_MONITORS
cleanup() {  # unmount FUSE mounts (e.g. the nested document portal) before deleting
    awk -v b="$BASE/" 'index($5, b) == 1 {print $5}' /proc/self/mountinfo | sort -r |
        while read -r m; do fusermount3 -u "$m" || fusermount3 -uz "$m"; done
    rm -rf "$XDG_DATA_HOME" "$XDG_RUNTIME_DIR"
}
cleanup
mkdir -p "$XDG_DATA_HOME/gnome-shell/extensions"
mkdir -m 0700 "$XDG_RUNTIME_DIR"
cp -r "$BASE/src/$UUID" "$XDG_DATA_HOME/gnome-shell/extensions/"

# SHELL_ENV items are positional parameters of the inner bash (not exported), so only the
# env(1) call that starts gnome-shell sees them.
PREPPY_NESTED=$STAMP dbus-run-session -- bash -c '
    ts()    { date +%H:%M:%S.%3N; }
    step()  { echo "$(ts) [nested-test] $*" | tee -a "$LOG"; }
    # gnome-extensions prints "OUT OF DATE": spaces become "_" (OUT_OF_DATE, as EXPECT_STATE)
    state() { timeout 3 gnome-extensions info "$UUID" 2>&1 | sed -n "s/^ *State: //p" | tr " " _; }
    rc=0
    vm=(); for m in $VIRTUAL_MONITORS; do vm+=(--virtual-monitor "$m"); done
    env "$@" gnome-shell --wayland --no-x11 --headless "${vm[@]}" >>"$LOG" 2>&1 &
    SP=$!
    step "start gnome-shell pid=$SP monitors: $VIRTUAL_MONITORS${1:+ env: $*}"
    if ! gdbus wait --session --timeout 60 org.gnome.Shell; then
        step "org.gnome.Shell did not appear"; kill -9 $SP; wait $SP; exit 1
    fi
    # org.gnome.Shell appears before extensions are loaded: wait for ours to be listed
    for i in $(seq 1 100); do timeout 3 gnome-extensions list 2>/dev/null | grep -qx "$UUID" && break; sleep 0.1; done
    step "shell ready, state=$(state)"
    step "enable";  timeout 5 gnome-extensions enable "$UUID" 2>&1 | tee -a "$LOG"
    sleep "$HOLD"
    s=$(state); step "state after enable=$s (expected $EXPECT_STATE)"; [ "$s" = "$EXPECT_STATE" ] || rc=1
    if [ -n "$SCENARIO" ]; then
        if [ "$s" = "$EXPECT_STATE" ]; then
            step "scenario $SCENARIO start"
            (cd "$HOME/preppy-nested/src" &&
                timeout "$SCENARIO_TIMEOUT" bash "$SCENARIO") 2>&1 | tee -a "$LOG"
            src=${PIPESTATUS[0]}
            step "scenario $SCENARIO exit=$src"
            [ "$src" -eq 0 ] || rc=1
        else
            step "scenario $SCENARIO skipped: extension not $EXPECT_STATE"; rc=1
        fi
    fi
    step "disable"; timeout 5 gnome-extensions disable "$UUID" 2>&1 | tee -a "$LOG"
    sleep 1
    want=INACTIVE; [ "$EXPECT_STATE" = ACTIVE ] || want=$EXPECT_STATE
    s=$(state); step "state after disable=$s (expected $want)"; [ "$s" = "$want" ] || rc=1
    kill $SP 2>/dev/null
    for i in $(seq 1 20); do kill -0 $SP 2>/dev/null || break; sleep 0.25; done
    kill -9 $SP 2>/dev/null
    wait $SP; step "shell exit=$?"
    exit $rc
' nested-test "$@"
RC=$?
# Services activated on the nested bus (portals, gvfs) exit after the bus closes; wait for
# them so their FUSE mounts are released before cleanup.
nested_procs() { grep -lzx "PREPPY_NESTED=$STAMP" /proc/[0-9]*/environ 2>/dev/null; }
for i in $(seq 1 40); do [ -z "$(nested_procs)" ] && break; sleep 0.25; done
[ -z "$(nested_procs)" ] || echo "nested processes still running: $(nested_procs | tr '\n' ' ')"
cleanup
exit $RC
REMOTE
RUN_RC=$?

echo "== fetch log -> $LOCAL_LOG"
mkdir -p "$REPO/logs"
scp -q "$HOST:preppy-nested/raw/nested-$STAMP.log" "$LOCAL_LOG" || fail "could not fetch log"

echo "== checks"
if [ "$EXPECT_STATE" = ACTIVE ]; then run_desc="enable -> ACTIVE, disable -> INACTIVE"
else run_desc="enable -> $EXPECT_STATE, disable -> $EXPECT_STATE"; fi
[ "$RUN_RC" -eq 0 ] && ok "nested run ($run_desc)" \
                    || fail "nested run exit=$RUN_RC"
if [ -n "$SCENARIO" ]; then
    line=$(grep -F "[nested-test] scenario $SCENARIO exit=" "$LOCAL_LOG" 2>/dev/null | tail -1)
    [ "${line##*exit=}" = 0 ] && ok "scenario $SCENARIO exit=0" \
        || fail "scenario $SCENARIO: ${line:-no exit line in log (skipped?)}"
fi
if [ "$EXPECT_STATE" = ACTIVE ]; then
    for phase in enable disable; do
        line=$(grep -F "[$NAME] $phase" "$LOCAL_LOG" 2>/dev/null | head -1)
        [ -n "$line" ] && ok "log: $line" || fail "log has no '[$NAME] $phase' line"
    done
fi
expected_err='^$'; [ "$EXPECT_STATE" = ERROR ] && expected_err='PREPPY-TEST-ERROR'
if errs=$(grep -E "JS ERROR|Extension $UUID.*(error|Error)" "$LOCAL_LOG" 2>/dev/null |
          grep -vE "$expected_err"); then
    fail "errors in log:"; echo "$errs"
fi

# Leftovers: nested shell / bus processes, any process with our XDG_DATA_HOME,
# mounts or data/runtime dirs under ~/preppy-nested.
# ([g] keeps pgrep from matching this ssh command's own bash.)
LEFT=$(ssh "$HOST" '
    pgrep -af "[g]nome-shell --wayland|[d]bus-run-session"
    for p in /proc/[0-9]*; do
        grep -qz "^XDG_DATA_HOME=$HOME/preppy-nested/data$" "$p/environ" 2>/dev/null \
            && echo "${p#/proc/} $(tr "\0" " " <"$p/cmdline")"
    done
    awk -v b="$HOME/preppy-nested/" '"'"'index($5, b) == 1 {print "mount " $5}'"'"' /proc/self/mountinfo
    for d in data runtime; do [ -e ~/preppy-nested/$d ] && echo "~/preppy-nested/$d still exists"; done
    true')
[ -z "$LEFT" ] && ok "no leftover processes or data on $HOST" \
               || { fail "leftovers on $HOST:"; echo "$LEFT"; }

echo "== main session after"
AFTER=$(main_state)
echo "$AFTER"
[ "$BEFORE" = "$AFTER" ] && ok "main session gsettings and document portal unchanged" \
                         || { fail "main session state changed:"; diff <(echo "$BEFORE") <(echo "$AFTER"); }

echo "log: $LOCAL_LOG"
[ "$FAILED" -eq 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
exit "$FAILED"
