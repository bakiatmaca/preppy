// SPDX-License-Identifier: GPL-2.0-or-later
// Driver of tests/place-window.sh (restore T-302). Run it with the allowed dev copy of
// gjs-console (tests/lib.sh make_caller), so the extension accepts it (§2.2):
//   <dev> -m tests/place-window.js main
//       PlaceWindow steps on the windows of tests/apps/windows.js (2 NORMAL + 1 dialog),
//       checked with GetWindows; ShellChanged, WindowNotFound, InvalidArgs.
//   <dev> -m tests/place-window.js ids
//       prints the current window ids, one per line.
//   <dev> -m tests/place-window.js notshown <ids-file>
//       PlaceWindow on the one window that is not in <ids-file> -> NotShown after ~5 s.
// Output: "place OK: ..." / "place FAIL: ..." / "place INFO: ..." lines; exit 0 if no
// FAIL. Run on the nested session bus only (tools/nested-test.sh).
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import system from 'system';

const DEST = 'org.gnome.Shell';
const OBJ = '/org/gnome/Shell/Extensions/Preppy';
const IFACE = 'org.gnome.Shell.Extensions.Preppy1';
const ERR = 'org.gnome.Shell.Extensions.Preppy1.Error.';
const APP_ID = 'io.github.bakiatmaca.PreppyTestWindows';

let failed = 0;
const ok = m => print(`place OK:   ${m}`);
const fail = m => {
    failed++;
    print(`place FAIL: ${m}`);
};
const info = m => print(`place INFO: ${m}`);
const check = (cond, m) => (cond ? ok(m) : fail(m));
const sleep = ms => GLib.usleep(ms * 1000);

function call(iface, obj, dest, method, params, type, timeoutMs = 15000) {
    return Gio.DBus.session.call_sync(dest, obj, iface, method, params,
        type ? new GLib.VariantType(type) : null, Gio.DBusCallFlags.NONE, timeoutMs, null);
}

function getWindows() {
    const [shell, recs] = call(IFACE, OBJ, DEST, 'GetWindows', null, '((ut)aa{sv})').recursiveUnpack();
    return {shell, windows: recs};
}

// place(shell, id, placement) → {notApplied} or {error, message, ms}. placement values
// are GLib.Variants.
function place(shell, id, placement, timeoutMs = 15000) {
    const t0 = GLib.get_monotonic_time();
    try {
        const [na] = call(IFACE, OBJ, DEST, 'PlaceWindow',
            new GLib.Variant('((ut)sa{sv})', [shell, id, placement]), '(as)', timeoutMs).deepUnpack();
        return {notApplied: na, ms: (GLib.get_monotonic_time() - t0) / 1000};
    } catch (e) {
        if (!(e instanceof GLib.Error) || !Gio.DBusError.is_remote_error(e))
            throw e;
        return {error: Gio.DBusError.get_remote_error(e), message: e.message,
            ms: (GLib.get_monotonic_time() - t0) / 1000};
    }
}

const V = (t, x) => new GLib.Variant(t, x);
const byId = (id) => getWindows().windows.find(w => w.id === id);
const rectOf = w => w.frame_rect.join(',');

// Logical monitors of DisplayConfig: [{connector, x, y, w, h}], sorted by x.
function monitors() {
    const [, mons, logical] = call('org.gnome.Mutter.DisplayConfig', '/org/gnome/Mutter/DisplayConfig',
        'org.gnome.Mutter.DisplayConfig', 'GetCurrentState', null,
        '(ua((ssss)a(siiddada{sv})a{sv})a(iiduba(ssss)a{sv})a{sv})').recursiveUnpack();
    return logical.map(([x, y, scale, , , specs]) => {
        const connector = specs[0][0];
        const m = mons.find(mm => mm[0][0] === connector);
        const mode = m[1].find(md => md[6]['is-current']);
        return {connector, x, y, w: Math.round(mode[1] / scale), h: Math.round(mode[2] / scale)};
    }).sort((a, b) => a.x - b.x);
}

function expectError(name, r, want) {
    check(r.error === want, `${name} -> ${want.replace(/.*\./, '')} (got ${r.error ?? 'success'}${r.message ? ': ' + r.message : ''})`);
}

function main() {
    const mons = monitors();
    info(`monitors: ${JSON.stringify(mons)}`);
    if (mons.length !== 2) {
        fail(`${mons.length} monitors, want 2 (VIRTUAL_MONITORS)`);
        return;
    }
    const [m1, m2] = mons;
    let {shell, windows} = getWindows();
    const normal = windows.filter(w => w.window_type === 'NORMAL' && w.transient_for === '');
    const a = normal.find(w => w.gtk_application_id === APP_ID);
    const b = normal.find(w => w.gtk_application_id === '');
    const dialog = windows.find(w => w.transient_for !== '');
    if (!a || !b || !dialog) {
        fail(`test windows not found: ${JSON.stringify(windows.map(w => [w.id, w.window_type, w.gtk_application_id]))}`);
        return;
    }
    info(`A=${a.id} ${rectOf(a)} on ${a.monitor[0]}; B=${b.id}; dialog=${dialog.id}`);

    // 1. Workspace on the primary monitor: a missing workspace is appended (§2.6).
    let r = place(shell, a.id, {workspace: V('i', 1)});
    sleep(500);
    let w = byId(a.id);
    check(r.notApplied?.length === 0 && w.workspace === 1, `A workspace ${w.workspace} on ${w.monitor[0]} (want 1)`);
    place(shell, a.id, {workspace: V('i', 0)});
    sleep(500);
    check(byId(a.id).workspace === 0, 'A back to workspace 0');

    // 2. AC-306b: monitor + rect relative to it.
    r = place(shell, a.id, {monitor: V('s', m2.connector), rect: V('(iiii)', [50, 60, 400, 300])});
    check(r.notApplied?.length === 0, `place A on ${m2.connector} +(50,60) 400x300: not_applied ${JSON.stringify(r.notApplied ?? r)}`);
    sleep(1500);
    w = byId(a.id);
    check(w.monitor[0] === m2.connector, `A monitor ${w.monitor[0]} (want ${m2.connector})`);
    check(rectOf(w) === [m2.x + 50, m2.y + 60, 400, 300].join(','),
        `A frame_rect ${rectOf(w)} (want ${m2.x + 50},${m2.y + 60},400,300 = monitor origin + (50,60))`);
    // Not a check of the extension: what mutter does with a workspace on a non-primary
    // monitor (org.gnome.mutter workspaces-only-on-primary).
    r = place(shell, a.id, {workspace: V('i', 1)});
    sleep(500);
    w = byId(a.id);
    info(`workspace 1 on non-primary ${m2.connector}: not_applied ${JSON.stringify(r.notApplied ?? r)}, ` +
        `workspace now ${w.workspace}, on_all_workspaces ${w.on_all_workspaces}`);

    // 3. rect with w = 0: moves, keeps the size; no monitor key: A's current monitor.
    r = place(shell, a.id, {rect: V('(iiii)', [10, 20, 0, 0])});
    sleep(500);
    w = byId(a.id);
    check(r.notApplied?.length === 0 && rectOf(w) === [m2.x + 10, m2.y + 20, 400, 300].join(','),
        `rect (10,20,0,0) relative to A's monitor: ${rectOf(w)}`);

    // 4. back to the first monitor and workspace 0.
    r = place(shell, a.id, {monitor: V('s', m1.connector), rect: V('(iiii)', [100, 120, 500, 350]),
        workspace: V('i', 0)});
    sleep(1500);
    w = byId(a.id);
    check(w.monitor[0] === m1.connector && rectOf(w) === [m1.x + 100, m1.y + 120, 500, 350].join(',') &&
        w.workspace === 0, `A back on ${m1.connector}: ${rectOf(w)} workspace ${w.workspace}`);

    // 5. state flags.
    place(shell, a.id, {minimized: V('b', true)});
    sleep(300);
    check(byId(a.id).minimized === true, 'minimized true');
    place(shell, a.id, {minimized: V('b', false), above: V('b', true)});
    sleep(300);
    w = byId(a.id);
    check(w.minimized === false && w.above === true, `unminimize + above: minimized ${w.minimized} above ${w.above}`);
    place(shell, a.id, {above: V('b', false), on_all_workspaces: V('b', true)});
    sleep(300);
    w = byId(a.id);
    check(w.above === false && w.on_all_workspaces === true, `unmake_above + stick: above ${w.above} all ${w.on_all_workspaces}`);
    place(shell, a.id, {on_all_workspaces: V('b', false)});
    sleep(300);
    check(byId(a.id).on_all_workspaces === false, 'unstick');

    // 6. activate: A then B, then B then A; focus and stacking order follow. A has a
    // modal dialog: mutter gives the focus to it when A is activated.
    const focusAndStack = () => {
        const ws = getWindows().windows;
        const f = ws.find(x => x.has_focus)?.id ?? 'none';
        const st = id => ws.find(x => x.id === id).stacking_index;
        return {focus: f === dialog.id ? a.id : f, raw: f, aAboveB: st(a.id) > st(b.id)};
    };
    place(shell, a.id, {activate: V('b', true)});
    place(shell, b.id, {activate: V('b', true)});
    sleep(300);
    let fs = focusAndStack();
    check(fs.focus === b.id && !fs.aAboveB, `activate A then B: focus ${fs.raw} (want B ${b.id}), B above A`);
    place(shell, a.id, {activate: V('b', true)});
    sleep(300);
    fs = focusAndStack();
    check(fs.focus === a.id && fs.aAboveB,
        `then A: focus ${fs.raw} (want A ${a.id} or its modal dialog ${dialog.id}), A above B`);

    // 6b. activate a window on a workspace that is not the active one: mutter switches
    // workspaces only for an activation with a real timestamp (not 0).
    place(shell, b.id, {monitor: V('s', m1.connector), workspace: V('i', 1)});
    sleep(300);
    const wsB = byId(b.id).workspace;
    place(shell, b.id, {activate: V('b', true)});
    sleep(300);
    fs = focusAndStack();
    check(wsB === 1 && fs.focus === b.id,
        `B on inactive workspace ${wsB} activated: focus ${fs.raw} (want B ${b.id})`);
    place(shell, b.id, {workspace: V('i', 0), activate: V('b', true)});
    sleep(300);
    check(byId(b.id).workspace === 0, 'B back to workspace 0');

    // 7. unknown key: not applied, returned, nothing else changes.
    const before = rectOf(byId(a.id));
    r = place(shell, a.id, {zzz_future: V('s', 'x'), aaa_future: V('i', 1)});
    check(JSON.stringify(r.notApplied) === '["aaa_future","zzz_future"]' && rectOf(byId(a.id)) === before,
        `unknown keys -> not_applied ${JSON.stringify(r.notApplied ?? r)}`);

    // 8. maximize / fullscreen: the extension calls them. Their effect did not show in
    // Spike 06's headless shell, so it is reported here, not failed (open question of
    // specs/restore, checked in a real session in T-313).
    for (const key of ['maximized', 'fullscreen']) {
        const field = key === 'maximized' ? 'maximize_flags' : 'fullscreen';
        r = place(shell, a.id, {[key]: V('b', true)});
        sleep(1000);
        const on = byId(a.id)[field];
        place(shell, a.id, {[key]: V('b', false)});
        sleep(1000);
        w = byId(a.id);
        info(`${key} true: not_applied ${JSON.stringify(r.notApplied ?? r)}, ${field} ${on}; ` +
            `false: ${field} ${w[field]}, frame_rect ${rectOf(w)}`);
    }

    // 9. errors, each once (§5.1).
    expectError('wrong shell', place([shell[0] + 1, shell[1]], a.id, {}), `${ERR}ShellChanged`);
    expectError('unknown id', place(shell, '999999999', {}), `${ERR}WindowNotFound`);
    const keep = rectOf(byId(a.id));
    expectError('monitor not connected', place(shell, a.id, {monitor: V('s', 'NOPE-9'), rect: V('(iiii)', [1, 1, 50, 50])}),
        'org.freedesktop.DBus.Error.InvalidArgs');
    expectError('workspace -1', place(shell, a.id, {workspace: V('i', -1)}), 'org.freedesktop.DBus.Error.InvalidArgs');
    expectError('rect of wrong type', place(shell, a.id, {rect: V('(ii)', [1, 2]), above: V('b', true)}),
        'org.freedesktop.DBus.Error.InvalidArgs');
    sleep(500);
    w = byId(a.id);
    check(rectOf(w) === keep && w.above === false, `InvalidArgs changed nothing: ${rectOf(w)} above ${w.above}`);
}

function ids() {
    for (const w of getWindows().windows)
        print(w.id);
}

function notShown(idsFile) {
    const [, bytes] = GLib.file_get_contents(idsFile);
    const known = new Set(new TextDecoder().decode(bytes).split('\n').filter(Boolean));
    const {shell, windows} = getWindows();
    const fresh = windows.filter(w => !known.has(w.id));
    info(`new windows: ${JSON.stringify(fresh.map(w => [w.id, w.window_type, rectOf(w), w.app_id]))}`);
    if (fresh.length !== 1) {
        fail(`${fresh.length} new windows, want 1 (the late window)`);
        return;
    }
    const late = fresh[0];
    if (late.frame_rect[2] > 0 && late.frame_rect[3] > 0)
        info('the late window already has a size: NotShown cannot be provoked this way');
    const r = place(shell, late.id, {above: V('b', true)}, 20000);
    expectError(`late window ${late.id} (${rectOf(late)})`, r, `${ERR}NotShown`);
    check(r.ms >= 4500 && r.ms <= 8000, `NotShown after ${Math.round(r.ms)} ms (want ~5000)`);
}

const [mode, arg] = system.programArgs;
switch (mode) {
case 'main': main(); break;
case 'ids': ids(); break;
case 'notshown': notShown(arg); break;
default:
    printerr('usage: place-window.js main | ids | notshown <ids-file>');
    system.exit(2);
}
system.exit(failed ? 1 : 0);
