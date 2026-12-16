// SPDX-License-Identifier: GPL-2.0-or-later
// Spike 05 probe, GNOME Shell 51.1, ESM. Not product code.
//
// Exports org.gnome.Shell.Extensions.PreppyProbe1 at /org/gnome/Shell/Extensions/PreppyProbe
// on the shell's own session connection (Gio.DBus.session; owner of org.gnome.Shell,
// src/main.c L86-L131). Owns no bus name.
//   WhoAmI() -> a{sv}: caller unique name, pid (GetConnectionUnixProcessID, async; pattern of
//                      js/dbusServices/notifications/notificationDaemon.js L149-L163),
//                      /proc/<pid>/exe raw and with " (deleted)" stripped, caller starttime,
//                      shell pid/starttime (/proc/self/stat), PREPPY_DEV_DAEMON from the shell env.
//   Rects()  -> (aa{sv}, aa{sv}): frame/buffer rect, monitor, maximize flags, work area per
//                      window; geometry and scale per monitor. No titles.
//   Deny()   -> always org.freedesktop.DBus.Error.AccessDenied (client-side error name check).
//   Version  (u, read): logs every read so the log shows a getter has no invocation/sender.
// The probe checks nothing: it only reports. Promisified DBusConnection.call comes from
// js/ui/environment.js L29.
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

const IFACE = `<node>
  <interface name="org.gnome.Shell.Extensions.PreppyProbe1">
    <method name="WhoAmI"><arg type="a{sv}" direction="out" name="info"/></method>
    <method name="Rects">
      <arg type="aa{sv}" direction="out" name="windows"/>
      <arg type="aa{sv}" direction="out" name="monitors"/>
    </method>
    <method name="Deny"/>
    <property name="Version" type="u" access="read"/>
  </interface>
</node>`;
const PATH = '/org/gnome/Shell/Extensions/PreppyProbe';
const DELETED = ' (deleted)';

function readText(path) {
    const [, bytes] = GLib.file_get_contents(path);
    return new TextDecoder().decode(bytes);
}

// /proc/<pid>/stat: comm (field 2) may contain spaces and ')', so split after the last ')'.
// After it, rest[0] is field 3, so field 22 (starttime) is rest[19].
function statInfo(path) {
    const text = readText(path);
    const rest = text.slice(text.lastIndexOf(')') + 2).split(' ');
    return {pid: Number(text.split(' ')[0]), starttime: rest[19]};
}

const v = {
    s: x => new GLib.Variant('s', String(x)),
    u: x => new GLib.Variant('u', x),
    i: x => new GLib.Variant('i', x),
    d: x => new GLib.Variant('d', x),
    b: x => new GLib.Variant('b', x),
};
const rect = r => new GLib.Variant('(iiii)', [r.x, r.y, r.width, r.height]);

class Probe {
    constructor(log) {
        this._log = log;
    }

    get Version() {
        this._log('Version read (getter has no invocation)');
        return 1;
    }

    DenyAsync(params, invocation) {
        invocation.return_dbus_error('org.freedesktop.DBus.Error.AccessDenied',
            'Deny is always denied');
    }

    async WhoAmIAsync(params, invocation) {
        const out = {};
        const sender = invocation.get_sender();
        out.sender = v.s(sender);
        try {
            const self = statInfo('/proc/self/stat');
            out.shell_pid = v.u(self.pid);
            out.shell_starttime = v.s(self.starttime);
            out.shell_unique_name = v.s(Gio.DBus.session.get_unique_name());
            const [owner] = (await Gio.DBus.session.call('org.freedesktop.DBus',
                '/org/freedesktop/DBus', 'org.freedesktop.DBus', 'GetNameOwner',
                new GLib.Variant('(s)', ['org.gnome.Shell']), new GLib.VariantType('(s)'),
                Gio.DBusCallFlags.NONE, -1, null)).deepUnpack();
            out.org_gnome_shell_owner = v.s(owner);
            out.dev_daemon_env = v.s(GLib.getenv('PREPPY_DEV_DAEMON') ?? '<unset>');

            const [pid] = (await Gio.DBus.session.call('org.freedesktop.DBus',
                '/org/freedesktop/DBus', 'org.freedesktop.DBus', 'GetConnectionUnixProcessID',
                new GLib.Variant('(s)', [sender]), new GLib.VariantType('(u)'),
                Gio.DBusCallFlags.NONE, -1, null)).deepUnpack();
            out.caller_pid = v.u(pid);
            const exe = GLib.file_read_link(`/proc/${pid}/exe`);
            out.caller_exe_raw = v.s(exe);
            out.caller_exe = v.s(exe.endsWith(DELETED) ? exe.slice(0, -DELETED.length) : exe);
            out.caller_starttime = v.s(statInfo(`/proc/${pid}/stat`).starttime);
        } catch (e) {
            out.error = v.s(`${e.constructor.name}: ${e.message}`);
        }
        this._log(`WhoAmI ${JSON.stringify(Object.fromEntries(
            Object.entries(out).map(([k, x]) => [k, x.deepUnpack()])))}`);
        invocation.return_value(new GLib.Variant('(a{sv})', [out]));
    }

    RectsAsync(params, invocation) {
        const display = global.display;
        const windows = display.list_all_windows().map(w => ({
            id: v.s(w.get_id()),
            wm_class: v.s(w.get_wm_class() ?? ''),
            type: v.u(w.get_window_type()),
            client_type: v.u(w.get_client_type()),
            monitor: v.i(w.get_monitor()),
            maximize_flags: v.u(w.get_maximize_flags()),
            fullscreen: v.b(w.is_fullscreen()),
            frame_rect: rect(w.get_frame_rect()),
            buffer_rect: rect(w.get_buffer_rect()),
            work_area: rect(w.get_work_area_current_monitor()),
        }));
        const monitors = [];
        for (let i = 0; i < display.get_n_monitors(); i++) {
            monitors.push({
                index: v.i(i),
                geometry: rect(display.get_monitor_geometry(i)),
                scale: v.d(display.get_monitor_scale(i)),
            });
        }
        const json = x => JSON.stringify(x.map(o => Object.fromEntries(
            Object.entries(o).map(([k, y]) => [k, y.deepUnpack()]))));
        this._log(`Rects windows=${json(windows)} monitors=${json(monitors)}`);
        invocation.return_value(new GLib.Variant('(aa{sv}aa{sv})', [windows, monitors]));
    }
}

export default class ProbeExtension extends Extension {
    enable() {
        const logger = this.getLogger();
        const log = m => logger.log(m);
        this._impl = Gio.DBusExportedObject.wrapJSObject(IFACE, new Probe(log));
        this._impl.export(Gio.DBus.session, PATH);
        log(`enable exported ${PATH} on ${Gio.DBus.session.get_unique_name()}`);
    }

    // Synchronous (js/ui/extensionSystem.js _callExtensionDisable).
    disable() {
        this._impl?.unexport();
        this._impl = null;
        this.getLogger().log('disable unexported');
    }
}
