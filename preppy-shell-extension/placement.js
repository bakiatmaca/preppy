// SPDX-License-Identifier: GPL-2.0-or-later
// Pure part of PlaceWindow (docs/protocol.md §2.6, extension 1.1): checking the
// placement keys and the order in which they are applied. No dependency on
// gnome-shell, mutter, GLib or the bus: the extension unpacks the a{sv} itself and
// passes [key, GVariant type string, unpacked value] triples here.

// Known keys and their GVariant types (§2.6).
export const KEY_TYPES = Object.freeze({
    monitor: 's',
    rect: '(iiii)',
    workspace: 'i',
    on_all_workspaces: 'b',
    maximized: 'b',
    fullscreen: 'b',
    minimized: 'b',
    above: 'b',
    activate: 'b',
});

// Highest workspace index (§2.6): GNOME's num-workspaces allows at most 36. A larger
// index would make the extension append workspaces in a loop on the compositor thread
// (security audit F-04).
export const MAX_WORKSPACE = 35;

// Largest absolute rect value, in logical pixels (security audit F-10): far beyond any
// monitor layout, small enough that origin + x stays a 32-bit integer.
export const MAX_COORD = 32768;

// A placement the extension refuses as a whole: nothing is applied
// (org.freedesktop.DBus.Error.InvalidArgs, §5.1).
export class InvalidArgs extends Error {}

// parsePlacement(entries) → {placement, unknown}
// entries: [key, typeString, value] for each a{sv} entry.
// Throws InvalidArgs for a known key of the wrong type, a workspace < 0 or
// > MAX_WORKSPACE, an empty monitor connector, a rect whose four values are not
// integers, or a rect value out of range (|x|, |y| > MAX_COORD; w, h < 0 or > MAX_COORD). Unknown keys are
// not applied and are returned, sorted, for not_applied.
export function parsePlacement(entries) {
    const placement = {};
    const unknown = [];
    for (const [key, type, value] of entries) {
        if (!Object.hasOwn(KEY_TYPES, key)) {
            unknown.push(key);
            continue;
        }
        if (type !== KEY_TYPES[key])
            throw new InvalidArgs(`${key}: type ${type}, want ${KEY_TYPES[key]}`);
        placement[key] = value;
    }
    if ('workspace' in placement && !(Number.isInteger(placement.workspace) && placement.workspace >= 0))
        throw new InvalidArgs(`workspace ${placement.workspace} < 0`);
    if ('workspace' in placement && placement.workspace > MAX_WORKSPACE)
        throw new InvalidArgs(`workspace ${placement.workspace} > ${MAX_WORKSPACE}`);
    if ('monitor' in placement && placement.monitor === '')
        throw new InvalidArgs('monitor: empty connector');
    if ('rect' in placement &&
        !(Array.isArray(placement.rect) && placement.rect.length === 4 && placement.rect.every(Number.isInteger)))
        throw new InvalidArgs(`rect: ${JSON.stringify(placement.rect)}`);
    if ('rect' in placement) {
        const [x, y, w, h] = placement.rect;
        if (Math.abs(x) > MAX_COORD || Math.abs(y) > MAX_COORD || w < 0 || h < 0 || w > MAX_COORD || h > MAX_COORD)
            throw new InvalidArgs(`rect out of range: ${JSON.stringify(placement.rect)}`);
    }
    unknown.sort();
    return {placement, unknown};
}

// planSteps(placement) → step names in the order of §2.6 (Spike 06):
//   minimized = false → unminimize; workspace (then stick / unstick);
//   maximized / fullscreen = false → unmaximize / unmake_fullscreen; monitor; rect;
//   maximized / fullscreen = true; above; minimized = true; activate.
// activate = false is ignored (§2.6).
export function planSteps(p) {
    const s = [];
    if (p.minimized === false)
        s.push('unminimize');
    if ('workspace' in p)
        s.push('workspace');
    if ('on_all_workspaces' in p)
        s.push(p.on_all_workspaces ? 'stick' : 'unstick');
    if (p.maximized === false)
        s.push('unmaximize');
    if (p.fullscreen === false)
        s.push('unmake_fullscreen');
    if ('monitor' in p)
        s.push('monitor');
    if ('rect' in p)
        s.push('rect');
    if (p.maximized === true)
        s.push('maximize');
    if (p.fullscreen === true)
        s.push('make_fullscreen');
    if ('above' in p)
        s.push(p.above ? 'make_above' : 'unmake_above');
    if (p.minimized === true)
        s.push('minimize');
    if (p.activate === true)
        s.push('activate');
    return s;
}

// The key a step belongs to, for not_applied.
export const STEP_KEY = Object.freeze({
    unminimize: 'minimized', minimize: 'minimized',
    workspace: 'workspace',
    stick: 'on_all_workspaces', unstick: 'on_all_workspaces',
    unmaximize: 'maximized', maximize: 'maximized',
    unmake_fullscreen: 'fullscreen', make_fullscreen: 'fullscreen',
    monitor: 'monitor', rect: 'rect',
    make_above: 'above', unmake_above: 'above',
    activate: 'activate',
});

// globalRect(rect, origin) → [x, y, w, h] in global logical pixels: the rect is relative
// to the monitor's top-left corner (§2.6), origin is that corner ({x, y}).
export function globalRect(rect, origin) {
    const [x, y, w, h] = rect;
    return [origin.x + x, origin.y + y, w, h];
}

// isReady(mapped, width, height): a window can be placed once it has been shown.
// mapped is Meta.Window:mapped (mutter 51.2 core/window.c client_window_should_be_mapped:
// a Wayland window has a buffer; it stays true while minimized or on another
// workspace). An X11 client-side-decorated window is never "mapped" there, and X11
// windows get no "shown" at creation (Spike 03b): a known frame size counts too. A
// Wayland window before its first buffer is 0x0 (Spike 06, T0).
export function isReady(mapped, width, height) {
    return mapped === true || (width > 0 && height > 0);
}

// Window types PlaceWindow may change (security audit F-10): the application windows the
// daemon records and their dialogs. Desktop, dock, menu, tooltip and other shell or
// override-redirect windows are reported as WindowNotFound.
export const PLACEABLE_TYPES = Object.freeze(['NORMAL', 'DIALOG', 'MODAL_DIALOG', 'UTILITY']);

export function isPlaceable(overrideRedirect, typeName) {
    return overrideRedirect !== true && PLACEABLE_TYPES.includes(typeName);
}
