// SPDX-License-Identifier: GPL-2.0-or-later
// Test caller, adapted from preppy-spikes 05-protocol-checks/caller.js. Run it with a copy
// of gjs-console (tests/lib.sh make_caller) so that /proc/<pid>/exe of the caller is the copy:
//   <copy> -m tests/caller.js [options] <dest> <object-path> <interface.method> [<args>]
// <args>     GVariant text of the parameter tuple, e.g. "('@SELF@',)". @SELF@ is replaced
//            by the caller's own unique bus name.
// Options:
//   --unlink-self      delete the copy before the call (its exe then reads "<copy> (deleted)")
//   --exit-after-send  send the call and exit without waiting for the reply
//   --exe-of-reply     the reply is (u) = a pid: also print readlink /proc/<pid>/exe
// Output, one JSON line on stdout (unique_name and self_exe always present):
//   reply:  {"reply": "<GVariant text>", "reply_exe"?: "..."}   exit 0
//   error:  {"error": "<D-Bus error name>", "message": "..."}  exit 2
//   sent:   {"sent": true}  (--exit-after-send)                exit 0
// Any other failure: message on stderr, exit 1.
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import system from 'system';

const FLAGS = ['--unlink-self', '--exit-after-send', '--exe-of-reply'];
const flags = new Set(system.programArgs.filter(a => FLAGS.includes(a)));
const pos = system.programArgs.filter(a => !FLAGS.includes(a));
if (pos.length < 3 || pos.length > 4 || pos.some(a => a.startsWith('--'))) {
    printerr('usage: caller.js [--unlink-self] [--exit-after-send] [--exe-of-reply] ' +
        '<dest> <object-path> <interface.method> [<args>]');
    system.exit(1);
}
const [dest, path, member, argsText] = pos;
const dot = member.lastIndexOf('.');
const iface = member.slice(0, dot);
const method = member.slice(dot + 1);

const conn = Gio.DBus.session;
const out = {unique_name: conn.get_unique_name()};
out.self_exe = GLib.file_read_link('/proc/self/exe');
const params = argsText === undefined ? null
    : GLib.Variant.parse(null, argsText.replaceAll('@SELF@', out.unique_name), null, null);

if (flags.has('--unlink-self'))
    GLib.unlink(out.self_exe);

if (flags.has('--exit-after-send')) {
    const msg = Gio.DBusMessage.new_method_call(dest, path, iface, method);
    if (params)
        msg.set_body(params);
    conn.send_message(msg, Gio.DBusSendMessageFlags.NONE);
    conn.flush_sync(null);
    out.sent = true;
    print(JSON.stringify(out));
    system.exit(0);
}

try {
    const reply = conn.call_sync(dest, path, iface, method, params, null,
        Gio.DBusCallFlags.NONE, 5000, null);
    out.reply = reply.print(true);
    if (flags.has('--exe-of-reply')) {
        const [pid] = reply.deepUnpack();
        out.reply_exe = GLib.file_read_link(`/proc/${pid}/exe`);
    }
} catch (e) {
    if (!(e instanceof GLib.Error) || !Gio.DBusError.is_remote_error(e))
        throw e;
    out.error = Gio.DBusError.get_remote_error(e);
    out.message = e.message;
    print(JSON.stringify(out));
    system.exit(2);
}
print(JSON.stringify(out));
