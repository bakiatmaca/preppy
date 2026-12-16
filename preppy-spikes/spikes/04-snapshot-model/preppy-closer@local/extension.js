// Spike 04 test helper: no input in the nested headless shell, so one window is closed through the close-button path.
import Meta from 'gi://Meta';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

export default class PreppyCloser extends Extension {
    enable() {
        const target = global.display.list_all_windows()
            .filter(w => w.get_gtk_application_id() === 'org.gnome.TextEditor' &&
                         w.get_window_type() === Meta.WindowType.NORMAL)
            .sort((a, b) => a.get_stable_sequence() - b.get_stable_sequence())[0];
        if (!target) {
            this.getLogger().log(JSON.stringify({t: Date.now(), ev: 'close', target: null}));
            return;
        }
        this.getLogger().log(JSON.stringify({t: Date.now(), ev: 'close',
            target: {id: String(target.get_id()), seq: target.get_stable_sequence(), pid: target.get_pid()}}));
        target.delete(global.get_current_time());
    }

    disable() {
    }
}
