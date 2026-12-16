// SPDX-License-Identifier: GPL-2.0-or-later
// Test app for restore T-302 (PlaceWindow NotShown): a Gtk 4 window that mutter knows
// but that is not shown for a while.
//   gjs -m tests/apps/late-window.js <ready-file> <block-ms>
// On Wayland the MetaWindow exists from xdg_surface.get_toplevel, before the first
// buffer and before "shown" (Spike 04). GDK's frame clock stays frozen until mutter's
// first configure, so the first "before-paint" comes after mutter knows the window and
// before any buffer is attached. There this app writes <ready-file> and blocks its main
// loop for <block-ms>: mutter does not show the window in that time. (GtkWidget::map is
// too early: it runs before the toplevel requests are flushed to mutter.)
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import Gtk from 'gi://Gtk?version=4.0';
import system from 'system';

const [readyFile, blockArg] = system.programArgs;
const blockMs = Number(blockArg);
if (!readyFile || !Number.isInteger(blockMs) || blockMs <= 0) {
    printerr('usage: late-window.js <ready-file> <block-ms>');
    system.exit(1);
}
let win;
const app = new Gtk.Application({
    application_id: 'io.github.bakiatmaca.PreppyTestLate',
    flags: Gio.ApplicationFlags.NON_UNIQUE,
});
app.connect('activate', () => {
    win = new Gtk.ApplicationWindow({application: app, title: 'preppy-test-late',
        default_width: 300, default_height: 200});
    win.connect('realize', () => {
        const clock = win.get_frame_clock();
        const id = clock.connect('before-paint', () => {
            clock.disconnect(id);
            GLib.file_set_contents(readyFile, 'ready\n');
            GLib.usleep(blockMs * 1000);
        });
    });
    win.present();
});
app.run([]);
