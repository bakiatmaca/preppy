// SPDX-License-Identifier: GPL-2.0-or-later
// Test variant (T-041), installed only into the nested XDG_DATA_HOME by
// tools/nested-test.sh EXT_SRC=tests/ext-out-of-date. metadata.json lists only
// shell-version "50", so gnome-shell 51 never loads this file and keeps the extension
// OUT_OF_DATE (js/ui/extensionSystem.js loadExtension, _isOutOfDate). It exists so the
// variant differs from a working extension only in metadata.json.
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

export default class PreppyOutOfDateVariant extends Extension {
    enable() {
    }

    disable() {
    }
}
