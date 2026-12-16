// SPDX-License-Identifier: GPL-2.0-or-later
// Test app for T-036 (Gtk 4, gjs): opens windows with known properties in the nested shell.
//   gjs -m tests/apps/windows.js <N> <ready-file>
// Windows (N NORMAL + 1 dialog = N+1):
//   N-1 Gtk.ApplicationWindow; the first one is titled PREPPY-SECRET-TOKEN;
//   1 Gtk.Window without a Gtk.Application (gtk_application_id null);
//   1 modal Gtk.Window transient for the first application window.
// Writes <ready-file> once all windows are presented (plus a short delay for mapping).
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import Gtk from 'gi://Gtk?version=4.0';
import system from 'system';

const [nArg, readyFile] = system.programArgs;
const N = Number(nArg);
if (!Number.isInteger(N) || N < 2 || !readyFile) {
    printerr('usage: windows.js <N >= 2> <ready-file>');
    system.exit(1);
}
const APP_ID = 'io.github.bakiatmaca.PreppyTestWindows';
const keep = [];

const app = new Gtk.Application({
    application_id: APP_ID,
    flags: Gio.ApplicationFlags.NON_UNIQUE,
});
app.connect('activate', () => {
    for (let i = 0; i < N - 1; i++) {
        const w = new Gtk.ApplicationWindow({
            application: app,
            title: i === 0 ? 'PREPPY-SECRET-TOKEN' : `preppy-test-${i}`,
            default_width: 320,
            default_height: 200,
        });
        w.present();
        keep.push(w);
    }
    const plain = new Gtk.Window({title: 'preppy-test-plain', default_width: 320, default_height: 200});
    plain.present();
    keep.push(plain);
    const dialog = new Gtk.Window({
        application: app,
        title: 'preppy-test-dialog',
        modal: true,
        transient_for: keep[0],
        default_width: 240,
        default_height: 120,
    });
    dialog.present();
    keep.push(dialog);
    GLib.timeout_add(GLib.PRIORITY_DEFAULT, 1500, () => {
        GLib.file_set_contents(readyFile, 'ready\n');
        return GLib.SOURCE_REMOVE;
    });
});
app.run([]);
