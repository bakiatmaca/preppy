// SPDX-License-Identifier: GPL-2.0-or-later
// GetWindows checker for T-036. Run with the gjs-console copy at the dev path, so the
// extension's caller check lets it through:
//   <dev copy> -m tests/check-windows.js <app-pid> <N> <app-id>
// <app-pid>/<N>/<app-id>: the tests/apps/windows.js process, its NORMAL window count, its
// application id. Prints "check-windows OK|FAIL: ..." lines; exit 0 only if all pass.
// Checks (FR-104, FR-105, FR-106, FR-112; AC-104, AC-105, AC-106 reply part, AC-112b):
//   reply type ((ut)aa{sv}); N+1 records in total, all from the app;
//   every record has exactly the 21 keys of protocol.md §2.3 (Version 2) with their types;
//   PREPPY-SECRET-TOKEN nowhere in the serialized reply;
//   the dialog's transient_for is its parent's id, "" elsewhere;
//   "none" values for null sources (gtk_application_id of the plain window, sandboxed_app_id);
//   shell.pid == GetConnectionUnixProcessID("org.gnome.Shell"), starttime == /proc/<pid>/stat f22;
//   ids/stable_sequence unique, stacking_index a permutation, at most one has_focus;
//   gtk_window_object_path: <app path>/window/<n>, unique, on the N-1 Gtk.ApplicationWindows,
//   "" on the plain window and the dialog (record FR-218).
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import system from 'system';

const [pidArg, nArg, appId] = system.programArgs;
const APP_PID = Number(pidArg), N = Number(nArg);

const KEYS = {
    id: 's', stable_sequence: 'u', pid: 'u', app_id: 's', gtk_application_id: 's',
    gtk_window_object_path: 's',
    sandboxed_app_id: 's', wm_class: 's', window_type: 's', transient_for: 's', client_type: 's',
    frame_rect: '(iiii)', monitor: '(ssss)', workspace: 'i', on_all_workspaces: 'b',
    maximize_flags: 'u', fullscreen: 'b', minimized: 'b', above: 'b', stacking_index: 'u',
    has_focus: 'b',
};
const WINDOW_TYPES = ['NORMAL', 'DESKTOP', 'DOCK', 'DIALOG', 'MODAL_DIALOG', 'TOOLBAR', 'MENU',
    'UTILITY', 'SPLASHSCREEN', 'DROPDOWN_MENU', 'POPUP_MENU', 'TOOLTIP', 'NOTIFICATION', 'COMBO',
    'DND', 'OVERRIDE_OTHER'];

let failed = 0;
const ok = m => print(`check-windows OK:   ${m}`);
const fail = m => {
    failed++;
    print(`check-windows FAIL: ${m}`);
};
const check = (cond, m) => (cond ? ok(m) : fail(m));

const bus = Gio.DBus.session;
const busCall = (method, args, type) => bus.call_sync('org.freedesktop.DBus', '/org/freedesktop/DBus',
    'org.freedesktop.DBus', method, args, new GLib.VariantType(type), Gio.DBusCallFlags.NONE, 5000, null);

let reply;
try {
    reply = bus.call_sync('org.gnome.Shell', '/org/gnome/Shell/Extensions/Preppy',
        'org.gnome.Shell.Extensions.Preppy1', 'GetWindows', null, null,
        Gio.DBusCallFlags.NONE, 5000, null);
} catch (e) {
    fail(`GetWindows: ${e.message}`);
    system.exit(1);
}
const text = reply.print(true);
print(`reply: ${text}`);
check(reply.get_type_string() === '((ut)aa{sv})', `reply type ${reply.get_type_string()}`);
check(!text.includes('PREPPY-SECRET-TOKEN'), 'PREPPY-SECRET-TOKEN not in serialized reply');

// --- shell identity (FR-105)
const [shellPid, starttime] = reply.get_child_value(0).recursiveUnpack();
const [busPid] = busCall('GetConnectionUnixProcessID', new GLib.Variant('(s)', ['org.gnome.Shell']), '(u)')
    .deepUnpack();
const stat = new TextDecoder().decode(GLib.file_get_contents(`/proc/${busPid}/stat`)[1]);
const f22 = stat.slice(stat.lastIndexOf(')') + 2).split(' ')[19];
check(shellPid === busPid, `shell.pid ${shellPid} == GetConnectionUnixProcessID ${busPid}`);
check(String(starttime) === f22, `shell.starttime ${starttime} == /proc/${busPid}/stat field 22 ${f22}`);

// --- records: read keys and variant types with the GVariant API (no unpack guessing)
const arr = reply.get_child_value(1);
const recs = [];
for (let i = 0; i < arr.n_children(); i++) {
    const dict = arr.get_child_value(i);
    const types = {}, vals = {};
    for (let j = 0; j < dict.n_children(); j++) {
        const entry = dict.get_child_value(j);
        const key = entry.get_child_value(0).unpack();
        const val = entry.get_child_value(1).get_variant();
        types[key] = val.get_type_string();
        vals[key] = val.recursiveUnpack();
    }
    recs.push({types, vals});
}
print(`records: ${recs.length}`);
check(recs.length === N + 1, `${N + 1} records in total (got ${recs.length})`);
const app = recs.filter(r => r.vals.pid === APP_PID);
check(app.length === N + 1, `${N + 1} records from app pid ${APP_PID} (got ${app.length})`);

for (const r of recs) {
    const keys = Object.keys(r.types).sort();
    const want = Object.keys(KEYS).sort();
    const tag = `record id=${r.vals.id}`;
    check(JSON.stringify(keys) === JSON.stringify(want), `${tag}: exactly the 21 keys (${keys.length})`);
    const bad = want.filter(k => r.types[k] !== KEYS[k]).map(k => `${k}:${r.types[k]}`);
    check(bad.length === 0, `${tag}: types ${bad.length ? bad.join(' ') : 'ok'}`);
    check(/^[0-9]+$/.test(r.vals.id), `${tag}: id is a decimal string`);
    check(r.vals.stable_sequence > 0, `${tag}: stable_sequence ${r.vals.stable_sequence} > 0`);
    check(WINDOW_TYPES.includes(r.vals.window_type), `${tag}: window_type ${r.vals.window_type}`);
    check(['WAYLAND', 'X11'].includes(r.vals.client_type), `${tag}: client_type ${r.vals.client_type}`);
    check(r.vals.sandboxed_app_id === '', `${tag}: sandboxed_app_id "none" value ""`);
    check(r.vals.workspace >= -1, `${tag}: workspace ${r.vals.workspace}`);
}

const ids = recs.map(r => r.vals.id);
check(new Set(ids).size === ids.length, 'ids unique');
const seqs = recs.map(r => r.vals.stable_sequence);
check(new Set(seqs).size === seqs.length, 'stable_sequence unique');
const stack = recs.map(r => r.vals.stacking_index).sort((a, b) => a - b);
check(JSON.stringify(stack) === JSON.stringify(recs.map((_, i) => i)),
    `stacking_index is 0..${recs.length - 1} (${stack.join(',')})`);
check(recs.filter(r => r.vals.has_focus).length <= 1, 'at most one has_focus');

// --- transient_for (AC-104, AC-112b)
const children = app.filter(r => r.vals.transient_for !== '');
check(children.length === 1, `exactly one app record with transient_for (got ${children.length})`);
if (children.length === 1) {
    const parent = app.find(r => r.vals.id === children[0].vals.transient_for);
    check(parent !== undefined && parent !== children[0],
        `dialog transient_for ${children[0].vals.transient_for} is the id of another app window`);
    check(parent?.vals.window_type === 'NORMAL', `parent window_type ${parent?.vals.window_type}`);
}
check(recs.filter(r => !children.includes(r)).every(r => r.vals.transient_for === ''),
    'transient_for "" on all other records');

// --- gtk_application_id: null on the plain window -> ""
const noGtkApp = app.filter(r => r.vals.gtk_application_id === '');
check(noGtkApp.length === 1, `exactly one app record with gtk_application_id "" (got ${noGtkApp.length})`);
check(app.filter(r => r.vals.gtk_application_id === appId).length === N,
    `${N} app records with gtk_application_id ${appId}`);
check(app.filter(r => r.vals.window_type === 'NORMAL').length >= N, `at least ${N} NORMAL app records`);

// --- gtk_window_object_path (v1.2, record FR-218)
const appPath = `/${appId.replaceAll('.', '/')}/window/`;
const withPath = app.filter(r => r.vals.gtk_window_object_path !== '');
check(withPath.length === N - 1, `${N - 1} app records with gtk_window_object_path (got ${withPath.length})`);
check(withPath.every(r => r.vals.gtk_window_object_path.startsWith(appPath) &&
    /^[0-9]+$/.test(r.vals.gtk_window_object_path.slice(appPath.length))),
`gtk_window_object_path is ${appPath}<n> (${withPath.map(r => r.vals.gtk_window_object_path).join(', ')})`);
check(new Set(withPath.map(r => r.vals.gtk_window_object_path)).size === withPath.length,
    'gtk_window_object_path unique');
check(noGtkApp.every(r => r.vals.gtk_window_object_path === '') &&
    children.every(r => r.vals.gtk_window_object_path === ''),
'gtk_window_object_path "" on the plain window and the dialog');

print(`check-windows: ${failed ? `${failed} failed` : 'all passed'}`);
system.exit(failed ? 1 : 0);
