#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# specs/record T-211: the recording end to end, in a nested headless GNOME Shell on the
# test VM: real extension, real preppyd, real ppsave, real applications (Text Editor,
# Files, Ptyxis). Isolation follows ../preppy-shell-extension/tools/nested-test.sh; the
# main session is never called.
#
# Usage (on the development machine): tools/vm-record-test.sh
# Env:   PREPPY_VM      ssh host (default: preppy-vm)
#        EXT_REPO       the extension directory (default: ../preppy-shell-extension)
#        APP_TIMEOUT    seconds to wait for each application window (default: 30)
#
# On the VM, under ~/preppy-nested (the extension repo's nested-test directory):
#   rec/bin       preppyd (-tags devtools: also --check-extension, used only to wait for
#                 windows), preppy, ppsave -> preppy
#   rec/config    XDG_CONFIG_HOME (the old recording place; nothing is written here)
#   rec/state     XDG_STATE_HOME: recording.json is written here, never to ~/.local/state
#   rec/docs, rec/docs2   the folders of the two Files windows (FR-218)
#   data/, runtime/   XDG_DATA_HOME and XDG_RUNTIME_DIR (0700) of the nested session
# All of them are deleted after the run (FUSE mounts unmounted first).
#
# Steps inside dbus-run-session (separate session bus), GSETTINGS_BACKEND=memory, --no-x11:
#   1. gnome-shell with PREPPY_DEV_DAEMON=rec/bin/preppyd; enable the extension (ACTIVE).
#   2. preppyd serves on the nested bus.
#   3. ppsave stop without a recording           -> exit 14 (NoRecording, AC-203)
#   4. ppsave start                              -> exit 0
#      ppsave start again                        -> exit 13 (RecordingActive, AC-202)
#   5. open Text Editor, Files (rec/docs), Files (rec/docs2), Ptyxis (--new-window -d /tmp),
#      one at a time
#   6. ppsave stop                               -> exit 0, no Files match warning;
#      recording.json checked: 4 windows in that order, schema 4, each Files window with its
#      own folder (FR-218: extension 1.2 gtk_window_object_path matched to
#      OpenWindowsWithLocations), a terminal with cwd /tmp (FR-217), the editor's
#      process context (FR-207). FR-217 is SKIPped (not passed) when Ptyxis starts no
#      shell: in the headless shell its terminal gets no size and never spawns one
#      (observed 2026-12-14); FR-217 is then verified in a real session.
#   7. ppsave start; ppsave stop (nothing new)    -> exit 15 (NothingRecorded, AC-214a),
#      recording.json byte for byte unchanged
#   8. ppsave start / preppy save start differ only by name: same output and exit code
#      (AC-216, after ppsave stop -> 15)
# Then: no leftover process or directory; main session state unchanged.
# Exit:  0 and "RESULT: PASS" only if every check passed.
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
REPO=$(cd "$(dirname "$0")/.." && pwd)
EXT_REPO=${EXT_REPO:-$REPO/../preppy-shell-extension}
APP_TIMEOUT=${APP_TIMEOUT:-30}
EXT_FILES=(metadata.json extension.js callerCheck.js placement.js placeWindow.js)
STAMP=$(date +%Y%m%d-%H%M%S)
LOCAL_LOG=$REPO/logs/vm-record-$STAMP.log

FAILED=0
ok()   { echo "OK:   $*"; }
fail() { echo "FAIL: $*"; FAILED=1; }

[[ $APP_TIMEOUT =~ ^[1-9][0-9]*$ ]] || { echo "APP_TIMEOUT must be a positive integer"; exit 1; }
UUID=$(sed -n 's/^ *"uuid": *"\([^"]*\)".*/\1/p' "$EXT_REPO/metadata.json" 2>/dev/null)
[ -n "$UUID" ] || { echo "cannot read uuid from $EXT_REPO/metadata.json"; exit 1; }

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
    echo "FAIL: main session xdg-document-portal is not active; isolation cannot be checked"; exit 1; }
if ssh "$HOST" 'test -e ~/preppy-nested/rec || test -e ~/preppy-nested/data || test -e ~/preppy-nested/runtime'; then
    echo "FAIL: ~/preppy-nested/{rec,data,runtime} exists on $HOST (another run?); nothing done"; exit 1
fi

# --- build -------------------------------------------------------------------------------
case $(ssh "$HOST" 'uname -m') in
    x86_64) GOARCH=amd64 ;; aarch64) GOARCH=arm64 ;;
    *) echo "unsupported VM architecture"; exit 1 ;;
esac
BUILD=$(mktemp -d) || exit 1
trap 'rm -rf "$BUILD"' EXIT
echo "== build (linux/$GOARCH)"
mkdir -p "$BUILD/bin" "$BUILD/ext"
(cd "$REPO" && CGO_ENABLED=0 GOOS=linux GOARCH=$GOARCH go build -tags devtools -o "$BUILD/bin/preppyd" ./cmd/preppyd &&
    CGO_ENABLED=0 GOOS=linux GOARCH=$GOARCH go build -o "$BUILD/bin/preppy" ./cmd/preppy) ||
    { echo "go build failed"; exit 1; }
ln -s preppy "$BUILD/bin/ppsave"
cp "${EXT_FILES[@]/#/$EXT_REPO/}" "$BUILD/ext/" || { echo "copy extension failed"; exit 1; }
ok "built $(git -C "$REPO" log -1 --format=%h)$([ -n "$(git -C "$REPO" status --porcelain)" ] && echo ' (dirty)'), extension $(git -C "$EXT_REPO" log -1 --format=%h)"

echo "== copy to $HOST:~/preppy-nested/rec"
tar -C "$BUILD" -cf - bin ext | ssh "$HOST" '
    set -e
    mkdir -p ~/preppy-nested/rec ~/preppy-nested/raw
    tar -C ~/preppy-nested/rec -xf -' || { echo "copy failed"; exit 1; }

# --- nested run ----------------------------------------------------------------------------
echo "== nested run"
ssh "$HOST" "bash -s -- $(printf '%q ' "$UUID" "$STAMP" "$APP_TIMEOUT")" <<'REMOTE'
set -u
UUID=$1 STAMP=$2 APP_TIMEOUT=$3
BASE=$HOME/preppy-nested
REC=$BASE/rec
export XDG_DATA_HOME=$BASE/data
export XDG_RUNTIME_DIR=$BASE/runtime
export XDG_CONFIG_HOME=$REC/config
export XDG_STATE_HOME=$REC/state
export GSETTINGS_BACKEND=memory
export XDG_CURRENT_DESKTOP=GNOME
unset DISPLAY WAYLAND_DISPLAY
export LOG=$BASE/raw/vm-record-$STAMP.log
export UUID APP_TIMEOUT REC
cleanup() {
    awk -v b="$BASE/" 'index($5, b) == 1 {print $5}' /proc/self/mountinfo | sort -r |
        while read -r m; do fusermount3 -u "$m" || fusermount3 -uz "$m"; done
    rm -rf "$XDG_DATA_HOME" "$XDG_RUNTIME_DIR" "$REC"
}
rm -rf "$XDG_DATA_HOME" "$XDG_RUNTIME_DIR"
mkdir -p "$XDG_DATA_HOME/gnome-shell/extensions/$UUID" "$XDG_CONFIG_HOME" "$XDG_STATE_HOME" "$REC/docs" "$REC/docs2"
mkdir -m 0700 "$XDG_RUNTIME_DIR"
cp "$REC"/ext/* "$XDG_DATA_HOME/gnome-shell/extensions/$UUID/"

PREPPY_NESTED=$STAMP dbus-run-session -- bash -c '
    ts()   { date +%H:%M:%S.%3N; }
    step() { echo "$(ts) [vm-record] $*" | tee -a "$LOG"; }
    rc=0
    check() {  # check <description> <condition...>
        local d=$1; shift
        if "$@"; then step "OK   $d"; else step "FAIL $d"; rc=1; fi
    }
    PIDS=()
    stop_all() {
        for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null; done
        for p in "${PIDS[@]}"; do wait "$p" 2>/dev/null; done
    }
    BIN=$REC/bin
    env PREPPY_DEV_DAEMON=$BIN/preppyd gnome-shell --wayland --no-x11 --headless \
        --virtual-monitor 1280x800 >>"$LOG" 2>&1 &
    SP=$!
    step "gnome-shell pid=$SP"
    gdbus wait --session --timeout 60 org.gnome.Shell || { step "FAIL no org.gnome.Shell"; kill -9 $SP; exit 1; }
    for i in $(seq 1 100); do timeout 3 gnome-extensions list 2>/dev/null | grep -qx "$UUID" && break; sleep 0.1; done
    timeout 5 gnome-extensions enable "$UUID"
    for i in $(seq 1 50); do
        s=$(timeout 3 gnome-extensions info "$UUID" 2>&1 | sed -n "s/^ *State: //p"); [ "$s" = ACTIVE ] && break; sleep 0.1
    done
    check "extension ACTIVE ($s)" [ "$s" = ACTIVE ]
    WAYLAND_DISPLAY=$(sed -n "s/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p" "$LOG" | head -1)
    export WAYLAND_DISPLAY GDK_BACKEND=wayland
    check "wayland display $WAYLAND_DISPLAY" [ -n "$WAYLAND_DISPLAY" ]

    "$BIN/preppyd" >>"$LOG" 2>&1 &
    PIDS+=($!)
    gdbus wait --session --timeout 10 io.github.bakiatmaca.Preppy
    check "preppyd on the nested bus" [ $? -eq 0 ]

    windows() { "$BIN/preppyd" --check-extension 2>/dev/null | sed -n "s/^windows: //p"; }
    wait_windows() {  # wait_windows <n>
        for i in $(seq 1 $((APP_TIMEOUT * 4))); do [ "$(windows)" -ge "$1" ] 2>/dev/null && return 0; sleep 0.25; done
        return 1
    }
    run() {  # run <expected exit> <cmd...>: output to the log
        local want=$1; shift
        "$@" >"$REC/out" 2>&1; local got=$?
        sed "s/^/    | /" "$REC/out" | tee -a "$LOG"
        check "$(basename "$1") ${*:2} -> exit $got (want $want)" [ "$got" -eq "$want" ]
    }

    run 14 "$BIN/ppsave" stop
    run 0  "$BIN/ppsave" start
    run 13 "$BIN/ppsave" start
    base=$(windows); step "windows at start: $base"

    gnome-text-editor >>"$LOG" 2>&1 & PIDS+=($!)
    check "Text Editor window" wait_windows $((base + 1))
    nautilus --new-window "$REC/docs" >>"$LOG" 2>&1 & PIDS+=($!)
    check "Files window" wait_windows $((base + 2))
    nautilus --new-window "$REC/docs2" >>"$LOG" 2>&1 & PIDS+=($!)
    check "second Files window" wait_windows $((base + 3))
    sleep 2  # Files reports its location (FR-218) only once the folder is loaded
    ptyxis --new-window -d /tmp >>"$LOG" 2>&1 & PIDS+=($!)
    check "Ptyxis window" wait_windows $((base + 4))
    # FR-217 needs the shell under Ptyxis: wait until a descendant has a tty, and log the
    # tree either way (diagnosis if it never comes).
    tree() {  # tree <pid> <indent>: pid, tty_nr (field 7), comm of each descendant
        local c
        for c in $(cat /proc/$1/task/*/children 2>/dev/null); do
            echo "$2$c tty_nr=$(cut -d")" -f2 /proc/$c/stat 2>/dev/null | cut -d" " -f6) $(cat /proc/$c/comm 2>/dev/null)"
            tree "$c" "$2  "
        done
    }
    PT=$(pgrep -n -x ptyxis)
    for i in $(seq 1 $((APP_TIMEOUT * 4))); do
        tree "$PT" "" | grep -qv "tty_nr=0 " && break; sleep 0.25
    done
    step "ptyxis $PT descendants:"; tree "$PT" "    " | tee -a "$LOG"
    HAS_SHELL=no; tree "$PT" "" | grep -qv "tty_nr=0 " && HAS_SHELL=yes

    run 0 "$BIN/ppsave" stop
    ! grep -q "could not be matched" "$REC/out"; check "FR-218 no Files match warning" [ $? -eq 0 ]
    F=$XDG_STATE_HOME/preppy/recording.json
    check "recording.json exists" [ -f "$F" ]
    echo "--- recording.json" | tee -a "$LOG"; cat "$F" >>"$LOG"
    python3 -I - "$F" "$REC/docs" "$REC/docs2" "$HAS_SHELL" <<"PY" 2>&1 | tee -a "$LOG"
import json, sys
f, docs, docs2, has_shell = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4] == "yes"
d = json.load(open(f))
fails = []
def check(desc, cond):
    print(("check OK   " if cond else "check FAIL ") + desc)
    if not cond: fails.append(desc)
w = d["windows"]
apps = [x["app_id"] for x in w]
check("schema_version 4", d["schema_version"] == 4)
check("4 windows in opening order: %s" % apps,
      apps == ["org.gnome.TextEditor.desktop", "org.gnome.Nautilus.desktop", "org.gnome.Nautilus.desktop",
               "org.gnome.Ptyxis.desktop"])
check("order 1..4 by stable_sequence", [x["order"] for x in w] == [1, 2, 3, 4] and
      [x["stable_sequence"] for x in w] == sorted(x["stable_sequence"] for x in w))
ed = next((x for x in w if x["app_id"] == "org.gnome.TextEditor.desktop"), {})
check("editor process argv: %s" % (ed.get("process") or {}).get("argv"),
      ((ed.get("process") or {}).get("argv") or [""])[0].endswith("gnome-text-editor"))
check("no exe, parents (P-02); host window: wm_class and container null (F-12, toolbox-apps FR-702)",
      "exe" not in (ed.get("process") or {}) and "parents" not in (ed.get("process") or {}) and
      ed.get("wm_class", "absent") is None and ed.get("container", "absent") is None)
check("F-07: monitor serials hashed: %s" % [m["serial"] for m in d["monitors"] or []],
      all(m["serial"] == "" or m["serial"].startswith("h1:") for m in d["monitors"] or []))
na = [x for x in w if x["app_id"] == "org.gnome.Nautilus.desktop"]
check("FR-218 Nautilus locations per window %s (ambiguous %s)" % ([x.get("locations") for x in na],
      [x.get("locations_ambiguous") for x in na]),
      [x.get("locations") for x in na] == [["file://" + docs], ["file://" + docs2]] and
      not any(x.get("locations_ambiguous") for x in na))
pt = next((x for x in w if x["app_id"] == "org.gnome.Ptyxis.desktop"), {})
terms = ((pt.get("process") or {}).get("terminals") or [])
if has_shell:
    check("FR-217 terminal cwd /tmp: %s" % [t.get("cwd") for t in terms], any(t.get("cwd") == "/tmp" for t in terms))
else:
    # Headless: Ptyxis gets no size and starts no shell (T-211, 2026-12-14). Not a pass:
    # FR-217 is verified in a real session instead. No shell -> nothing may be recorded.
    print("check SKIP FR-217 terminal cwd: Ptyxis started no shell (headless); verify in a real session")
    check("FR-217 no shell -> no terminal recorded: %s" % terms, terms == [])
check("monitors known: %s" % d["monitors"], bool(d["monitors"]))
lg = [m["logical"] for m in d["monitors"] or [] if m["logical"]]
check("AC-219 logical geometry: %s" % lg, len(lg) >= 1 and all(l["width"] > 0 and l["height"] > 0 and l["scale"] > 0 for l in lg) and sum(l["primary"] for l in lg) == 1)
sys.exit(1 if fails else 0)
PY
    check "recording.json content" [ "${PIPESTATUS[0]}" -eq 0 ]

    sum=$(sha256sum "$F")
    run 0  "$BIN/ppsave" start
    run 15 "$BIN/ppsave" stop
    check "recording.json unchanged after NothingRecorded" [ "$(sha256sum "$F")" = "$sum" ]

    "$BIN/ppsave" start >"$REC/a" 2>&1; a=$?
    "$BIN/ppsave" stop >>"$REC/a" 2>&1; a="$a $?"
    "$BIN/preppy" save start >"$REC/b" 2>&1; b=$?
    "$BIN/preppy" save stop >>"$REC/b" 2>&1; b="$b $?"
    check "AC-216 ppsave == preppy save (exit $a / $b)" cmp -s "$REC/a" "$REC/b"
    check "AC-216 exit codes equal" [ "$a" = "$b" ]

    stop_all
    timeout 5 gnome-extensions disable "$UUID"
    kill $SP 2>/dev/null
    for i in $(seq 1 20); do kill -0 $SP 2>/dev/null || break; sleep 0.25; done
    kill -9 $SP 2>/dev/null; wait $SP 2>/dev/null
    step "done rc=$rc"
    exit $rc
'
RC=$?
nested_procs() { grep -lzx "PREPPY_NESTED=$STAMP" /proc/[0-9]*/environ 2>/dev/null; }
for i in $(seq 1 60); do [ -z "$(nested_procs)" ] && break; sleep 0.25; done
for p in $(nested_procs); do p=${p#/proc/}; p=${p%/environ}; echo "killing leftover $p $(tr "\0" " " </proc/$p/cmdline)"; kill "$p"; done
sleep 1
cleanup
exit $RC
REMOTE
RUN_RC=$?

echo "== fetch log -> $LOCAL_LOG"
mkdir -p "$REPO/logs"
scp -q "$HOST:preppy-nested/raw/vm-record-$STAMP.log" "$LOCAL_LOG" || fail "could not fetch log"
grep -E "\[vm-record\] (OK|FAIL)|check (OK|FAIL)" "$LOCAL_LOG" 2>/dev/null

echo "== checks"
[ "$RUN_RC" -eq 0 ] && ok "nested run" || fail "nested run exit=$RUN_RC"
if errs=$(grep -E "JS ERROR|Extension $UUID.*(error|Error)" "$LOCAL_LOG" 2>/dev/null); then
    fail "errors in shell log:"; echo "$errs"
fi
LEFT=$(ssh "$HOST" "
    grep -lzx 'PREPPY_NESTED=$STAMP' /proc/[0-9]*/environ 2>/dev/null
    pgrep -af '[g]nome-shell --wayland|[d]bus-run-session|[p]reppy-nested/rec'
    awk -v b=\"\$HOME/preppy-nested/\" 'index(\$5, b) == 1 {print \"mount \" \$5}' /proc/self/mountinfo
    for d in rec data runtime; do [ -e ~/preppy-nested/\$d ] && echo \"~/preppy-nested/\$d still exists\"; done
    true")
[ -z "$LEFT" ] && ok "no leftover processes, mounts or directories on $HOST" \
               || { fail "leftovers on $HOST:"; echo "$LEFT"; }

echo "== main session after"
AFTER=$(main_state)
echo "$AFTER"
[ "$BEFORE" = "$AFTER" ] && ok "main session gsettings and document portal unchanged" \
                         || { fail "main session state changed:"; diff <(echo "$BEFORE") <(echo "$AFTER"); }
echo "log: $LOCAL_LOG"
[ "$FAILED" -eq 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
exit "$FAILED"
