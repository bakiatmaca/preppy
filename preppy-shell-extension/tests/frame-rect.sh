#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Scenario for tools/nested-test.sh (T-037, AC-113): GetWindows' frame_rect is
# get_frame_rect() unchanged, on a monitor with scale != 1 when that can be set.
# Usage:
#   SHELL_ENV="PREPPY_DEV_DAEMON=/home/preppy-onw/preppy-nested/bin/preppyd-dev PREPPY_TEST_LOG_RECTS=1" \
#   SCENARIO=tests/frame-rect.sh tools/nested-test.sh
# Steps:
#   1. Nested bus: org.gnome.Mutter.DisplayConfig GetCurrentState, then ApplyMonitorsConfig
#      (method 1 = temporary) with a supported scale != 1 for the current mode
#      (data/dbus-interfaces/org.gnome.Mutter.DisplayConfig.xml, mutter 51.2).
#      Prints "MODE: scale=<s>" if GetCurrentState then shows it, otherwise
#      "MODE: fallback scale=1" (and the reason) after checking the scale really is 1.
#   2. tests/apps/windows.js opens windows on that monitor.
#   3. The dev-path copy calls GetWindows; the extension logs
#      "[Preppy] test rect id=<id> get_frame_rect=x,y,w,h" for the same call
#      (PREPPY_TEST_LOG_RECTS). Every record's frame_rect must equal its logged rect exactly.
set -uo pipefail
. "$(dirname "$0")/lib.sh"

N=2
FAILED=0
ok()   { echo "frame-rect OK:   $*"; }
fail() { echo "frame-rect FAIL: $*"; FAILED=1; }

spid=$(timeout 10 gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus \
    --method org.freedesktop.DBus.GetConnectionUnixProcessID org.gnome.Shell | sed -n 's/^(uint32 \([0-9]*\),)$/\1/p')
[ -n "$spid" ] || { echo "frame-rect FAIL: no pid for org.gnome.Shell"; exit 1; }
DEV=$(tr '\0' '\n' <"/proc/$spid/environ" | sed -n 's/^PREPPY_DEV_DAEMON=//p')
LOGRECTS=$(tr '\0' '\n' <"/proc/$spid/environ" | sed -n 's/^PREPPY_TEST_LOG_RECTS=//p')
[ -n "$DEV" ] && [ -n "$LOGRECTS" ] || {
    echo "frame-rect FAIL: shell needs PREPPY_DEV_DAEMON and PREPPY_TEST_LOG_RECTS (SHELL_ENV)"; exit 1; }

WAYLAND_DISPLAY=$(sed -n 's/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p' "$LOG" | head -1)
[ -n "$WAYLAND_DISPLAY" ] || { echo "frame-rect FAIL: no Wayland display name in shell log"; exit 1; }
export WAYLAND_DISPLAY GDK_BACKEND=wayland

W=$XDG_RUNTIME_DIR/frame-rect
mkdir -p "$W"
BIN=$(dirname "$DEV")
created_bin=0; [ -d "$BIN" ] || created_bin=1
APP=
cleanup() {
    [ -n "$APP" ] && kill "$APP" 2>/dev/null && wait "$APP" 2>/dev/null
    rm -rf "$W" "$DEV"
    [ "$created_bin" -eq 1 ] && rmdir "$BIN" 2>/dev/null
    true
}
trap cleanup EXIT

# --- 1. scale != 1 through DisplayConfig (helper written to the nested runtime dir)
cat >"$W/scale.js" <<'JS'
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import system from 'system';

const IFACE = 'org.gnome.Mutter.DisplayConfig';
const call = (method, args, type) => Gio.DBus.session.call_sync(IFACE, '/org/gnome/Mutter/DisplayConfig',
    IFACE, method, args, type ? new GLib.VariantType(type) : null, Gio.DBusCallFlags.NONE, 10000, null);
const state = () => {
    const [serial, monitors, logical, props] = call('GetCurrentState', null,
        '(ua((ssss)a(siiddada{sv})a{sv})a(iiduba(ssss)a{sv})a{sv})').recursiveUnpack();
    return {serial, monitors, logical, props};
};
const show = s => s.logical.map(([x, y, scale, , primary, mons]) =>
    `logical (${x},${y}) scale=${scale} primary=${primary} monitors=${mons.map(m => m[0]).join(',')}`).join('; ');

let reason;
try {
    const s = state();
    print(`before: ${show(s)} layout-mode=${s.props['layout-mode']}`);
    if (s.logical.length !== 1)
        throw new Error(`${s.logical.length} logical monitors, expected 1`);
    const [x, y, , transform, , mons] = s.logical[0];
    const connector = mons[0][0];
    const monitor = s.monitors.find(m => m[0][0] === connector);
    const mode = monitor?.[1].find(md => md[6]['is-current']);
    if (!mode)
        throw new Error(`no current mode for ${connector}`);
    const [modeId, w, h, , preferred, scales] = mode;
    print(`mode ${modeId} ${w}x${h} preferred=${preferred} supported=${scales.join(',')}`);
    const pick = scales.filter(sc => Math.abs(sc - 1) > 1e-6).sort((a, b) => a - b)[0];
    if (pick === undefined)
        throw new Error('no supported scale other than 1');
    call('ApplyMonitorsConfig', new GLib.Variant('(uua(iiduba(ssa{sv}))a{sv})',
        [s.serial, 1, [[x, y, pick, transform, true, [[connector, modeId, {}]]]], {}]), null);
    GLib.usleep(500000);
    const after = state();
    print(`after: ${show(after)}`);
    const got = after.logical[0]?.[2];
    if (Math.abs(got - pick) > 1e-6)
        throw new Error(`GetCurrentState shows scale ${got} after applying ${pick}`);
    print(`MODE: scale=${got}`);
} catch (e) {
    reason = e.message;
}
if (reason === undefined)
    system.exit(0);
// Fallback: the same check at scale 1; make sure the scale really is 1.
const s = state();
const scale = s.logical[0]?.[2];
print(`MODE: fallback scale=1`);
print(`fallback reason: ${reason}; current: ${show(s)}`);
system.exit(Math.abs(scale - 1) < 1e-6 ? 0 : 3);
JS
out=$(timeout 30 gjs -m "$W/scale.js" 2>&1); rc=$?
echo "$out"
[ "$rc" -eq 0 ] || fail "scale step exit $rc"
MODE=$(grep '^MODE: ' <<<"$out" | tail -1)
[ -n "$MODE" ] && ok "$MODE" || fail "no MODE line"

# --- 2. windows
make_caller "$DEV"
gjs -m "$TESTS_DIR/apps/windows.js" "$N" "$W/ready" >"$W/app.out" 2>&1 &
APP=$!
for i in $(seq 1 100); do [ -e "$W/ready" ] && break; kill -0 "$APP" 2>/dev/null || break; sleep 0.1; done
[ -e "$W/ready" ] || { fail "test app not ready"; cat "$W/app.out"; exit 1; }

# --- 3. GetWindows from the dev copy, compared with the logged get_frame_rect()
before=$(grep -c '\[Preppy\] test rect ' "$LOG")
out=$(timeout 15 "$DEV" -m "$CALLER_JS" org.gnome.Shell /org/gnome/Shell/Extensions/Preppy \
    org.gnome.Shell.Extensions.Preppy1.GetWindows); rc=$?
[ "$rc" -eq 0 ] && grep -q '"reply":' <<<"$out" && ok "GetWindows from dev copy" \
    || { fail "GetWindows: rc=$rc $out"; exit 1; }
sleep 0.3
reply=$(grep -o "'id': <'[0-9]*'>[^}]*'frame_rect': <([-0-9, ]*)>" <<<"$out" |
    sed "s/^'id': <'\([0-9]*\)'>.*'frame_rect': <(\([-0-9, ]*\))>$/\1 \2/; s/, /,/g" | sort)
logged=$(grep '\[Preppy\] test rect ' "$LOG" | tail -n +"$((before + 1))" |
    sed 's/.*test rect id=\([0-9]*\) get_frame_rect=\([-0-9,]*\)$/\1 \2/' | sort)
echo "reply  (id x,y,w,h):"; echo "$reply"
echo "logged (id x,y,w,h):"; echo "$logged"
n=$(grep -c . <<<"$reply")
[ "$n" -eq $((N + 1)) ] && ok "$n windows in reply" || fail "$n windows in reply, want $((N + 1))"
[ -n "$reply" ] && [ "$reply" = "$logged" ] && ok "frame_rect == get_frame_rect() for every window ($MODE)" \
    || { fail "frame_rect differs from logged get_frame_rect():"; diff <(echo "$logged") <(echo "$reply"); }

echo "--- app output"; cat "$W/app.out"
exit "$FAILED"
