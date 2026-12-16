// SPDX-License-Identifier: GPL-2.0-or-later
// Spike 06: which placement calls work on GNOME Shell 51 / mutter, what frame_rect's
// origin is (global or per monitor), and when a new Wayland window can be moved.
// On enable it waits for the first window, runs the steps below on it and logs the
// window state after each one ("[spike06] ..." lines in the shell log).
import GLib from 'gi://GLib';
import Meta from 'gi://Meta';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

const L = msg => console.log(`[spike06] ${msg}`);
const now = () => global.get_current_time();

function state(w) {
    const r = w.get_frame_rect();
    let max;
    try { max = w.is_maximized ? w.is_maximized() : w.get_maximize_flags(); } catch (e) { max = `err:${e.message}`; }
    return `rect=${r.x},${r.y} ${r.width}x${r.height} mon=${w.get_monitor()} ` +
        `ws=${w.get_workspace()?.index() ?? '-'} max=${max} min=${w.minimized} ` +
        `fs=${w.is_fullscreen()} above=${w.is_above()} focus=${w.has_focus()} type=${w.get_window_type()}`;
}

function attempt(label, f) {
    try { f(); return true; } catch (e) { L(`${label} THREW ${e.message}`); return false; }
}

export default class PlacementProbe extends Extension {
    enable() {
        const n = global.display.get_n_monitors();
        for (let i = 0; i < n; i++) {
            const g = global.display.get_monitor_geometry(i);
            L(`monitor ${i} geometry=${g.x},${g.y} ${g.width}x${g.height} scale=${global.display.get_monitor_scale(i)} primary=${i === global.display.get_primary_monitor()}`);
        }
        L(`Meta.Window api: ${Object.getOwnPropertyNames(Meta.Window.prototype).filter(n => /maxim|fullscreen|tile|ready|frame_type|resizeable|allows/.test(n)).sort().join(' ')}`);
        L(`workspaces=${global.workspace_manager.n_workspaces} dynamic=${global.workspace_manager.layout_rows}`);
        this._done = false;
        this._timers = [];
        this._created = global.display.connect('window-created', (_d, w) => this._onCreated(w));
    }

    disable() {
        global.display.disconnect(this._created);
        for (const t of this._timers) GLib.source_remove(t);
        this._timers = [];
    }

    _later(ms, f) {
        const id = GLib.timeout_add(GLib.PRIORITY_DEFAULT, ms, () => {
            this._timers = this._timers.filter(t => t !== id);
            f();
            return GLib.SOURCE_REMOVE;
        });
        this._timers.push(id);
    }

    _onCreated(w) {
        if (this._done) return;
        this._done = true;
        L(`T0 window-created ${state(w)}`);
        // Timing: a move requested before the first frame (Wayland: before the client's
        // first commit) may be lost or overridden by the initial placement.
        attempt('T0 move_resize_frame(100,100,500,400)', () => w.move_resize_frame(true, 100, 100, 500, 400));
        L(`T0 after move ${state(w)}`);
        const shown = w.connect('shown', () => {
            w.disconnect(shown);
            L(`shown ${state(w)}`);
            this._later(1000, () => { L(`shown+1s ${state(w)}`); this._steps(w); });
        });
    }

    _steps(w) {
        const wm = global.workspace_manager;
        const g1 = global.display.get_monitor_geometry(Math.min(1, global.display.get_n_monitors() - 1));
        const steps = [
            ['move_frame to monitor 1 origin +50,+60 (global coords)', () => w.move_frame(true, g1.x + 50, g1.y + 60)],
            ['move_to_monitor(0)', () => w.move_to_monitor(0)],
            ['move_to_monitor(1)', () => w.move_to_monitor(1)],
            ['move_resize_frame(200,150,640,480)', () => w.move_resize_frame(true, 200, 150, 640, 480)],
            ['change_workspace_by_index(1)', () => {
                if (wm.n_workspaces < 2) wm.append_new_workspace(false, now());
                w.change_workspace_by_index(1, false);
            }],
            ['change_workspace_by_index(0)', () => w.change_workspace_by_index(0, false)],
            ['maximize()', () => { L(`can_maximize=${w.can_maximize()} resizeable=${w.resizeable} allows_resize=${w.allows_resize?.()}`); w.maximize(); }],
            ['unmaximize()', () => w.unmaximize()],
            ['make_fullscreen', () => w.make_fullscreen()],
            ['unmake_fullscreen', () => w.unmake_fullscreen()],
            ['minimize', () => w.minimize()],
            ['unminimize', () => w.unminimize()],
            ['make_above', () => w.make_above()],
            ['unmake_above', () => w.unmake_above()],
            ['activate', () => w.activate(now())],
        ];
        const next = i => {
            if (i >= steps.length) {
                L('steps done; watching client-driven changes');
                for (const prop of ['maximized-horizontally', 'fullscreen'])
                    w.connect(`notify::${prop}`, () => L(`notify::${prop} ${state(w)}`));
                return;
            }
            const [label, f] = steps[i];
            attempt(label, f);
            L(`${label} -> now   ${state(w)}`);
            this._later(1500, () => { L(`${label} -> +1500ms ${state(w)}`); next(i + 1); });
        };
        next(0);
    }
}
