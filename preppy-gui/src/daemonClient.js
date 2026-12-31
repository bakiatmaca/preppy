// SPDX-License-Identifier: GPL-2.0-or-later
// Calls to preppyd (io.github.bakiatmaca.Preppy1, docs/protocol.md §3) and to
// GNOME Shell's extension API (specs/gui FR-802, FR-803). Every call goes over
// the one session connection, so RestoreRun comes from the connection that
// made the plan (protocol §3.3, V-01).
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';

import {UUID} from './extensionState.js';

const BUS_NAME = 'io.github.bakiatmaca.Preppy';
const PATH = '/io/github/bakiatmaca/Preppy';
const IFACE = 'io.github.bakiatmaca.Preppy1';
const ERROR_PREFIX = `${IFACE}.Error.`;

// The GUI needs ListProfiles (v1.5), RecordCancel (v1.6), the profile editing
// methods (v1.7; specs/profile-edit FR-912) and ProfileReorder (v1.8;
// specs/profile-reorder FR-1010) and AutostartGet, AutostartSet (v1.9;
// specs/autostart-profile FR-1102).
export const MIN_VERSION = 9;

// Timeout of the short calls; RestoreRun has its own (FR-807).
const TIMEOUT_MS = 30 * 1000;

const NO_DAEMON = ['org.freedesktop.DBus.Error.ServiceUnknown', 'org.freedesktop.DBus.Error.NameHasNoOwner'];
const NO_INTERFACE = ['org.freedesktop.DBus.Error.UnknownMethod', 'org.freedesktop.DBus.Error.UnknownObject',
    'org.freedesktop.DBus.Error.UnknownInterface', 'org.freedesktop.DBus.Error.UnknownProperty',
    'org.freedesktop.DBus.Error.InvalidArgs'];

// ResultError is a failed call as a result of protocol §5.2: name (without
// the error prefix) and detail, for text.js messageFor().
export class ResultError extends Error {
    constructor(name, detail) {
        super(`${name}: ${detail}`);
        this.name = 'ResultError';
        this.result = name;
        this.detail = detail;
    }
}

// remoteError returns the D-Bus error name of e ('' if it is none) and its
// message without the "GDBus.Error:<name>: " prefix, i.e. the first string of
// the error body: for preppyd, the detail (protocol §3.1).
function remoteError(e) {
    if (!(e instanceof GLib.Error))
        return ['', String(e)];
    const name = Gio.DBusError.get_remote_error(e) ?? '';
    if (name)
        Gio.DBusError.strip_remote_error(e);
    return [name, e.message];
}

function call(dest, path, iface, method, params, replyType, timeoutMs = TIMEOUT_MS) {
    return new Promise((resolve, reject) => {
        Gio.DBus.session.call(dest, path, iface, method, params,
            replyType ? new GLib.VariantType(replyType) : null,
            Gio.DBusCallFlags.NONE, timeoutMs, null, (conn, res) => {
                try {
                    resolve(conn.call_finish(res));
                } catch (e) {
                    reject(e);
                }
            });
    });
}

// daemonCall calls a Preppy1 method; a failure becomes a ResultError.
async function daemonCall(method, params, replyType, timeoutMs) {
    try {
        return await call(BUS_NAME, PATH, IFACE, method, params, replyType, timeoutMs);
    } catch (e) {
        const [name, detail] = remoteError(e);
        if (name.startsWith(ERROR_PREFIX))
            throw new ResultError(name.slice(ERROR_PREFIX.length), detail);
        if (NO_DAEMON.includes(name))
            throw new ResultError('DaemonNotRunning', detail);
        throw new ResultError('DaemonFailed', name ? `${name}: ${detail}` : detail);
    }
}

// handshake reads Version (FR-802). It starts the daemon through D-Bus
// activation if needed. Throws DaemonNotRunning, DaemonIncompatible or
// DaemonFailed.
export async function handshake() {
    let reply;
    try {
        reply = await call(BUS_NAME, PATH, 'org.freedesktop.DBus.Properties', 'Get',
            new GLib.Variant('(ss)', [IFACE, 'Version']), '(v)');
    } catch (e) {
        const [name, detail] = remoteError(e);
        if (NO_DAEMON.includes(name))
            throw new ResultError('DaemonNotRunning', detail);
        if (NO_INTERFACE.includes(name))
            throw new ResultError('DaemonIncompatible', `no ${IFACE}`);
        throw new ResultError('DaemonFailed', name ? `${name}: ${detail}` : detail);
    }
    const v = reply.get_child_value(0).get_variant();
    if (v.get_type_string() !== 'u')
        throw new ResultError('DaemonIncompatible', `Version has type ${v.get_type_string()}`);
    const version = v.get_uint32();
    if (version < MIN_VERSION)
        throw new ResultError('DaemonIncompatible', `daemon version 1.${version}, the GUI needs 1.${MIN_VERSION}`);
    return version;
}

// listProfiles → [{name, modified (Date), windows, error}] (FR-804).
export async function listProfiles() {
    const reply = await daemonCall('ListProfiles', null, '(a(stus))');
    const [list] = reply.deepUnpack();
    return list.map(([name, modified, windows, error]) => ({
        name, modified: new Date(Number(modified) * 1000), windows, error,
    }));
}

// restorePlan → {planId, plan: [entry], warnings} (FR-806).
export async function restorePlan(profile) {
    const reply = await daemonCall('RestorePlanProfile', new GLib.Variant('(s)', [profile]), '(saa{sv}as)');
    const [planId, plan, warnings] = reply.recursiveUnpack();
    return {planId, plan, warnings};
}

// restoreRun → {results: [entry], warnings} (FR-807). launchCount sets the
// call timeout as the CLI does: launches × 30 s + 30 s.
export async function restoreRun(planId, launchCount) {
    const timeout = (launchCount * 30 + 30) * 1000;
    const reply = await daemonCall('RestoreRun', new GLib.Variant('(s)', [planId]), '(aa{sv}as)', timeout);
    const [results, warnings] = reply.recursiveUnpack();
    return {results, warnings};
}

export async function recordStart() {
    await daemonCall('RecordStart', null, null);
}

// recordCancel closes the open recording without writing it (record
// FR-220, gui FR-816).
export async function recordCancel() {
    await daemonCall('RecordCancel', null, null);
}

// recordStop → {path, windows, warnings} (FR-811, FR-812).
export async function recordStop(profile) {
    const reply = await daemonCall('RecordStopProfile', new GLib.Variant('(s)', [profile]), '(suas)');
    const [path, windows, warnings] = reply.deepUnpack();
    return {path, windows, warnings};
}

// recordAppend adds the recording to an existing profile (specs/profile-edit
// FR-907) → {path, windows (added), warnings}.
export async function recordAppend(profile) {
    const reply = await daemonCall('RecordStopAppend', new GLib.Variant('(s)', [profile]), '(suas)');
    const [path, windows, warnings] = reply.deepUnpack();
    return {path, windows, warnings};
}

// removeWindow removes one entry of the plan from its profile → the number of
// windows left; 0: the profile was deleted (specs/profile-edit FR-902, FR-903).
export async function removeWindow(planId, order) {
    const reply = await daemonCall('ProfileRemoveWindow', new GLib.Variant('(su)', [planId, order]), '(u)');
    return reply.deepUnpack()[0];
}

// reorderProfile sets the launch order of the profile of the plan: orders is
// the order of every plan entry, in the new order (specs/profile-reorder
// FR-1005, FR-1009).
export async function reorderProfile(planId, orders) {
    await daemonCall('ProfileReorder', new GLib.Variant('(sau)', [planId, orders]), null);
}

// deleteProfile (specs/profile-edit FR-911).
export async function deleteProfile(profile) {
    await daemonCall('ProfileDelete', new GLib.Variant('(s)', [profile]), null);
}

// autostartGet → {profile ('' = off), cleared, warnings} (specs/autostart-profile
// FR-1101, FR-1105; protocol §3.5).
export async function autostartGet() {
    const reply = await daemonCall('AutostartGet', null, '(ssas)');
    const [profile, cleared, warnings] = reply.deepUnpack();
    return {profile, cleared, warnings};
}

// autostartSet: '' turns autostart off (FR-1101…FR-1103).
export async function autostartSet(profile) {
    await daemonCall('AutostartSet', new GLib.Variant('(s)', [profile]), null);
}

// --- GNOME Shell's extension API (not the daemon contract; K18).

const SHELL = ['org.gnome.Shell', '/org/gnome/Shell', 'org.gnome.Shell.Extensions'];

// extensionInfo → the unpacked GetExtensionInfo reply, or null when GNOME
// Shell cannot be asked.
export async function extensionInfo() {
    try {
        const reply = await call(...SHELL, 'GetExtensionInfo', new GLib.Variant('(s)', [UUID]), '(a{sv})');
        return reply.recursiveUnpack()[0];
    } catch (e) {
        logError(e, 'GetExtensionInfo');
        return null;
    }
}

// enableExtension → whether GNOME Shell accepted (EnableExtension → b).
export async function enableExtension() {
    const reply = await call(...SHELL, 'EnableExtension', new GLib.Variant('(s)', [UUID]), '(b)');
    return reply.deepUnpack()[0];
}

// hasSystemCopy: the extension is installed in a system data directory.
export function hasSystemCopy() {
    return GLib.get_system_data_dirs().some(d =>
        GLib.file_test(GLib.build_filenamev([d, 'gnome-shell', 'extensions', UUID, 'metadata.json']),
            GLib.FileTest.EXISTS));
}
