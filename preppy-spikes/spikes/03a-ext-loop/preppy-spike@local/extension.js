// Disposable spike 03a. GNOME Shell 51.1, ESM.
// Base class: js/extensions/extension.js (Extension), logger: js/extensions/sharedInternals.js (getLogger)
// Window list: mutter 51.2 meta_display_list_all_windows (src/core/display.c)
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

export default class PreppySpikeExtension extends Extension {
    #log(phase) {
        const n = global.display.list_all_windows().length;
        this.getLogger().log(`${phase} windows=${n}`);
    }

    enable() {
        this.#log('enable');
    }

    // GNOME 51: disable() must not be async (extensionSystem.js _callExtensionDisable)
    disable() {
        this.#log('disable');
    }
}
