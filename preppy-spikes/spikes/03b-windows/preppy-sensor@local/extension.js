// Disposable spike 03b: sensor. GNOME Shell 51.1 / mutter 51.2, ESM.
// One JSON line per event: "[Preppy Sensor] {...}". API sources: see the sources section of RESULT.md.
import Meta from 'gi://Meta';
import Shell from 'gi://Shell';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

const enumName = (e, v) => Object.keys(e).find(k => e[k] === v) ?? String(v);

// Meta.Window notify properties (mutter 51.2 src/core/window.c obj_props)
const WINDOW_PROPS = [
    'title', 'minimized', 'maximized-horizontally', 'maximized-vertically',
    'fullscreen', 'above', 'on-all-workspaces', 'main-monitor',
    'wm-class', 'gtk-application-id', 'skip-taskbar',
];
// Meta.Window signals (window.c g_signal_new)
const WINDOW_SIGNALS = ['position-changed', 'size-changed', 'workspace-changed', 'shown', 'unmanaging'];

export default class PreppySensorExtension extends Extension {
    #display = null;
    #tracker = null;
    #monitorManager = null;
    #handlers = [];          // [object, id]
    #windowHandlers = new Map(); // MetaWindow -> [ids]

    #emit(ev, data) {
        const line = JSON.stringify({t: Date.now(), ev, ...data});
        this.getLogger().log(line);
    }

    #monitorInfo(logical) {
        if (!logical)
            return null;
        return {
            number: logical.get_number(),
            monitors: logical.get_monitors().map(m => ({
                connector: m.get_connector(),
                vendor: m.get_vendor(),
                product: m.get_product(),
                serial: m.get_serial(),
                display_name: m.get_display_name(),
                primary: m.is_primary(),
                builtin: m.is_builtin(),
                virtual: m.is_virtual(),
            })),
        };
    }

    #stackIndex(win) {
        const sorted = this.#display.sort_windows_by_stacking(this.#display.list_all_windows());
        return sorted.indexOf(win);
    }

    #describe(win) {
        const r = win.get_frame_rect();
        const app = this.#tracker.get_window_app(win);
        const ws = win.get_workspace();
        const tf = win.get_transient_for();
        return {
            id: String(win.get_id()),          // uint64 -> string (JSON safe)
            seq: win.get_stable_sequence(),
            pid: win.get_pid(),
            tracker_app: app ? app.get_id() : null,
            gtk_app_id: win.get_gtk_application_id(),
            wm_class: win.get_wm_class(),
            wm_class_instance: win.get_wm_class_instance(),
            sandboxed_app_id: win.get_sandboxed_app_id(),
            type: enumName(Meta.WindowType, win.get_window_type()),
            transient_for: tf ? String(tf.get_id()) : null,
            client: enumName(Meta.WindowClientType, win.get_client_type()),
            startup_id: win.get_startup_id(),
            title: win.get_title(),
            rect: {x: r.x, y: r.y, w: r.width, h: r.height},
            monitor: win.get_monitor(),
            main_monitor: this.#monitorInfo(win.main_monitor),
            workspace: ws ? ws.index() : null,
            on_all_workspaces: win.is_on_all_workspaces(),
            maximized: win.is_maximized(),
            maximize_flags: win.get_maximize_flags(),
            fullscreen: win.is_fullscreen(),
            minimized: win.minimized,
            above: win.is_above(),
            focus: win.has_focus(),
            skip_taskbar: win.is_skip_taskbar(),
            override_redirect: win.is_override_redirect(),
            stack: this.#stackIndex(win),
        };
    }

    #track(win) {
        if (this.#windowHandlers.has(win))
            return;
        const ids = [];
        for (const p of WINDOW_PROPS)
            ids.push(win.connect(`notify::${p}`, () => this.#emit(`notify:${p}`, {win: this.#describe(win)})));
        for (const s of WINDOW_SIGNALS) {
            ids.push(win.connect(s, () => {
                if (s === 'unmanaging')
                    this.#emit('unmanaging', {win: this.#describe(win)});
                else
                    this.#emit(s, {win: this.#describe(win)});
            }));
        }
        ids.push(win.connect('unmanaged', () => {
            this.#emit('unmanaged', {id: String(win.get_id())});
            this.#untrack(win);
        }));
        this.#windowHandlers.set(win, ids);
    }

    #untrack(win) {
        const ids = this.#windowHandlers.get(win);
        if (!ids)
            return;
        ids.forEach(id => win.disconnect(id));
        this.#windowHandlers.delete(win);
    }

    #monitorsSnapshot() {
        return this.#monitorManager.get_monitors().map(m => ({
            connector: m.get_connector(),
            vendor: m.get_vendor(),
            product: m.get_product(),
            serial: m.get_serial(),
            display_name: m.get_display_name(),
            primary: m.is_primary(),
            builtin: m.is_builtin(),
            virtual: m.is_virtual(),
            active: m.is_active(),
        }));
    }

    #logicalSnapshot() {
        return this.#monitorManager.get_logical_monitors().map(l => {
            const n = l.get_number();
            const g = this.#display.get_monitor_geometry(n);
            return {
                number: n,
                rect: {x: g.x, y: g.y, w: g.width, h: g.height},
                scale: this.#display.get_monitor_scale(n),
                connectors: l.get_monitors().map(m => m.get_connector()),
            };
        });
    }

    #on(obj, signal, fn) {
        this.#handlers.push([obj, obj.connect(signal, fn)]);
    }

    enable() {
        this.#display = global.display;
        this.#tracker = Shell.WindowTracker.get_default();
        this.#monitorManager = global.backend.get_monitor_manager();

        this.#emit('enable', {monitors: this.#monitorsSnapshot(), logical: this.#logicalSnapshot()});

        this.#on(this.#display, 'window-created', (_d, win) => {
            this.#track(win);
            this.#emit('window-created', {win: this.#describe(win)});
        });
        this.#on(this.#display, 'notify::focus-window', () => {
            const w = this.#display.get_focus_window();
            this.#emit('focus-window', {id: w ? String(w.get_id()) : null});
        });
        this.#on(this.#display, 'restacked', () => {
            const sorted = this.#display.sort_windows_by_stacking(this.#display.list_all_windows());
            this.#emit('restacked', {stack: sorted.map(w => String(w.get_id()))});
        });
        this.#on(this.#display, 'window-entered-monitor', (_d, n, win) =>
            this.#emit('window-entered-monitor', {monitor: n, id: String(win.get_id())}));
        this.#on(this.#display, 'window-left-monitor', (_d, n, win) =>
            this.#emit('window-left-monitor', {monitor: n, id: String(win.get_id())}));
        this.#on(this.#monitorManager, 'monitors-changed', () =>
            this.#emit('monitors-changed', {monitors: this.#monitorsSnapshot(), logical: this.#logicalSnapshot()}));
        this.#on(this.#tracker, 'tracked-windows-changed', () => this.#emit('tracked-windows-changed', {}));

        for (const win of this.#display.list_all_windows()) {
            this.#track(win);
            this.#emit('existing', {win: this.#describe(win)});
        }
    }

    disable() {
        this.#handlers.forEach(([obj, id]) => obj.disconnect(id));
        this.#handlers = [];
        for (const win of [...this.#windowHandlers.keys()])
            this.#untrack(win);
        this.#emit('disable', {});
        this.#display = this.#tracker = this.#monitorManager = null;
    }
}
