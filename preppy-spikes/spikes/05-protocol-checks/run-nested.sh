#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
# Spike 05, part 1: protocol checks in a nested headless GNOME Shell on the test VM (K11).
# Run on the development machine: ./run-nested.sh
#
# Isolation is the one of preppy-shell-extension/tools/nested-test.sh:
#   dbus-run-session, GSETTINGS_BACKEND=memory, own XDG_DATA_HOME, own XDG_RUNTIME_DIR (0700),
#   --no-x11, FUSE unmount + delete afterwards, main-session gsettings/document-portal compared.
# Base dir on the VM: ~/spikes/05-protocol-checks (nested/ is deleted afterwards).
#
# Steps (nested bus):
#   N1 call the probe before enable      -> error name when the extension is not there
#   N2 ListNames before/after enable     -> the probe owns no bus name
#   N3 introspect the probe path
#   N4 WhoAmI from gdbus                 -> pid via bus, /proc/<pid>/exe, starttime, shell pid
#   N5 Version via Properties.Get        -> getter is called without an invocation
#   N6 Deny                              -> AccessDenied name as seen by the client
#   N7 WhoAmI from a gjs-console copy at the PREPPY_DEV_DAEMON path
#   N8 WhoAmI from a gjs-console copy that unlinks itself first -> " (deleted)"
#   N9 GetConnectionUnixProcessID(org.gnome.Shell) vs the probe's shell pid
#   N10 Rects with one Text Editor window (unscaled 1280x800 virtual monitor)
#   N11 disable, call again              -> error name after unexport
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
HERE=$(cd "$(dirname "$0")" && pwd)
UUID=preppy-probe@local
STAMP=$(date +%H%M%S)

FAILED=0
main_state() {
    ssh "$HOST" '
        echo "enabled-extensions=$(gsettings get org.gnome.shell enabled-extensions)"
        echo "disabled-extensions=$(gsettings get org.gnome.shell disabled-extensions)"
        echo "xdg-document-portal=$(systemctl --user is-active xdg-document-portal.service)"'
}

echo "== main session before"
BEFORE=$(main_state) || { echo "ssh $HOST failed"; exit 1; }
echo "$BEFORE"
grep -qx 'xdg-document-portal=active' <<<"$BEFORE" || { echo "main xdg-document-portal not active"; exit 1; }

echo "== copy"
tar -C "$HERE" -cf - "$UUID" caller.js | ssh "$HOST" '
    set -e
    B=~/spikes/05-protocol-checks
    mkdir -p $B/raw
    rm -rf $B/src && mkdir -p $B/src && tar -C $B/src -xf -' || { echo "copy failed"; exit 1; }

echo "== nested run"
ssh "$HOST" bash -s -- "$UUID" "$STAMP" <<'REMOTE'
set -u
UUID=$1 STAMP=$2
B=$HOME/spikes/05-protocol-checks
N=$B/nested
export XDG_DATA_HOME=$N/data
export XDG_RUNTIME_DIR=$N/runtime
export GSETTINGS_BACKEND=memory
export XDG_CURRENT_DESKTOP=GNOME
export GDK_BACKEND=wayland
unset DISPLAY WAYLAND_DISPLAY
export LOG=$B/raw/nested-$STAMP.shell.log STEPS=$B/raw/nested-$STAMP.steps.log
export UUID B N
cleanup() {
    awk -v b="$N/" 'index($5, b) == 1 {print $5}' /proc/self/mountinfo | sort -r |
        while read -r m; do fusermount3 -u "$m" || fusermount3 -uz "$m"; done
    rm -rf "$N"
}
cleanup
mkdir -p "$XDG_DATA_HOME/gnome-shell/extensions" "$N/bin"
mkdir -m 0700 "$XDG_RUNTIME_DIR"
cp -r "$B/src/$UUID" "$XDG_DATA_HOME/gnome-shell/extensions/"
cp /usr/bin/gjs-console "$N/bin/preppyd-dev"
cp /usr/bin/gjs-console "$N/bin/preppyd-del"

PREPPY_NESTED=$STAMP dbus-run-session -- bash -c '
    ts()   { date +%H:%M:%S.%3N; }
    step() { echo "$(ts) $*" | tee -a "$STEPS"; }
    run()  { step "\$ $*"; timeout 10 "$@" 2>&1 | tee -a "$STEPS"; }
    P=/org/gnome/Shell/Extensions/PreppyProbe
    I=org.gnome.Shell.Extensions.PreppyProbe1
    names() { gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus \
                --method org.freedesktop.DBus.ListNames | tr -d "()[]," | tr " " "\n" | grep -v "^'"'"':" | sort; }

    PREPPY_DEV_DAEMON=$N/bin/preppyd-dev gnome-shell --wayland --no-x11 --headless \
        --virtual-monitor 1280x800 >>"$LOG" 2>&1 &
    SP=$!
    step "start gnome-shell pid=$SP (PREPPY_DEV_DAEMON=$N/bin/preppyd-dev only in its env)"
    gdbus wait --session --timeout 60 org.gnome.Shell || { step "no org.gnome.Shell"; kill -9 $SP; exit 1; }
    for i in $(seq 1 100); do timeout 3 gnome-extensions list 2>/dev/null | grep -qx "$UUID" && break; sleep 0.1; done
    export WAYLAND_DISPLAY=$(sed -n "s/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p" "$LOG" | head -1)
    step "shell ready wayland=$WAYLAND_DISPLAY"

    step "N1 before enable"
    run gdbus call --session --dest org.gnome.Shell --object-path $P --method $I.WhoAmI
    run gdbus call --session --dest org.gnome.Shell --object-path /org/gnome/Shell --method $I.WhoAmI
    names >"$N/names-before"

    step "enable"; run gnome-extensions enable "$UUID"; sleep 1
    run gnome-extensions info "$UUID"
    names >"$N/names-after"
    step "N2 ListNames diff (before -> after enable)"
    diff "$N/names-before" "$N/names-after" | tee -a "$STEPS"; step "diff rc=${PIPESTATUS[0]}"

    step "N3 introspect"
    run gdbus introspect --session --dest org.gnome.Shell --object-path $P
    step "N4 WhoAmI from gdbus"
    run gdbus call --session --dest org.gnome.Shell --object-path $P --method $I.WhoAmI
    step "N5 Version"
    run gdbus call --session --dest org.gnome.Shell --object-path $P \
        --method org.freedesktop.DBus.Properties.Get $I Version
    step "N6 Deny"
    run gdbus call --session --dest org.gnome.Shell --object-path $P --method $I.Deny
    step "N7 caller at PREPPY_DEV_DAEMON path"
    run "$N/bin/preppyd-dev" -m "$B/src/caller.js"
    step "N8 caller that unlinks its own exe"
    run "$N/bin/preppyd-del" -m "$B/src/caller.js" --unlink-self
    step "N9 org.gnome.Shell owner pid (bus) and shell process"
    run gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus \
        --method org.freedesktop.DBus.GetConnectionUnixProcessID org.gnome.Shell
    step "shell pid from \$!: $SP; /proc/$SP/stat starttime: $(awk "{print \$22}" /proc/$SP/stat)"

    step "N10 Rects with one Text Editor window"
    setsid gnome-text-editor >"$N/app.out" 2>&1 </dev/null &
    APP=$!; sleep 4
    run gdbus call --session --dest org.gnome.Shell --object-path $P --method $I.Rects
    kill $APP 2>/dev/null

    step "N11 disable, call again"
    run gnome-extensions disable "$UUID"; sleep 1
    run gdbus call --session --dest org.gnome.Shell --object-path $P --method $I.WhoAmI

    kill $SP 2>/dev/null
    for i in $(seq 1 20); do kill -0 $SP 2>/dev/null || break; sleep 0.25; done
    kill -9 $SP 2>/dev/null
    wait $SP; step "shell exit=$?"
'
RC=$?
nested_procs() { grep -lzx "PREPPY_NESTED=$STAMP" /proc/[0-9]*/environ 2>/dev/null; }
for i in $(seq 1 40); do [ -z "$(nested_procs)" ] && break; sleep 0.25; done
[ -z "$(nested_procs)" ] || echo "nested processes still running: $(nested_procs | tr '\n' ' ')"
cleanup
exit $RC
REMOTE
RUN_RC=$?

echo "== fetch raw"
mkdir -p "$HERE/raw"
scp -q "$HOST:spikes/05-protocol-checks/raw/nested-$STAMP.*" "$HERE/raw/" || FAILED=1

echo "== leftovers"
LEFT=$(ssh "$HOST" '
    pgrep -af "[g]nome-shell --wayland|[d]bus-run-session|[p]reppyd-"
    awk -v b="$HOME/spikes/05-protocol-checks/" '"'"'index($5, b) == 1 {print "mount " $5}'"'"' /proc/self/mountinfo
    [ -e ~/spikes/05-protocol-checks/nested ] && echo "nested/ still exists"
    true')
[ -z "$LEFT" ] && echo "OK: no leftovers" || { echo "LEFTOVERS:"; echo "$LEFT"; FAILED=1; }

echo "== main session after"
AFTER=$(main_state); echo "$AFTER"
[ "$BEFORE" = "$AFTER" ] && echo "OK: main session unchanged" || { echo "MAIN SESSION CHANGED"; FAILED=1; }
echo "nested rc=$RUN_RC failed=$FAILED stamp=$STAMP"
