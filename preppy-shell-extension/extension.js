// SPDX-License-Identifier: GPL-2.0-or-later
// GNOME Shell 51.1, ESM.
// Base class: js/extensions/extension.js (Extension extends ExtensionBase).
// Logger: ExtensionBase.getLogger() (js/extensions/sharedInternals.js); console.log
// prefixes lines with "[<metadata.name>]" and logs at MESSAGE level.
//
// PlaceWindow (v1.1): placeWindow.js, placement.js.
// Publishes org.gnome.Shell.Extensions.Preppy1 (docs/protocol.md §2) at
// /org/gnome/Shell/Extensions/Preppy on gnome-shell's own session connection
// (Gio.DBus.session, owner of org.gnome.Shell: gnome-shell src/main.c L86-L131).
// No bus name is owned and no signal is emitted (FR-101, FR-107).
// gjs 1.90.2 modules/core/overrides/Gio.js:
//   L437-L455 wrapJSObject: DBusNodeInfo from XML, first interface, GjsDBusImplementation
//             (a GDBusInterfaceSkeleton: export(connection, path) / unexport());
//   L392-L418 a method `<Name>Async(params, invocation)` is called when `<Name>` is absent;
//   L421-L430 property getter gets no invocation, so Version reads cannot be checked (FR-103).
// Caller check (FR-102, protocol.md §2.2): async GetConnectionUnixProcessID through the
// promisified Gio.DBusConnection.prototype.call (gnome-shell js/ui/environment.js L29;
// pattern: js/dbusServices/notifications/notificationDaemon.js L149-L163).
// Window fields (protocol.md §2.3), mutter 51.2 / gnome-shell 51.1:
//   display.list_all_windows(): all windows incl. override-redirect, no order (core/display.c L1815-L1822);
//   display.sort_windows_by_stacking(list): lowest to highest (core/display.c L2115-L2133);
//   win.main_monitor: Meta.LogicalMonitor (core/window.c L709-L712); its get_monitors()[0]
//   is a Meta.Monitor with get_connector/vendor/product/serial (backends/meta-monitor.c L575-L650);
//   Shell.WindowTracker.get_window_app() may return NULL (src/shell-window-tracker.c L702-L712).
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
import Meta from 'gi://Meta';
import Shell from 'gi://Shell';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

import {trimDeleted, isAllowed, FIXED_PATHS, processState, identityProblem} from './callerCheck.js';
import {placeWindow, PlaceError, InvalidArgs, SHELL_CHANGED} from './placeWindow.js';

// docs/protocol.md §2.1, verbatim.
const INTERFACE_XML = `<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd">
<node>
  <!--
    org.gnome.Shell.Extensions.Preppy1
    Published by the Preppy GNOME Shell extension on gnome-shell's own session
    connection (destination org.gnome.Shell). No signals. GetWindows reads;
    PlaceWindow (v1.1) changes one window. v1.2 (Version 2) adds the
    gtk_window_object_path key to the GetWindows record.
    Callers other than preppyd get org.freedesktop.DBus.Error.AccessDenied on
    every method. The Version property is readable by anyone.
  -->
  <interface name="org.gnome.Shell.Extensions.Preppy1">
    <!--
      GetWindows:
      @shell: (pid, starttime) of the gnome-shell process that produced @windows.
              starttime is field 22 of /proc/<pid>/stat (clock ticks since boot).
      @windows: one a{sv} per window returned by global.display.list_all_windows(),
                unfiltered and in no particular order. Keys: see section 2.3.
    -->
    <method name="GetWindows">
      <arg name="shell" type="(ut)" direction="out"/>
      <arg name="windows" type="aa{sv}" direction="out"/>
    </method>
    <!--
      PlaceWindow (v1.1, Version 1): moves one window to the requested place and state.
      @shell: (pid, starttime) the caller got from GetWindows. If it is not this
              gnome-shell process, the call fails with ShellChanged.
      @id: the window's id from GetWindows (section 2.3).
      @placement: what to change; every key is optional, an absent key means
                  "leave as it is". Keys: see section 2.6.
      @not_applied: keys of @placement that were not applied (unknown key, or the
                    window does not allow it, e.g. can_maximize() is false).
      The reply comes after the window has been shown and the calls were made.
      Size and position changes are asynchronous (client acknowledgement): the
      caller checks the result with GetWindows.
    -->
    <method name="PlaceWindow">
      <arg name="shell" type="(ut)" direction="in"/>
      <arg name="id" type="s" direction="in"/>
      <arg name="placement" type="a{sv}" direction="in"/>
      <arg name="not_applied" type="as" direction="out"/>
    </method>
    <!-- Minor version of this interface. The major version is the "1" in the name. -->
    <property name="Version" type="u" access="read"/>
  </interface>
</node>`;

const OBJECT_PATH = '/org/gnome/Shell/Extensions/Preppy';
// Minor version of Preppy1 (docs/protocol.md §2.3, §4: 1 = v1.1, PlaceWindow;
// 2 = v1.2, gtk_window_object_path in the window record).
const VERSION = 2;
const ACCESS_DENIED = 'org.freedesktop.DBus.Error.AccessDenied';
const FAILED = 'org.freedesktop.DBus.Error.Failed';
const INVALID_ARGS = 'org.freedesktop.DBus.Error.InvalidArgs';

// FR-102 steps 1-4. Returns null for an allowed caller, otherwise the reason for denial.
// Never throws: a caller that exits during the call makes step 1 or 2 fail (AC-102c).
async function callerDenied(sender) {
    if (!sender)
        return 'no sender';
    let pid;
    try {
        const reply = await Gio.DBus.session.call('org.freedesktop.DBus',
            '/org/freedesktop/DBus', 'org.freedesktop.DBus', 'GetConnectionUnixProcessID',
            new GLib.Variant('(s)', [sender]), new GLib.VariantType('(u)'),
            Gio.DBusCallFlags.NONE, -1, null);
        [pid] = reply.deepUnpack();
    } catch (e) {
        return `pid of ${sender} unavailable: ${e.message}`;
    }
    let exe;
    try {
        exe = trimDeleted(GLib.file_read_link(`/proc/${pid}/exe`));
    } catch (e) {
        return `cannot read /proc/${pid}/exe of ${sender}: ${e.message}`;
    }
    // Read on every call from the shell's own environment; no GSettings (FR-102). Only a
    // headless (nested test) shell honours it (security audit F-09).
    if (!isAllowed(exe, devEnv('PREPPY_DEV_DAEMON')))
        return `exe not allowed: ${exe} (pid ${pid}, ${sender})`;
    // Step 6 of docs/protocol.md §2.2 (security audit F-01, F-02): the exe path alone can be faked.
    const problem = identityProblem({
        ourNs: readLink('/proc/self/ns/mnt'),
        theirNs: readLink(`/proc/${pid}/ns/mnt`),
        state: processState(readText(`/proc/${pid}/stat`)),
        devCaller: !FIXED_PATHS.includes(exe),
        ownsName: await nameOwner(DAEMON_BUS_NAME) === sender,
    });
    if (problem !== null)
        return `${problem}: ${exe} (pid ${pid}, ${sender})`;
    return null;
}

const DAEMON_BUS_NAME = 'io.github.bakiatmaca.Preppy';

// A development or test variable of the shell environment, or null. Honoured only in a
// headless shell (the nested test shell of K11, `gnome-shell --headless`): a variable
// left in a real session (environment.d) must not trust a user-writable binary
// (security audit F-09) or log window data (F-11). meta_backend_is_headless,
// mutter 51.2 src/backends/native/meta-backend-native.c L380.
function devEnv(name) {
    return global.backend.is_headless() ? GLib.getenv(name) : null;
}

function readLink(path) {
    try {
        return GLib.file_read_link(path);
    } catch {
        return '';
    }
}

function readText(path) {
    try {
        const [, bytes] = GLib.file_get_contents(path);
        return new TextDecoder().decode(bytes);
    } catch {
        return '';
    }
}

// The unique name owning name, or '' when it has no owner or the query fails.
async function nameOwner(name) {
    try {
        const reply = await Gio.DBus.session.call('org.freedesktop.DBus',
            '/org/freedesktop/DBus', 'org.freedesktop.DBus', 'GetNameOwner',
            new GLib.Variant('(s)', [name]), new GLib.VariantType('(s)'),
            Gio.DBusCallFlags.NONE, -1, null);
        return reply.deepUnpack()[0];
    } catch {
        return '';
    }
}

// Enum value -> name without prefix (META_WINDOW_NORMAL -> "NORMAL"), from the GI enum objects.
const enumNames = e => new Map(Object.entries(e).filter(([, v]) => typeof v === 'number')
    .map(([k, v]) => [v, k]));
const WINDOW_TYPE_NAMES = enumNames(Meta.WindowType);
const CLIENT_TYPE_NAMES = enumNames(Meta.WindowClientType);

function enumName(names, value, what) {
    const name = names.get(value);
    if (name === undefined)
        throw new Error(`unknown ${what} ${value}`);
    return name;
}

// (pid, starttime) of this gnome-shell process: /proc/self/stat fields 1 and 22.
// Field 2 (comm) may contain spaces and ')': split after the last ')'; then field 3 is
// rest[0], so field 22 is rest[19].
function shellIdentity() {
    const [, bytes] = GLib.file_get_contents('/proc/self/stat');
    const text = new TextDecoder().decode(bytes);
    const rest = text.slice(text.lastIndexOf(')') + 2).split(' ');
    const pid = Number(text.slice(0, text.indexOf(' ')));
    const starttime = Number(rest[19]);
    if (!Number.isSafeInteger(pid) || !Number.isSafeInteger(starttime))
        throw new Error('cannot parse /proc/self/stat');
    return [pid, starttime];
}

const v = (type, value) => new GLib.Variant(type, value);
const str = x => v('s', x ?? '');

// One a{sv} record per window, with every key of protocol.md §2.3 (Version 2) and its
// "none" value. Throws on any getter error; the caller then returns no data at all.
function windowRecord(win, stackingIndex, tracker) {
    const r = win.get_frame_rect();
    const mon = win.main_monitor?.get_monitors()[0] ?? null;
    const parent = win.get_transient_for();
    return {
        id: v('s', String(win.get_id())),
        stable_sequence: v('u', win.get_stable_sequence()),
        pid: v('u', win.get_pid()),
        app_id: str(tracker.get_window_app(win)?.get_id()),
        gtk_application_id: str(win.get_gtk_application_id()),
        gtk_window_object_path: str(win.get_gtk_window_object_path()),
        sandboxed_app_id: str(win.get_sandboxed_app_id()),
        wm_class: str(win.get_wm_class()),
        window_type: v('s', enumName(WINDOW_TYPE_NAMES, win.get_window_type(), 'window type')),
        transient_for: v('s', parent ? String(parent.get_id()) : ''),
        client_type: v('s', enumName(CLIENT_TYPE_NAMES, win.get_client_type(), 'client type')),
        frame_rect: v('(iiii)', [r.x, r.y, r.width, r.height]),
        monitor: mon
            ? v('(ssss)', [mon.get_connector() ?? '', mon.get_vendor() ?? '',
                mon.get_product() ?? '', mon.get_serial() ?? ''])
            : v('(ssss)', ['', '', '', '']),
        workspace: v('i', win.get_workspace()?.index() ?? -1),
        on_all_workspaces: v('b', win.is_on_all_workspaces()),
        maximize_flags: v('u', win.get_maximize_flags()),
        fullscreen: v('b', win.is_fullscreen()),
        minimized: v('b', win.minimized),
        above: v('b', win.is_above()),
        stacking_index: v('u', stackingIndex),
        has_focus: v('b', win.has_focus()),
    };
}

// GetWindows reply ((ut)aa{sv}): shell identity and all windows, unfiltered (FR-104, FR-105).
// Test helper (T-037, AC-113): only in a headless shell whose environment has a non-empty
// PREPPY_TEST_LOG_RECTS, log each window's get_frame_rect(), read by a separate call.
function windowsReply(log) {
    const display = global.display;
    // Override-redirect windows (menus, tooltips, popups) are left out (security audit
    // F-05): the daemon never records them, and they add nothing but pids.
    const windows = display.list_all_windows().filter(w => !w.is_override_redirect());
    const stacking = new Map(display.sort_windows_by_stacking(windows).map((w, i) => [w, i]));
    if (stacking.size !== windows.length)
        throw new Error(`stacking order has ${stacking.size} of ${windows.length} windows`);
    const tracker = Shell.WindowTracker.get_default();
    const records = windows.map(w => windowRecord(w, stacking.get(w), tracker));
    const reply = v('((ut)aa{sv})', [shellIdentity(), records]);
    if (devEnv('PREPPY_TEST_LOG_RECTS')) {
        for (const w of windows) {
            const r = w.get_frame_rect();
            log(`test rect id=${w.get_id()} get_frame_rect=${r.x},${r.y},${r.width},${r.height}`);
        }
    }
    return reply;
}

// Log a denied caller once per sender (security audit F-08): any session-bus client can
// call, and each denial would otherwise be one journal line. The set is bounded.
const MAX_DENIED_LOGGED = 64;

class Preppy1 {
    constructor(logger) {
        this._logger = logger;
        // Cancel functions of PlaceWindow calls waiting for a window to be shown.
        this.pending = new Set();
        // Set by disable(): calls that were waiting in the caller check end without
        // reading or changing any window (security audit F-06).
        this.disabled = false;
        this._deniedLogged = new Set();
    }

    _logDenied(sender, reason) {
        if (this._deniedLogged.has(sender))
            return;
        if (this._deniedLogged.size >= MAX_DENIED_LOGGED) {
            if (this._deniedLogged.size === MAX_DENIED_LOGGED)
                this._logger.log('caller denied: further denials are not logged');
            this._deniedLogged.add(null);
            return;
        }
        this._deniedLogged.add(sender);
        this._logger.log(`caller denied: ${reason}`);
    }

    // After an await: true (and the reply sent) when the extension was disabled meanwhile.
    _endIfDisabled(invocation) {
        if (!this.disabled)
            return false;
        invocation.return_dbus_error(FAILED, 'extension disabled');
        return true;
    }

    get Version() {
        return VERSION;
    }

    async GetWindowsAsync(params, invocation) {
        let reason;
        try {
            reason = await callerDenied(invocation.get_sender());
        } catch (e) {
            reason = `check failed: ${e.message}`;
        }
        if (this._endIfDisabled(invocation))
            return;
        if (reason !== null) {
            this._logDenied(invocation.get_sender(), reason);
            invocation.return_dbus_error(ACCESS_DENIED, 'caller is not allowed');
            return;
        }
        let reply;
        try {
            reply = windowsReply(m => this._logger.log(m));
        } catch (e) {
            // No partial data (protocol.md §2.3).
            this._logger.log(`GetWindows failed: ${e.message}`);
            invocation.return_dbus_error(FAILED, `cannot read windows: ${e.message}`);
            return;
        }
        invocation.return_value(reply);
    }

    // PlaceWindow ((ut)sa{sv}) → (as) (docs/protocol.md §2.1, §2.6, §5.1): caller check
    // (§2.2), then the shell identity, then placeWindow.js. The first argument is
    // the deep-unpacked parameters (gjs 1.90.2 Gio.js L392-L418); the GVariant itself,
    // with each placement value's type, comes from invocation.get_parameters().
    async PlaceWindowAsync(_unpacked, invocation) {
        let reason;
        try {
            reason = await callerDenied(invocation.get_sender());
        } catch (e) {
            reason = `check failed: ${e.message}`;
        }
        if (this._endIfDisabled(invocation))
            return;
        if (reason !== null) {
            this._logDenied(invocation.get_sender(), reason);
            invocation.return_dbus_error(ACCESS_DENIED, 'caller is not allowed');
            return;
        }
        try {
            const params = invocation.get_parameters();
            const [pid, starttime] = params.get_child_value(0).deepUnpack();
            const [selfPid, selfStart] = shellIdentity();
            if (pid !== selfPid || starttime !== selfStart) {
                invocation.return_dbus_error(SHELL_CHANGED,
                    `shell is (${selfPid}, ${selfStart}), not (${pid}, ${starttime})`);
                return;
            }
            const id = params.get_child_value(1).get_string()[0];
            const notApplied = await placeWindow(id, params.get_child_value(2), this.pending,
                () => this.disabled);
            invocation.return_value(new GLib.Variant('(as)', [notApplied]));
        } catch (e) {
            if (e instanceof InvalidArgs) {
                invocation.return_dbus_error(INVALID_ARGS, e.message);
            } else if (e instanceof PlaceError) {
                invocation.return_dbus_error(e.dbusName, e.message);
            } else {
                this._logger.log(`PlaceWindow failed: ${e.message}`);
                invocation.return_dbus_error(FAILED, `cannot place window: ${e.message}`);
            }
        }
    }
}

export default class PreppyExtension extends Extension {
    enable() {
        this._impl = new Preppy1(this.getLogger());
        this._dbus = Gio.DBusExportedObject.wrapJSObject(INTERFACE_XML, this._impl);
        this._dbus.export(Gio.DBus.session, OBJECT_PATH);
        this.getLogger().log('enable');
        // A development allow-list entry trusts a user-writable binary (security audit
        // F-09): make it visible, and say when it is ignored (not a headless shell).
        const dev = GLib.getenv('PREPPY_DEV_DAEMON');
        if (dev && devEnv('PREPPY_DEV_DAEMON'))
            this.getLogger().warn(`PREPPY_DEV_DAEMON is set (${dev}): development caller allowed`);
        else if (dev)
            this.getLogger().warn(`PREPPY_DEV_DAEMON is set (${dev}) but ignored: not a headless shell`);
    }

    // Must stay synchronous (AGENTS.md; js/ui/extensionSystem.js _callExtensionDisable).
    // unexport() is synchronous (GDBusInterfaceSkeleton). PlaceWindow calls waiting for
    // a window are ended here: their timers and signal handlers go away now.
    disable() {
        if (this._impl)
            this._impl.disabled = true;
        for (const cancel of [...(this._impl?.pending ?? [])])
            cancel();
        this._impl = null;
        this._dbus?.unexport();
        this._dbus = null;
        this.getLogger().log('disable');
    }
}
