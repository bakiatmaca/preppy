// Spike 04: a snapshot is disable + enable. enable() writes a single JSON line; no signal connections.
import Meta from 'gi://Meta';
import Shell from 'gi://Shell';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

const enumName = (en, v) => Object.keys(en).find(k => en[k] === v) ?? String(v);

export default class PreppySnap extends Extension {
    enable() {
        const tracker = Shell.WindowTracker.get_default();
        const windows = global.display.list_all_windows().map(w => ({
            id: String(w.get_id()),
            seq: w.get_stable_sequence(),
            pid: w.get_pid(),
            tracker_app: tracker.get_window_app(w)?.get_id() ?? null,
            gtk_app_id: w.get_gtk_application_id(),
            type: enumName(Meta.WindowType, w.get_window_type()),
            transient_for: w.get_transient_for() ? String(w.get_transient_for().get_id()) : null,
            title: w.get_title(),
        }));
        this.getLogger().log(JSON.stringify({t: Date.now(), ev: 'snapshot', windows}));
    }

    disable() {
    }
}
