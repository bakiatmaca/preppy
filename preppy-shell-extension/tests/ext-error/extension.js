// SPDX-License-Identifier: GPL-2.0-or-later
// Test variant (T-041), installed only into the nested XDG_DATA_HOME by
// tools/nested-test.sh EXT_SRC=tests/ext-error. enable() throws, so gnome-shell 50 and 51 put
// the extension in the ERROR state with the error text (js/ui/extensionSystem.js
// _callExtensionEnable -> logExtensionError: extension.error = formatError(e)).
// Preppy1 is never exported.
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

export default class PreppyErrorVariant extends Extension {
    enable() {
        throw new Error('PREPPY-TEST-ERROR');
    }

    disable() {
    }
}
