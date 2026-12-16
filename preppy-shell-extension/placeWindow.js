// SPDX-License-Identifier: GPL-2.0-or-later
// PlaceWindow (docs/protocol.md §2.6, extension 1.1) on mutter 51.2 / gnome-shell 51.1.
// The pure checks and the order are in placement.js; this file talks to mutter.
//
// Meta API (checked against Meta-51.typelib on the test VM and the mutter 51.2 source):
//   Meta.Window: move_to_monitor(i), move_frame(user_op, x, y),
//     move_resize_frame(user_op, x, y, w, h), change_workspace_by_index(i, append),
//     stick(), unstick(), maximize(), unmaximize() (no arguments in 51, Spike 06),
//     make_fullscreen(), unmake_fullscreen(), minimize(), unminimize(), make_above(),
//     unmake_above(), activate(time), can_maximize(), can_minimize(), allows_move(),
//     allows_resize(); signals "shown", "unmanaging"; property "mapped".
//   Meta.MonitorManager.get_monitor_for_connector(c): the logical monitor number of an
//     active monitor with that connector, -1 otherwise (backends/meta-monitor-manager.c
//     L4289-L4308); the same number as Meta.Display.get_monitor_geometry(i).
//   Meta.WorkspaceManager: get_n_workspaces(), append_new_workspace(activate, time).
//   Meta.Display.get_current_time_roundtrip().
import GLib from 'gi://GLib';
import Meta from 'gi://Meta';

import {parsePlacement, planSteps, STEP_KEY, globalRect, isReady, isPlaceable, InvalidArgs} from './placement.js';

export {InvalidArgs};

// Wait at most this long for a window that has not been shown (§2.6).
export const SHOWN_TIMEOUT_MS = 5000;

// Errors of §5.1 that are not InvalidArgs; the message is for the daemon's log.
export class PlaceError extends Error {
    constructor(name, message) {
        super(message);
        this.dbusName = name;
    }
}

const ERR = 'org.gnome.Shell.Extensions.Preppy1.Error.';
export const WINDOW_NOT_FOUND = `${ERR}WindowNotFound`;
export const NOT_SHOWN = `${ERR}NotShown`;
export const SHELL_CHANGED = `${ERR}ShellChanged`;

// entries(dict): [key, type, value] triples of an a{sv} GLib.Variant.
export function entries(dict) {
    const out = [];
    for (let i = 0; i < dict.n_children(); i++) {
        const e = dict.get_child_value(i);
        const key = e.get_child_value(0).get_string()[0];
        const v = e.get_child_value(1).get_variant();
        out.push([key, v.get_type_string(), v.recursiveUnpack()]);
    }
    return out;
}

const WINDOW_TYPE_NAMES = new Map(Object.entries(Meta.WindowType)
    .filter(([, v]) => typeof v === 'number').map(([k, v]) => [v, k]));

// Only application windows can be placed (placement.js isPlaceable, security audit F-10);
// any other window is "not found".
function findWindow(id) {
    const win = global.display.list_all_windows().find(w => String(w.get_id()) === id) ?? null;
    if (win && !isPlaceable(win.is_override_redirect(), WINDOW_TYPE_NAMES.get(win.get_window_type())))
        return null;
    return win;
}

// Waits for a window to be shown. Each pending wait is in `pending` (a Set of cancel
// functions) so that disable() can end them synchronously.
function waitShown(win, pending) {
    return new Promise((resolve, reject) => {
        let timer = 0;
        const ids = [];
        const done = f => {
            if (timer)
                GLib.source_remove(timer);
            timer = 0;
            for (const id of ids)
                win.disconnect(id);
            ids.length = 0;
            pending.delete(cancel);
            f();
        };
        const cancel = () => done(() => reject(new Error('extension disabled while waiting')));
        const check = () => {
            const r = win.get_frame_rect();
            if (isReady(win.mapped, r.width, r.height))
                done(resolve);
        };
        ids.push(win.connect('shown', () => done(resolve)));
        ids.push(win.connect('notify::mapped', check));
        ids.push(win.connect('size-changed', check));
        ids.push(win.connect('unmanaging', () =>
            done(() => reject(new PlaceError(WINDOW_NOT_FOUND, 'window closed while waiting')))));
        timer = GLib.timeout_add(GLib.PRIORITY_DEFAULT, SHOWN_TIMEOUT_MS, () => {
            timer = 0;
            done(() => reject(new PlaceError(NOT_SHOWN, `not shown within ${SHOWN_TIMEOUT_MS} ms`)));
            return GLib.SOURCE_REMOVE;
        });
        pending.add(cancel);
    });
}

// placeWindow(id, dict, pending, disabled) → not_applied (sorted). disabled() is true
// once the extension was disabled (security audit F-06). Throws InvalidArgs or
// PlaceError; any other exception means an unexpected failure. The shell identity is
// checked by the caller before this.
export async function placeWindow(id, dict, pending, disabled = () => false) {
    // Everything that can refuse the whole placement is checked before any change.
    const {placement: p, unknown} = parsePlacement(entries(dict));
    let monitor = -1;
    if ('monitor' in p) {
        monitor = global.backend.get_monitor_manager().get_monitor_for_connector(p.monitor);
        if (monitor < 0)
            throw new InvalidArgs(`monitor ${p.monitor} is not connected`);
    }
    let win = findWindow(id);
    if (!win)
        throw new PlaceError(WINDOW_NOT_FOUND, `no window ${id}`);
    const r = win.get_frame_rect();
    if (!isReady(win.mapped, r.width, r.height)) {
        await waitShown(win, pending);
        // disable() cancels the wait, but check anyway: nothing changes after disable().
        if (disabled())
            throw new Error('extension disabled while waiting');
        win = findWindow(id);
        if (!win)
            throw new PlaceError(WINDOW_NOT_FOUND, `window ${id} closed`);
        // The monitor may have gone while waiting.
        if ('monitor' in p) {
            monitor = global.backend.get_monitor_manager().get_monitor_for_connector(p.monitor);
            if (monitor < 0)
                throw new InvalidArgs(`monitor ${p.monitor} is not connected`);
        }
    }

    const notApplied = new Set(unknown);
    // A real timestamp: global.get_current_time() is 0 outside an event handler (a D-Bus
    // call), and mutter does not switch workspaces for an activation at time 0: the window
    // only demands attention (meta_window_activate_full, core/window.c L3974-L4007).
    // Without an X11 display the roundtrip time is the monotonic clock in ms
    // (core/display.c L1208-L1219), the clock of last_user_time.
    const now = () => global.display.get_current_time_roundtrip();
    const wm = global.workspace_manager;
    for (const step of planSteps(p)) {
        switch (step) {
        case 'unminimize': win.unminimize(); break;
        case 'workspace':
            while (wm.get_n_workspaces() <= p.workspace)
                wm.append_new_workspace(false, now());
            win.change_workspace_by_index(p.workspace, false);
            break;
        case 'stick': win.stick(); break;
        case 'unstick': win.unstick(); break;
        case 'unmaximize': win.unmaximize(); break;
        case 'unmake_fullscreen': win.unmake_fullscreen(); break;
        case 'monitor': win.move_to_monitor(monitor); break;
        case 'rect': {
            if (!win.allows_move()) {
                notApplied.add('rect');
                break;
            }
            const origin = global.display.get_monitor_geometry(monitor >= 0 ? monitor : win.get_monitor());
            const [x, y, w, h] = globalRect(p.rect, origin);
            if (w > 0 && h > 0 && win.allows_resize()) {
                win.move_resize_frame(true, x, y, w, h);
            } else {
                if (w > 0 && h > 0)
                    notApplied.add('rect'); // moved, not resized
                win.move_frame(true, x, y);
            }
            break;
        }
        case 'maximize':
            if (win.can_maximize())
                win.maximize();
            else
                notApplied.add(STEP_KEY[step]);
            break;
        case 'make_fullscreen': win.make_fullscreen(); break;
        case 'make_above': win.make_above(); break;
        case 'unmake_above': win.unmake_above(); break;
        case 'minimize':
            if (win.can_minimize())
                win.minimize();
            else
                notApplied.add(STEP_KEY[step]);
            break;
        case 'activate': win.activate(now()); break;
        default: throw new Error(`unknown step ${step}`);
        }
    }
    return [...notApplied].sort();
}
