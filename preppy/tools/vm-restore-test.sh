#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# specs/restore T-312: the restore end to end, in a nested headless GNOME Shell with two
# virtual monitors on the test VM: the extension 1.2 (PlaceWindow, gtk_window_object_path), the real preppyd,
# preppy, ppsave and pprestore, real applications (Text Editor, Files, Papers, Loupe). Isolation follows
# tools/vm-record-test.sh; the main session is never called.
#
# Usage (on the development machine): tools/vm-restore-test.sh
# Env:   PREPPY_VM      ssh host (default: preppy-vm)
#        EXT_REPO       the extension directory (default: ../preppy-shell-extension)
#        APP_TIMEOUT    seconds to wait for application windows (default: 30)
#
# On the VM, under ~/preppy-nested (the extension repo's nested-test directory):
#   rst/bin       preppyd (-tags devtools: --dump-windows reads GetWindows for the checks),
#                 preppy, ppsave -> preppy, pprestore -> preppy
#   rst/config    XDG_CONFIG_HOME; rst/state: XDG_STATE_HOME (recording.json, and the
#                 applications' state); rst/cache: XDG_CACHE_HOME of the applications
#   rst/docs      the folder Files shows
#   rst/odocs     the documents of step 9
#   rst/fdocs     the folders a, b, c, d of the Files windows of step 10
#   data/, runtime/   XDG_DATA_HOME (extension, test .desktop files) and XDG_RUNTIME_DIR
# All of them are deleted after the run.
#
# Steps inside dbus-run-session (separate session bus), GSETTINGS_BACKEND=memory, --no-x11,
# two --virtual-monitor 1280x800. The nested bus' activation environment gets
# WAYLAND_DISPLAY (gnome-session does this in a real session); nothing goes to systemd:
# the launcher's StartTransientUnit fails on the nested bus and is only a warning.
#   1. AC-301, AC-309  no recording.json: pprestore and preppy restore -> 17, same output
#   2. ppsave start; Text Editor, Files (rst/docs); ppsave stop -> the base recording.
#      The scenario recordings below are made from it (python): the recorded windows with
#      the monitor, rect, workspace, focus and stacking each check needs.
#   3. AC-302, AC-303, AC-309  --dry-run: a window without .desktop is "will be skipped"; a window
#      on HDMI-1 (not connected) is planned to the primary monitor, with a warning
#   4. AC-304 ("n"), AC-304b (EOF; pprestore == preppy restore): "Cancelled", 0
#   5. AC-304c  the plan is shown; ppsave start/stop changes recording.json; then "y" -> 19
#   6. Text Editor on the second monitor at +(50, 60); an app whose Exec= binary is missing;
#      a test app started with Exec= (gjs) on workspace 0; Files on the primary monitor,
#      workspace 1, focused and on top (activating it switches to workspace 1).
#      pprestore --yes in the background; meanwhile pprestore --dry-run -> 20 (AC-308b).
#      Then AC-305 (order), AC-306 (workspace, rect, state), AC-306b, AC-306c, AC-307.
#   7. AC-310, AC-311  Files already open; recording: Files, Text Editor x2 -> Files not
#      started and not moved; record 3 uses the new-window action (FR-302); the first new
#      editor window gets record 2, the second record 3
#   8. AC-308  extension disabled -> Text Editor started; ExtensionMissing, "not placed"
#   9. specs/open-documents T-508, in rst/odocs (a.pdf, b.pdf, c.png): a recording with
#      Papers (Exec=papers %U; argv a.pdf relative to the recorded cwd and b.pdf absolute),
#      Loupe (DBusActivatable; argv c.png) and a second Papers window without documents.
#      --dry-run: documents listed, %U as file:// URIs, Loupe with Open, the second Papers
#      window with new-window (AC-501, AC-502e, AC-504). b.pdf deleted: warning (AC-503);
#      pprestore --yes: the Papers process gets only a.pdf as a URI (AC-502, AC-503), Loupe
#      opens through Open (AC-502d). Steps 1-8 unchanged are AC-505.
#  10. restore FR-302a: AC-302b --dry-run with two Files windows without a location (match
#      ambiguous): the normal method and the warning on each. AC-302a: three Files windows
#      [a], [b, c], [d] (b with a second tab) -> pprestore --yes: three new Files windows,
#      OpenWindowsWithLocations has exactly these three lists, each window placed.
#   No step may start an application unless it says so (checked after each one).
#   AC-305b (20 s timeout) is covered by the daemon tests only; maximize and fullscreen
#   are verified in a real session (T-313).
# Then: no leftover process or directory; main session state unchanged.
# Exit:  0 and "RESULT: PASS" only if every check passed.
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
REPO=$(cd "$(dirname "$0")/.." && pwd)
EXT_REPO=${EXT_REPO:-$REPO/../preppy-shell-extension}
APP_TIMEOUT=${APP_TIMEOUT:-30}
EXT_FILES=(metadata.json extension.js callerCheck.js placement.js placeWindow.js)
STAMP=$(date +%Y%m%d-%H%M%S)
LOCAL_LOG=$REPO/logs/vm-restore-$STAMP.log

FAILED=0
ok()   { echo "OK:   $*"; }
fail() { echo "FAIL: $*"; FAILED=1; }

[[ $APP_TIMEOUT =~ ^[1-9][0-9]*$ ]] || { echo "APP_TIMEOUT must be a positive integer"; exit 1; }
UUID=$(sed -n 's/^ *"uuid": *"\([^"]*\)".*/\1/p' "$EXT_REPO/metadata.json" 2>/dev/null)
[ -n "$UUID" ] || { echo "cannot read uuid from $EXT_REPO/metadata.json"; exit 1; }
grep -q PlaceWindow "$EXT_REPO/extension.js" || { echo "$EXT_REPO/extension.js has no PlaceWindow (1.1 needed)"; exit 1; }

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
if ssh "$HOST" 'test -e ~/preppy-nested/rst || test -e ~/preppy-nested/data || test -e ~/preppy-nested/runtime'; then
    echo "FAIL: ~/preppy-nested/{rst,data,runtime} exists on $HOST (another run?); nothing done"; exit 1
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
ln -s preppy "$BUILD/bin/pprestore"
cp "${EXT_FILES[@]/#/$EXT_REPO/}" "$BUILD/ext/" || { echo "copy extension failed"; exit 1; }
dirty() { [ -n "$(git -C "$1" status --porcelain)" ] && echo ' (dirty)'; }
ok "built $(git -C "$REPO" log -1 --format=%h)$(dirty "$REPO"), extension $(git -C "$EXT_REPO" log -1 --format=%h)$(dirty "$EXT_REPO")"

echo "== copy to $HOST:~/preppy-nested/rst"
tar -C "$BUILD" -cf - bin ext | ssh "$HOST" '
    set -e
    mkdir -p ~/preppy-nested/rst ~/preppy-nested/raw
    tar -C ~/preppy-nested/rst -xf -' || { echo "copy failed"; exit 1; }

# --- nested run ----------------------------------------------------------------------------
echo "== nested run"
ssh "$HOST" "bash -s -- $(printf '%q ' "$UUID" "$STAMP" "$APP_TIMEOUT")" <<'REMOTE'
set -u
UUID=$1 STAMP=$2 APP_TIMEOUT=$3
BASE=$HOME/preppy-nested
RST=$BASE/rst
export XDG_DATA_HOME=$BASE/data
export XDG_RUNTIME_DIR=$BASE/runtime
export XDG_CONFIG_HOME=$RST/config XDG_STATE_HOME=$RST/state XDG_CACHE_HOME=$RST/cache
export GSETTINGS_BACKEND=memory
export XDG_CURRENT_DESKTOP=GNOME
unset DISPLAY WAYLAND_DISPLAY
export LOG=$BASE/raw/vm-restore-$STAMP.log
export UUID APP_TIMEOUT RST
cleanup() {
    awk -v b="$BASE/" 'index($5, b) == 1 {print $5}' /proc/self/mountinfo | sort -r |
        while read -r m; do fusermount3 -u "$m" || fusermount3 -uz "$m"; done
    rm -rf "$XDG_DATA_HOME" "$XDG_RUNTIME_DIR" "$RST"
}
rm -rf "$XDG_DATA_HOME" "$XDG_RUNTIME_DIR"
mkdir -p "$XDG_DATA_HOME/gnome-shell/extensions/$UUID" "$XDG_DATA_HOME/applications" \
    "$XDG_CONFIG_HOME" "$XDG_STATE_HOME" "$XDG_CACHE_HOME" "$RST/docs" "$RST/odocs" "$RST/out" \
    "$RST/fdocs/a" "$RST/fdocs/b" "$RST/fdocs/c" "$RST/fdocs/d"
mkdir -m 0700 "$XDG_RUNTIME_DIR"
cp "$RST"/ext/* "$XDG_DATA_HOME/gnome-shell/extensions/$UUID/"

# AC-307: a valid .desktop whose Exec= binary does not exist (resolve checks only TryExec).
cat >"$XDG_DATA_HOME/applications/preppy-missing.desktop" <<'DESKTOP'
[Desktop Entry]
Type=Application
Name=Preppy missing binary
Exec=/nonexistent/preppy-missing-binary
DESKTOP

# The test app (win.js), started with Exec= (launch method exec): one window per process.
cat >"$XDG_DATA_HOME/applications/io.github.bakiatmaca.PreppyRestoreTest.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=Preppy restore test
Exec=gjs -m $RST/win.js
DESKTOP

# AC-304c and the exec launch: one window.
cat >"$RST/win.js" <<'JS'
import Gio from 'gi://Gio';
import Gtk from 'gi://Gtk?version=4.0';
const app = new Gtk.Application({
    application_id: 'io.github.bakiatmaca.PreppyRestoreTest',
    flags: Gio.ApplicationFlags.NON_UNIQUE,
});
const keep = [];
app.connect('activate', () => {
    const w = new Gtk.ApplicationWindow({application: app, title: 'preppy-restore-test',
        default_width: 320, default_height: 200});
    w.present();
    keep.push(w);
});
app.run([]);
JS

cat >"$RST/check.py" <<'PY'
# Recording scenarios and GetWindows (preppyd --dump-windows) checks for vm-restore-test.sh.
import copy, json, sys

TE, NA = "org.gnome.TextEditor.desktop", "org.gnome.Nautilus.desktop"
TA = "io.github.bakiatmaca.PreppyRestoreTest.desktop"
PA, LO = "org.gnome.Papers.desktop", "org.gnome.Loupe.desktop"
fails = []

def check(desc, cond):
    print(("check OK   " if cond else "check FAIL ") + desc, flush=True)
    if not cond:
        fails.append(desc)

def load(p):
    with open(p) as f:
        return json.load(f)

def normal(ws):
    return [w for w in ws if w["normal"] and not w["transient_for"]]

def monitors(rec):
    ms = [m for m in rec["monitors"] or [] if m["logical"]]
    return ([m for m in ms if m["logical"]["primary"]][0], [m for m in ms if not m["logical"]["primary"]][0])

def mid(m):
    return {k: m[k] for k in ("connector", "vendor", "product", "serial")}

def at(mon, x, y, w, h):
    return [mon["logical"]["x"] + x, mon["logical"]["y"] + y, w, h]

def files(d):
    """Minimal valid a.pdf, b.pdf (one empty page) and c.png (8x8 red) in d."""
    import struct, zlib
    objs = [b"<</Type/Catalog/Pages 2 0 R>>", b"<</Type/Pages/Kids[3 0 R]/Count 1>>",
            b"<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>"]
    pdf, offs = b"%PDF-1.4\n", []
    for i, o in enumerate(objs, 1):
        offs.append(len(pdf))
        pdf += b"%d 0 obj\n" % i + o + b"\nendobj\n"
    x = len(pdf)
    pdf += b"xref\n0 %d\n0000000000 65535 f \n" % (len(objs) + 1)
    for o in offs:
        pdf += b"%010d 00000 n \n" % o
    pdf += b"trailer\n<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n" % (len(objs) + 1, x)
    for n in ("a.pdf", "b.pdf"):
        with open(d + "/" + n, "wb") as f:
            f.write(pdf)
    def ch(t, b):
        return struct.pack(">I", len(b)) + t + b + struct.pack(">I", zlib.crc32(t + b) & 0xffffffff)
    raw = b"".join(b"\0" + b"\xff\0\0" * 8 for _ in range(8))
    with open(d + "/c.png", "wb") as f:
        f.write(b"\x89PNG\r\n\x1a\n" + ch(b"IHDR", struct.pack(">IIBBBBB", 8, 8, 8, 2, 0, 0, 0)) +
                ch(b"IDAT", zlib.compress(raw)) + ch(b"IEND", b""))

def make(sc, base, out, docs=None):
    P, S = monitors(base)
    tpl = {w["app_id"]: w for w in base["windows"]}

    def win(app, order, mon, x, y, w=800, h=600, ws=0, onall=False, focus=False, stack=0, src=None):
        t = copy.deepcopy(tpl[src or app])
        if src:  # another app id on a recorded window: no process, no Files locations
            t.update(app_id=app, gtk_application_id=None, sandboxed_app_id=None, wm_class=None,
                     pid=None, process=None, locations=None, locations_ambiguous=False)
        r = at(mon, x, y, w, h)
        t.update(order=order, stable_sequence=order * 10, stacking_index=stack, has_focus=focus,
                 frame_rect=dict(x=r[0], y=r[1], width=w, height=h), monitor=mid(mon),
                 workspace=ws, on_all_workspaces=onall, maximize_flags=0, fullscreen=False,
                 minimized=False, above=False)
        return t

    rec = copy.deepcopy(base)
    if sc == "dry":
        hdmi = {"connector": "HDMI-1", "vendor": "DEL", "product": "DELL U2720Q", "serial": "ABC123",
                "logical": {"x": 2560, "y": 0, "width": 1920, "height": 1080, "scale": 1.0,
                            "transform": 0, "primary": False}}
        rec["monitors"] = base["monitors"] + [hdmi]
        ws = [win(TE, 1, P, 40, 40), win("preppy-nodesktop.desktop", 2, P, 60, 60, src=TE),
              win(NA, 3, hdmi, 100, 80)]
    elif sc == "main":
        # Text Editor as recorded on a secondary monitor: no workspace, on all workspaces.
        # The test app keeps workspace 0 from being removed (dynamic workspaces) when
        # activating Files switches to workspace 1.
        ws = [win(TE, 1, S, 50, 60, ws=None, onall=True, stack=0),
              win("preppy-missing.desktop", 2, P, 20, 20, src=TE, stack=1),
              win(TA, 3, P, 700, 300, 400, 300, src=TE, stack=2),
              win(NA, 4, P, 100, 80, ws=1, focus=True, stack=3)]
    elif sc == "r2":
        ws = [win(NA, 1, P, 100, 80), win(TE, 2, P, 10, 10, 700, 500, stack=1),
              win(TE, 3, P, 300, 200, 700, 500, stack=2, focus=True)]
    elif sc == "r3":
        ws = [win(TE, 1, P, 40, 40)]
    elif sc == "files3":
        # restore FR-302a: three Files windows, the second with two tabs.
        u = lambda n: "file://" + docs + "/" + n
        ws = [win(NA, 1, P, 40, 40, 700, 500), win(NA, 2, P, 200, 120, 700, 500, stack=1),
              win(NA, 3, P, 360, 200, 700, 500, stack=2, focus=True)]
        for w, locs in zip(ws, [[u("a")], [u("b"), u("c")], [u("d")]]):
            w.update(locations=locs, locations_ambiguous=False)
    elif sc == "filesamb":
        # AC-302b: two Files windows that could not be matched at Stop.
        ws = [win(NA, 1, P, 40, 40), win(NA, 2, P, 200, 120, stack=1)]
        for w in ws:
            w.update(locations=None, locations_ambiguous=True)
    elif sc == "docs":
        # The process of a recorded window: Text Editor's, with this argv and cwd.
        def proc(t, argv):
            p = copy.deepcopy(tpl[TE]["process"])
            p.update(argv=argv, cwd=docs, terminals=None, terminals_ambiguous=False)
            t["process"] = p
            return t
        ws = [proc(win(PA, 1, P, 40, 40, src=TE), ["papers", "a.pdf", docs + "/b.pdf"]),
              proc(win(LO, 2, P, 300, 200, 640, 480, src=TE, stack=1), ["loupe", "c.png"]),
              proc(win(PA, 3, P, 400, 100, 700, 500, src=TE, stack=2), ["papers"])]
    else:
        sys.exit("unknown scenario " + sc)
    rec["windows"] = ws
    with open(out, "w") as f:
        json.dump(rec, f, indent=2)

def main():
    cmd, a = sys.argv[1], sys.argv[2:]
    if cmd == "count":  # NORMAL top-level windows on stdin; -1 if unreadable
        try:
            print(len(normal(json.load(sys.stdin))))
        except Exception:
            print(-1)
        return
    if cmd == "base":  # <recording> <docs>
        rec, docs = load(a[0]), a[1]
        apps = [w["app_id"] for w in rec["windows"]]
        check("base recording: Text Editor, Files: %s" % apps, apps == [TE, NA])
        na = [w for w in rec["windows"] if w["app_id"] == NA]
        check("base recording: Files locations %s" % (na and na[0]["locations"]),
              bool(na) and na[0]["locations"] == ["file://" + docs])
        ms = [m for m in rec["monitors"] or [] if m["logical"]]
        check("base recording: two monitors, one primary: %s" % [(m["connector"], m["logical"]) for m in ms],
              len(ms) == 2 and sum(m["logical"]["primary"] for m in ms) == 1)
    elif cmd == "mons":  # <recording>: primary and secondary connector
        P, S = monitors(load(a[0]))
        print(P["connector"], S["connector"])
        return
    elif cmd == "make":  # <scenario> <base> <out> [docs]
        make(a[0], load(a[1]), a[2], *a[3:])
        return
    elif cmd == "owl":  # <gdbus OpenWindowsWithLocations output> <fdocs>
        import ast
        raw, d = open(a[0]).read().strip(), a[1]
        try:
            got = ast.literal_eval(raw[raw.index("{"):raw.rindex("}") + 1])
        except Exception as e:
            got = {}
            print("info  cannot parse %r: %s" % (raw, e))
        u = lambda n: "file://" + d + "/" + n
        lists = sorted(got.values())
        check("AC-302a OpenWindowsWithLocations: %d windows %s (want [a], [b, c], [d])" % (len(got), lists),
              lists == sorted([[u("a")], [u("b"), u("c")], [u("d")]]))
    elif cmd == "files":  # <dir>
        files(a[0])
        return
    elif cmd == "run1":  # <dump> <base>
        ws, (P, S) = normal(load(a[0])), monitors(load(a[1]))
        te = [w for w in ws if w["app_id"] == TE]
        na = [w for w in ws if w["app_id"] == NA]
        ta = [w for w in ws if w["app_id"] == TA]
        check("one Text Editor, test app and Files window: %d, %d, %d (others: %s)" % (len(te), len(ta), len(na),
              [w["app_id"] for w in ws if w["app_id"] not in (TE, NA, TA)]),
              len(te) == 1 and len(na) == 1 and len(ta) == 1 and len(ws) == 3)
        if len(ta) == 1:
            x, want = ta[0], at(P, 700, 300, 400, 300)
            check("AC-306 test app (exec) on %s at %s workspace %d (want %s at %s workspace 0)"
                  % (x["monitor"], x["frame_rect"], x["workspace"], P["connector"], want),
                  x["monitor"] == P["connector"] and x["frame_rect"] == want and x["workspace"] == 0)
        if len(te) == 1 and len(na) == 1:
            t, n = te[0], na[0]
            want = at(S, 50, 60, 800, 600)
            check("AC-306b Text Editor on %s at %s (want %s at %s)" % (t["monitor"], t["frame_rect"], S["connector"], want),
                  t["monitor"] == S["connector"] and t["frame_rect"] == want)
            print("info  Text Editor on the secondary monitor: workspace %d, on_all_workspaces %s"
                  % (t["workspace"], t["on_all_workspaces"]))
            want = at(P, 100, 80, 800, 600)
            check("AC-306 Files on %s at %s workspace %d, maximize_flags %d, fullscreen %s, minimized %s "
                  "(want %s at %s workspace 1, not maximized/fullscreen/minimized)"
                  % (n["monitor"], n["frame_rect"], n["workspace"], n["maximize_flags"], n["fullscreen"],
                     n["minimized"], P["connector"], want),
                  n["monitor"] == P["connector"] and n["frame_rect"] == want and n["workspace"] == 1 and
                  n["maximize_flags"] == 0 and not n["fullscreen"] and not n["minimized"])
            check("AC-305 stable_sequence Text Editor %d < Files %d" % (t["stable_sequence"], n["stable_sequence"]),
                  t["stable_sequence"] < n["stable_sequence"])
            check("AC-306c stacking_index Files %d > Text Editor %d, has_focus Files %s"
                  % (n["stacking_index"], t["stacking_index"], n["has_focus"]),
                  n["stacking_index"] > t["stacking_index"] and n["has_focus"])
    elif cmd == "run2":  # <dump before> <dump after> <base>
        b, w, (P, _) = normal(load(a[0])), normal(load(a[1])), monitors(load(a[2]))
        nb = [x for x in b if x["app_id"] == NA]
        na = [x for x in w if x["app_id"] == NA]
        check("AC-310 one Files window before and after, same id: %s -> %s" % ([x["id"] for x in nb], [x["id"] for x in na]),
              len(nb) == 1 and len(na) == 1 and nb[0]["id"] == na[0]["id"])
        if len(nb) == 1 and len(na) == 1:
            check("AC-310 Files frame_rect and workspace unchanged: %s ws %d -> %s ws %d"
                  % (nb[0]["frame_rect"], nb[0]["workspace"], na[0]["frame_rect"], na[0]["workspace"]),
                  nb[0]["frame_rect"] == na[0]["frame_rect"] and nb[0]["workspace"] == na[0]["workspace"])
        te = sorted([x for x in w if x["app_id"] == TE], key=lambda x: x["stable_sequence"])
        check("AC-311 two new Text Editor windows: %d" % len(te), len(te) == 2)
        if len(te) == 2:
            w1, w2 = at(P, 10, 10, 700, 500), at(P, 300, 200, 700, 500)
            check("AC-311 first new window (seq %d) at %s (want record 2: %s)" % (te[0]["stable_sequence"], te[0]["frame_rect"], w1),
                  te[0]["frame_rect"] == w1)
            check("AC-311 second new window (seq %d) at %s (want record 3: %s)" % (te[1]["stable_sequence"], te[1]["frame_rect"], w2),
                  te[1]["frame_rect"] == w2)
    else:
        sys.exit("unknown command " + cmd)
    sys.exit(1 if fails else 0)

main()
PY

cat >"$RST/inner.sh" <<'INNER'
ts()   { date +%H:%M:%S.%3N; }
step() { echo "$(ts) [vm-restore] $*" | tee -a "$LOG"; }
rc=0
check() {  # check <description> <condition...>
    local d=$1; shift
    if "$@"; then step "OK   $d"; else step "FAIL $d"; rc=1; fi
}
BIN=$RST/bin O=$RST/out
F=$XDG_STATE_HOME/preppy/recording.json
PY="python3 -I $RST/check.py"
PIDS=()

env PREPPY_DEV_DAEMON=$BIN/preppyd gnome-shell --wayland --no-x11 --headless \
    --virtual-monitor 1280x800 --virtual-monitor 1280x800 >>"$LOG" 2>&1 &
SP=$!
step "gnome-shell pid=$SP"
finish() {
    for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null; done
    for p in "${PIDS[@]}"; do wait "$p" 2>/dev/null; done
    timeout 5 gnome-extensions disable "$UUID"
    kill $SP 2>/dev/null
    for i in $(seq 1 20); do kill -0 $SP 2>/dev/null || break; sleep 0.25; done
    kill -9 $SP 2>/dev/null; wait $SP 2>/dev/null
    step "done rc=$rc"
    exit $rc
}
gdbus wait --session --timeout 60 org.gnome.Shell || { step "FAIL no org.gnome.Shell"; rc=1; finish; }

ext_state() { timeout 3 gnome-extensions info "$UUID" 2>&1 | sed -n "s/^ *State: //p"; }
wait_state() { for i in $(seq 1 50); do [ "$(ext_state)" = "$1" ] && return 0; sleep 0.1; done; return 1; }
for i in $(seq 1 100); do timeout 3 gnome-extensions list 2>/dev/null | grep -qx "$UUID" && break; sleep 0.1; done
timeout 5 gnome-extensions enable "$UUID"
check "extension ACTIVE ($(ext_state))" wait_state ACTIVE
WAYLAND_DISPLAY=$(sed -n "s/.*Using Wayland display name .\(wayland-[0-9]*\).*/\1/p" "$LOG" | head -1)
export WAYLAND_DISPLAY GDK_BACKEND=wayland
check "wayland display $WAYLAND_DISPLAY" [ -n "$WAYLAND_DISPLAY" ]
# Only the nested bus (no --systemd).
check "nested bus activation environment" dbus-update-activation-environment WAYLAND_DISPLAY GDK_BACKEND

"$BIN/preppyd" >>"$LOG" 2>&1 &
PIDS+=($!)
gdbus wait --session --timeout 10 io.github.bakiatmaca.Preppy
check "preppyd on the nested bus" [ $? -eq 0 ]

dump() { "$BIN/preppyd" --dump-windows 2>>"$LOG"; }
nwin() { dump | $PY count; }
wait_count() {  # wait_count <n> [seconds]
    for i in $(seq 1 $(( ${2:-$APP_TIMEOUT} * 4 ))); do [ "$(nwin)" = "$1" ] && return 0; sleep 0.25; done
    return 1
}
# apps: pids of the applications of this run (Text Editor, Files, gjs), started by us, by
# the nested bus or by preppyd; all of them carry PREPPY_NESTED.
apps() {
    local p e
    for p in /proc/[0-9]*; do
        grep -qzx "PREPPY_NESTED=$PREPPY_NESTED" "$p/environ" 2>/dev/null || continue
        e=$(readlink "$p/exe" 2>/dev/null)
        case $e in
            */gnome-text-editor|*/nautilus|*/papers|*/loupe) echo "${p#/proc/}" ;;
            */gjs*) grep -qzF "$RST/win.js" "$p/cmdline" 2>/dev/null && echo "${p#/proc/}" ;;
        esac
    done
}
no_apps() { [ -z "$(apps)" ]; }
app_running() { for p in $(apps); do [[ $(readlink "/proc/$p/exe") == */$1 ]] && return 0; done; return 1; }
wait_app() { for i in $(seq 1 $((APP_TIMEOUT * 4))); do app_running "$1" && return 0; sleep 0.25; done; return 1; }
close_apps() {
    local p
    for p in $(apps); do kill "$p" 2>/dev/null; done
    for i in $(seq 1 40); do no_apps && break; sleep 0.25; done
    for p in $(apps); do kill -9 "$p" 2>/dev/null; done
    wait_count 0 10
}
run() {  # run <name> <expected exit> <stdin> <cmd...>: output in $O/<name>.out, .err
    local n=$1 want=$2 in=$3; shift 3
    "$@" <"$in" >"$O/$n.out" 2>"$O/$n.err"; local got=$?
    sed "s/^/    | /" "$O/$n.out" | tee -a "$LOG"
    sed "s/^/    ! /" "$O/$n.err" | tee -a "$LOG"
    check "$n: $(basename "$1") ${*:2} -> exit $got (want $want)" [ "$got" -eq "$want" ]
}
has() { grep -qF -- "$2" "$O/$1"; }  # has <file in $O> <text>
same() {  # same <name a> <name b>: equal stdout and stderr (AC-309)
    if cmp -s "$O/$1.out" "$O/$2.out" && cmp -s "$O/$1.err" "$O/$2.err"; then
        step "OK   AC-309 $1 == $2 (stdout, stderr)"
    else
        step "FAIL AC-309 $1 == $2 (stdout, stderr)"; rc=1
        diff "$O/$1.out" "$O/$2.out" | tee -a "$LOG"; diff "$O/$1.err" "$O/$2.err" | tee -a "$LOG"
    fi
}
pycheck() {  # pycheck <description> <check.py args...>
    local d=$1; shift
    $PY "$@" 2>&1 | tee -a "$LOG"
    check "$d" [ "${PIPESTATUS[0]}" -eq 0 ]
}
snapshot() { dump >"$O/$1.json"; echo "--- GetWindows $1" >>"$LOG"; cat "$O/$1.json" >>"$LOG"; }

check "no windows at start" wait_count 0 10

# --- 1. AC-301, AC-309: no recording
step "== AC-301 no recording.json"
run ac301 17 /dev/null "$BIN/pprestore"
run ac301-preppy 17 /dev/null "$BIN/preppy" restore
same ac301 ac301-preppy
check "AC-301 no application started" no_apps

# --- 2. the base recording
step "== base recording"
run save-start 0 /dev/null "$BIN/ppsave" start
gnome-text-editor >>"$LOG" 2>&1 &
check "Text Editor window" wait_count 1
nautilus --new-window "$RST/docs" >>"$LOG" 2>&1 &
check "Files window" wait_count 2
sleep 2  # Files reports its location (FR-218) only once the folder is loaded
run save-stop 0 /dev/null "$BIN/ppsave" stop
cp "$F" "$O/base.json" 2>/dev/null
echo "--- base recording.json" >>"$LOG"; cat "$O/base.json" >>"$LOG" 2>&1
pycheck "base recording content" base "$O/base.json" "$RST/docs" || true
check "applications closed" close_apps
if ! read -r PRI SEC < <($PY mons "$O/base.json" 2>>"$LOG"); then
    step "FAIL no usable base recording; scenarios skipped"; rc=1; finish
fi
step "primary $PRI, secondary $SEC"
mkrec() { $PY make "$1" "$O/base.json" "$F" 2>&1 | tee -a "$LOG"; echo "--- recording $1" >>"$LOG"; cat "$F" >>"$LOG"; }

# --- 3. AC-302, AC-303, AC-309: --dry-run
step "== AC-302, AC-303 --dry-run"
mkrec dry
run dry 0 /dev/null "$BIN/pprestore" --dry-run
run dry-preppy 0 /dev/null "$BIN/preppy" restore --dry-run
same dry dry-preppy
check "AC-302 window without .desktop: will be skipped" has dry.out "2. preppy-nodesktop.desktop: will be skipped: no .desktop file: preppy-nodesktop.desktop"
check "AC-302 Text Editor listed with its method" has dry.out "1. org.gnome.TextEditor.desktop: will launch (D-Bus activation: org.gnome.TextEditor)"
check "AC-302 Files listed with its method" has dry.out "3. org.gnome.Nautilus.desktop: will launch (Files: file://$RST/docs)"
check "AC-303 Files (HDMI-1) planned to the primary monitor $PRI" \
    eval 'grep -A1 -F "3. org.gnome.Nautilus.desktop:" "$O/dry.out" | grep -q "^       place: $PRI, "'
check "AC-303 warning" has dry.out "Monitor HDMI-1 (DEL DELL U2720Q ABC123) is not connected: 1 window(s) will be moved to the primary monitor ($PRI)"
check "AC-302 no prompt with --dry-run" eval '! has dry.out "Continue?"'
check "AC-302 no application started" no_apps

# --- 4. AC-304, AC-304b
step "== AC-304, AC-304b"
printf 'n\n' >"$O/n.in"
run ac304 0 "$O/n.in" "$BIN/pprestore"
check "AC-304 Cancelled" has ac304.out "Cancelled"
run ac304b 0 /dev/null "$BIN/pprestore"
run ac304b-preppy 0 /dev/null "$BIN/preppy" restore
same ac304b ac304b-preppy
check "AC-304b Cancelled" has ac304b.out "Cancelled"
sleep 1
check "AC-304, AC-304b no application started" no_apps

# --- 5. AC-304c: the recording changes while the plan is shown
step "== AC-304c"
mkfifo "$O/fifo"
"$BIN/pprestore" <"$O/fifo" >"$O/ac304c.out" 2>"$O/ac304c.err" &
RP=$!
exec 9>"$O/fifo"
for i in $(seq 1 40); do has ac304c.out "Continue?" && break; sleep 0.25; done
check "AC-304c plan shown, prompt waiting" has ac304c.out "Continue?"
run c-save-start 0 /dev/null "$BIN/ppsave" start
gjs -m "$RST/win.js" >>"$LOG" 2>&1 &
check "test window" wait_count 1
run c-save-stop 0 /dev/null "$BIN/ppsave" stop
check "test window closed" close_apps
echo y >&9
exec 9>&-
wait $RP; got=$?
sed "s/^/    | /" "$O/ac304c.out" | tee -a "$LOG"; sed "s/^/    ! /" "$O/ac304c.err" | tee -a "$LOG"
check "AC-304c pprestore -> exit $got (want 19 PlanStale)" [ "$got" -eq 19 ]
sleep 1
check "AC-304c no application started" no_apps

# --- 6. the main restore: AC-305, AC-306, AC-306b, AC-306c, AC-307, AC-308b
step "== main restore"
mkrec main
"$BIN/pprestore" --yes >"$O/main.out" 2>"$O/main.err" &
R1=$!
check "a restore application started" wait_app gnome-text-editor
run ac308b 20 /dev/null "$BIN/pprestore" --dry-run
check "AC-308b the first restore was still running" kill -0 $R1
wait $R1; got=$?
sed "s/^/    | /" "$O/main.out" | tee -a "$LOG"; sed "s/^/    ! /" "$O/main.err" | tee -a "$LOG"
check "main: pprestore --yes -> exit $got (want 0)" [ "$got" -eq 0 ]
check "AC-306b report: Text Editor placed" has main.out "1. org.gnome.TextEditor.desktop: placed"
check "AC-307 report: missing binary launch failed" has main.out "2. preppy-missing.desktop: launch failed"
check "AC-307 report: test app (exec) placed" has main.out "3. io.github.bakiatmaca.PreppyRestoreTest.desktop: placed"
check "AC-307 report: Files placed" has main.out "4. org.gnome.Nautilus.desktop: placed"
snapshot main
pycheck "main restore GetWindows" run1 "$O/main.json" "$O/base.json"
check "applications closed" close_apps

# --- 7. AC-310, AC-311
step "== AC-310, AC-311"
nautilus --new-window "$RST/docs" >>"$LOG" 2>&1 &
check "Files window (open before the restore)" wait_count 1
sleep 1
snapshot r2-before
mkrec r2
run r2 0 /dev/null "$BIN/pprestore" --yes
check "AC-310 report: Files already open, skipped" has r2.out "1. org.gnome.Nautilus.desktop: already open, skipped"
check "AC-311 plan: record 3 with the new-window action" has r2.out "3. org.gnome.TextEditor.desktop: will launch (D-Bus activation: org.gnome.TextEditor (new-window))"
check "AC-311 report: record 2 placed" has r2.out "2. org.gnome.TextEditor.desktop: placed"
check "AC-311 report: record 3 placed" has r2.out "3. org.gnome.TextEditor.desktop: placed"
snapshot r2-after
pycheck "AC-310, AC-311 GetWindows" run2 "$O/r2-before.json" "$O/r2-after.json" "$O/base.json"
check "applications closed" close_apps

# --- 8. AC-308: extension disabled
step "== AC-308 extension disabled"
timeout 5 gnome-extensions disable "$UUID"
check "extension INACTIVE ($(ext_state))" wait_state INACTIVE
mkrec r3
run ac308 0 /dev/null "$BIN/pprestore" --yes
check "AC-308 Text Editor started" wait_app gnome-text-editor
check "AC-308 report: ExtensionMissing" eval 'has ac308.out ExtensionMissing || has ac308.err ExtensionMissing'
check "AC-308 report: not placed" has ac308.out "1. org.gnome.TextEditor.desktop: not placed"
timeout 5 gnome-extensions enable "$UUID"
check "extension ACTIVE again ($(ext_state))" wait_state ACTIVE
check "applications closed" close_apps

# --- 9. specs/open-documents: AC-501, AC-502, AC-502d, AC-502e, AC-503, AC-504
step "== open documents"
D=$RST/odocs
$PY files "$D" 2>&1 | tee -a "$LOG"
$PY make docs "$O/base.json" "$F" "$D" 2>&1 | tee -a "$LOG"
echo "--- recording docs" >>"$LOG"; cat "$F" >>"$LOG"
run docs 0 /dev/null "$BIN/pprestore" --dry-run
check "AC-504 Papers command with both documents as %U URIs" \
    has docs.out "1. org.gnome.Papers.desktop: will launch (papers file://$D/a.pdf file://$D/b.pdf)"
check "AC-501, AC-504 Papers documents: relative a.pdf from the recorded cwd, absolute b.pdf" \
    eval 'grep -A3 -F "1. org.gnome.Papers.desktop:" "$O/docs.out" | grep -qxF "       document: $D/a.pdf" &&
          grep -A3 -F "1. org.gnome.Papers.desktop:" "$O/docs.out" | grep -qxF "       document: $D/b.pdf"'
check "AC-502d, AC-504 Loupe with Open and its document" \
    eval 'has docs.out "2. org.gnome.Loupe.desktop: will launch (D-Bus Open: org.gnome.Loupe file://$D/c.png)" &&
          grep -A2 -F "2. org.gnome.Loupe.desktop:" "$O/docs.out" | grep -qxF "       document: $D/c.png"'
check "AC-502e Papers without documents: new-window" \
    has docs.out "3. org.gnome.Papers.desktop: will launch (papers (new-window))"
check "AC-504 no application started" no_apps

rm -f "$D/b.pdf"
run docs-gone 0 /dev/null "$BIN/pprestore" --dry-run
check "AC-503 warning for the missing b.pdf" eval 'has docs-gone.out "document missing: $D/b.pdf; will open without it" || has docs-gone.err "document missing: $D/b.pdf; will open without it"'
check "AC-503 Papers command with a.pdf only" has docs-gone.out "1. org.gnome.Papers.desktop: will launch (papers file://$D/a.pdf)"

run docs-run 0 /dev/null "$BIN/pprestore" --yes
check "Papers started" wait_app papers
check "Loupe started" wait_app loupe
papers_argv() { for p in $(apps); do [[ $(readlink "/proc/$p/exe") == */papers ]] && tr '\0' ' ' <"/proc/$p/cmdline" && echo; done; }
papers_argv | sed "s/^/info  papers argv: /" | tee -a "$LOG"
check "AC-502, AC-503 a Papers process with argv papers file://$D/a.pdf" eval 'papers_argv | grep -qxF "papers file://$D/a.pdf "'
check "AC-503 b.pdf given to no process" eval '! papers_argv | grep -qF b.pdf'
# AC-502 asks only for the argv. Papers sizes a window itself when it opens a document
# (seen 2026-12-15: maximized after PlaceWindow), so "partially placed" is accepted.
check "AC-502 report: Papers opened (placed or partially placed)" \
    eval 'has docs-run.out "1. org.gnome.Papers.desktop: placed" || has docs-run.out "1. org.gnome.Papers.desktop: partially placed"'
step "info  $(grep -F "1. org.gnome.Papers.desktop:" "$O/docs-run.out" | tail -1)"
check "AC-502d report: Loupe placed" has docs-run.out "2. org.gnome.Loupe.desktop: placed"
step "info  $(grep -F "3. org.gnome.Papers.desktop:" "$O/docs-run.out" | tail -1)"
snapshot docs
check "applications closed" close_apps

# --- 10. restore FR-302a: AC-302a, AC-302b
step "== AC-302a, AC-302b Files windows"
FD=$RST/fdocs
mkrec filesamb
run files-amb 0 /dev/null "$BIN/pprestore" --dry-run
check "AC-302b both Files windows with the default method" \
    eval '[ "$(grep -cF "org.gnome.Nautilus.desktop: will launch (D-Bus activation: org.gnome.Nautilus" "$O/files-amb.out")" -eq 2 ]'
check "AC-302b the warning on both" \
    eval '[ "$(cat "$O/files-amb.out" "$O/files-amb.err" | grep -cF "Files location unknown, opens at the default folder")" -eq 2 ]'
check "AC-302b no application started" no_apps
$PY make files3 "$O/base.json" "$F" "$FD" 2>&1 | tee -a "$LOG"
echo "--- recording files3" >>"$LOG"; cat "$F" >>"$LOG"
run files3 0 /dev/null "$BIN/pprestore" --yes
check "AC-302a plan: window 1 at a" has files3.out "1. org.gnome.Nautilus.desktop: will launch (Files: file://$FD/a)"
check "AC-302a plan: window 2 at b, one more tab" has files3.out "2. org.gnome.Nautilus.desktop: will launch (Files: file://$FD/b (+1 tab))"
check "AC-302a plan: window 3 at d" has files3.out "3. org.gnome.Nautilus.desktop: will launch (Files: file://$FD/d)"
for i in 1 2 3; do
    check "AC-302a report: Files window $i placed" has files3.out "$i. org.gnome.Nautilus.desktop: placed"
done
check "AC-302a three Files windows" wait_count 3
sleep 2  # Files reports its locations once the folders are loaded
gdbus call --session -d org.freedesktop.FileManager1 -o /org/freedesktop/FileManager1 \
    -m org.freedesktop.DBus.Properties.Get org.freedesktop.FileManager1 OpenWindowsWithLocations \
    >"$O/owl.txt" 2>&1
echo "--- OpenWindowsWithLocations" >>"$LOG"; cat "$O/owl.txt" >>"$LOG"
pycheck "AC-302a Files locations" owl "$O/owl.txt" "$FD"
snapshot files3
check "applications closed" close_apps

finish
INNER

PREPPY_NESTED=$STAMP timeout 900 dbus-run-session -- bash "$RST/inner.sh" </dev/null
RC=$?
nested_procs() { grep -lzx "PREPPY_NESTED=$STAMP" /proc/[0-9]*/environ 2>/dev/null; }
for i in $(seq 1 60); do [ -z "$(nested_procs)" ] && break; sleep 0.25; done
for p in $(nested_procs); do p=${p#/proc/}; p=${p%/environ}; echo "killing leftover $p $(tr "\0" " " </proc/$p/cmdline)"; kill "$p"; done
sleep 1
for p in $(nested_procs); do p=${p#/proc/}; p=${p%/environ}; kill -9 "$p"; done
cleanup
exit $RC
REMOTE
RUN_RC=$?

echo "== fetch log -> $LOCAL_LOG"
mkdir -p "$REPO/logs"
scp -q "$HOST:preppy-nested/raw/vm-restore-$STAMP.log" "$LOCAL_LOG" || fail "could not fetch log"
grep -E "\[vm-restore\] (OK|FAIL|==)|check (OK|FAIL)|^info " "$LOCAL_LOG" 2>/dev/null

echo "== checks"
[ "$RUN_RC" -eq 0 ] && ok "nested run" || fail "nested run exit=$RUN_RC"
if errs=$(grep -E "JS ERROR|Extension $UUID.*(error|Error)" "$LOCAL_LOG" 2>/dev/null); then
    fail "errors in shell log:"; echo "$errs"
fi
LEFT=$(ssh "$HOST" "
    grep -lzx 'PREPPY_NESTED=$STAMP' /proc/[0-9]*/environ 2>/dev/null
    pgrep -af '[g]nome-shell --wayland|[d]bus-run-session|[p]reppy-nested/rst'
    awk -v b=\"\$HOME/preppy-nested/\" 'index(\$5, b) == 1 {print \"mount \" \$5}' /proc/self/mountinfo
    for d in rst data runtime; do [ -e ~/preppy-nested/\$d ] && echo \"~/preppy-nested/\$d still exists\"; done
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
