// SPDX-License-Identifier: GPL-2.0-or-later
// What the GUI does with the state of the preppy GNOME extension at start
// (specs/gui FR-803; the CLI's preppy/internal/extenable, K18). No GI
// imports: tests/unit runs it with plain `gjs -m`.

export const UUID = 'preppy@bakiatmaca.github.io';
export const ENABLE_COMMAND = `gnome-extensions enable ${UUID}`;

// GNOME Shell 51 js/misc/extensionUtils.js (docs/protocol.md §5.3).
export const STATE_ACTIVE = 1;
const STATE_INACTIVE = 2;
const STATE_INITIALIZED = 6;

export const QUESTION = 'The preppy GNOME extension is disabled. Enable it now?';
export const NOT_LOADED = 'The preppy GNOME extension is installed, but GNOME Shell has not loaded it yet; log out and log back in';
export const DECLINED = `The preppy GNOME extension is disabled; enable it with: ${ENABLE_COMMAND}`;

// Decisions of decide().
export const GO_ON = 'go-on'; // start; the daemon reports any other problem
export const ASK = 'ask'; // disabled: ask for consent, then enable
export const NOT_LOADED_QUIT = 'not-loaded'; // show NOT_LOADED and quit

// stateOf is the integer state of an unpacked GetExtensionInfo reply, or
// null when it is missing or not an integer.
export function stateOf(info) {
    const s = info?.state;
    return typeof s === 'number' && Number.isInteger(s) ? s : null;
}

// decide maps an unpacked GetExtensionInfo reply (null: GNOME Shell could not
// be asked) to a decision. systemCopy: the extension is installed in a system
// directory.
export function decide(info, systemCopy) {
    if (info === null)
        return GO_ON; // GNOME Shell cannot be reached: the daemon reports it
    const s = stateOf(info);
    if (s === null)
        return !('state' in info) && systemCopy ? NOT_LOADED_QUIT : GO_ON;
    if (s !== STATE_INACTIVE && s !== STATE_INITIALIZED)
        return GO_ON;
    // Enabled but not running: the screen is locked; enabling changes
    // nothing, the daemon reports it (ExtensionMissing, "enabled, not running").
    if (info.enabled === true)
        return GO_ON;
    return ASK;
}

// waitActive polls getInfo (daemonClient.extensionInfo) every pollMs until
// the extension is ACTIVE or waitMs have passed (K18; specs/autostart-profile
// FR-1106). sleep(ms) is a promise. Resolves to {active, info}: info is the
// last reply (null: GNOME Shell could not be asked).
export async function waitActive(getInfo, sleep, waitMs, pollMs) {
    let info = null;
    for (let waited = 0; ; waited += pollMs) {
        info = await getInfo();
        if (info !== null && stateOf(info) === STATE_ACTIVE)
            return {active: true, info};
        if (waited >= waitMs)
            return {active: false, info};
        await sleep(pollMs);
    }
}
