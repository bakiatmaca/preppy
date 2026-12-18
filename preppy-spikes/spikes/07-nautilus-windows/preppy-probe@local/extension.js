// Disposable spike 07: probe. GNOME Shell 51.1 / mutter 51.2, ESM.
// Every second, one JSON line with all windows: "[Preppy Probe] {...}".
// Question: is Meta.Window.get_gtk_window_object_path() filled for Nautilus windows on Wayland?
import GLib from 'gi://GLib';
import Shell from 'gi://Shell';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

export default class PreppyProbeExtension extends Extension {
    #timer = 0;
    #last = '';

    #dump() {
        const tracker = Shell.WindowTracker.get_default();
        const wins = global.display.list_all_windows().map(w => ({
            id: String(w.get_id()),
            pid: w.get_pid(),
            app_id: tracker.get_window_app(w)?.get_id() ?? null,
            gtk_application_id: w.get_gtk_application_id(),
            gtk_window_object_path: w.get_gtk_window_object_path(),
            gtk_application_object_path: w.get_gtk_application_object_path(),
            gtk_unique_bus_name: w.get_gtk_unique_bus_name(),
            window_type: w.get_window_type(),
            transient_for: w.get_transient_for() ? String(w.get_transient_for().get_id()) : null,
            client_type: w.get_client_type(),
        }));
        const line = JSON.stringify(wins);
        if (line !== this.#last) {
            this.#last = line;
            this.getLogger().log(JSON.stringify({t: Date.now(), windows: wins}));
        }
        return GLib.SOURCE_CONTINUE;
    }

    enable() {
        this.#timer = GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, 1, () => this.#dump());
    }

    disable() {
        if (this.#timer)
            GLib.source_remove(this.#timer);
        this.#timer = 0;
        this.#last = '';
    }
}
