// SPDX-License-Identifier: GPL-2.0-or-later
// Spike 05 caller. Run with a *copy* of gjs-console so /proc/self/exe is the copy:
//   <copy> -m caller.js [--unlink-self]
// --unlink-self deletes the copy first, so the probe should see "<copy> (deleted)".
// Prints the probe's WhoAmI reply as JSON.
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import system from 'system';

const exe = GLib.file_read_link('/proc/self/exe');
if (system.programArgs.includes('--unlink-self'))
    GLib.unlink(exe);
const reply = Gio.DBus.session.call_sync('org.gnome.Shell',
    '/org/gnome/Shell/Extensions/PreppyProbe', 'org.gnome.Shell.Extensions.PreppyProbe1',
    'WhoAmI', null, new GLib.VariantType('(a{sv})'), Gio.DBusCallFlags.NONE, 5000, null);
const [info] = reply.recursiveUnpack();
print(JSON.stringify({self_exe_before_call: exe, self_pid: Number(
    new TextDecoder().decode(GLib.file_get_contents('/proc/self/stat')[1]).split(' ')[0]),
reply: info}));
