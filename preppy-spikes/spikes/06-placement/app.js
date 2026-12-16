// SPDX-License-Identifier: GPL-2.0-or-later
// Spike 06 test app: one 400x300 Gtk 4 window; runs until killed.
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import Gtk from 'gi://Gtk?version=4.0';

const app = new Gtk.Application({application_id: 'io.github.bakiatmaca.Spike06', flags: Gio.ApplicationFlags.NON_UNIQUE});
app.connect('activate', () => {
    const w = new Gtk.ApplicationWindow({application: app, title: 'spike06', default_width: 400, default_height: 300});
    w.present();
    // Client-side cross-check (after the probe's steps, ~25 s): does the window get
    // maximized / fullscreen when the client asks for it itself?
    const log = m => print(`[spike06-app] ${m} maximized=${w.maximized} fullscreened=${w.fullscreened} size=${w.get_width()}x${w.get_height()}`);
    GLib.timeout_add(GLib.PRIORITY_DEFAULT, 30000, () => { log('before maximize'); w.maximize(); return GLib.SOURCE_REMOVE; });
    GLib.timeout_add(GLib.PRIORITY_DEFAULT, 32000, () => { log('after maximize +2s'); w.unmaximize(); w.fullscreen(); return GLib.SOURCE_REMOVE; });
    GLib.timeout_add(GLib.PRIORITY_DEFAULT, 34000, () => { log('after fullscreen +2s'); return GLib.SOURCE_REMOVE; });
});
app.run([]);
