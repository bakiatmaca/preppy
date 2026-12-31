// SPDX-License-Identifier: GPL-2.0-or-later
// The session-start offer of the autostart profile (specs/autostart-profile
// FR-1105…FR-1108, design D-8…D-10): the decisions, without GTK and without
// GI imports, so that tests/unit can run them with plain `gjs -m`.
import {clean, messageFor} from './text.js';
import {stateOf} from './extensionState.js';
import {DETAIL_NOT_RUNNING} from './messages.js';

// How long the offer stays (FR-1107) and how long the extension is waited
// for (FR-1106).
export const OFFER_SECONDS = 180;
export const EXTENSION_WAIT_MS = 30 * 1000;
export const EXTENSION_POLL_MS = 1000;
// Size of the one-time token of the Load action (FR-1108: at least 128 bits).
export const TOKEN_BYTES = 16;

// GNOME Shell 51 js/misc/extensionUtils.js (docs/protocol.md §5.3).
const ERROR = 3, OUT_OF_DATE = 4, INACTIVE = 2, INITIALIZED = 6;

// startDecision is what the session start does after AutostartGet
// ({profile, cleared}) and ListProfiles ([{name, windows, error}]):
//   {kind: 'quit'}                       off: nothing to say (FR-1105)
//   {kind: 'cleared', profile}           the profile file was missing; the
//                                        daemon turned autostart off
//   {kind: 'error', profile, error}      the profile cannot be read; the
//                                        setting stays (FR-1105)
//   {kind: 'offer', profile, windows}    wait for the extension, then offer
export function startDecision(setting, profiles) {
    if (setting.profile === '')
        return setting.cleared ? {kind: 'cleared', profile: setting.cleared} : {kind: 'quit'};
    const p = profiles.find(e => e.name === setting.profile);
    if (!p)
        return {kind: 'error', profile: setting.profile, error: 'the profile is not in the list of profiles'};
    if (p.error)
        return {kind: 'error', profile: p.name, error: p.error};
    return {kind: 'offer', profile: p.name, windows: p.windows};
}

// extensionProblem is the message for an extension that did not become
// ACTIVE in time (FR-1106; the messages of docs/protocol.md §5.2): info is the
// last GetExtensionInfo reply, null when GNOME Shell could not be asked.
export function extensionProblem(info) {
    if (info === null)
        return messageFor('ShellNotRunning', 'GetExtensionInfo failed');
    const s = stateOf(info);
    if (s === null)
        return messageFor('ExtensionMissing', 'not installed');
    if (s === ERROR)
        return messageFor('ExtensionError', typeof info.error === 'string' ? info.error : '');
    if (s === OUT_OF_DATE)
        return messageFor('ExtensionOutOfDate');
    if (s === INACTIVE || s === INITIALIZED)
        return info.enabled === true ? messageFor('ExtensionMissing', DETAIL_NOT_RUNNING) : messageFor('ExtensionMissing', 'disabled');
    return messageFor('ExtensionBusy', `state ${s}`);
}

// cleanPlan: the plan runs without another question (FR-1108) when it has no
// warning and no window that will be skipped; already open windows are fine.
export function cleanPlan(plan) {
    return plan.warnings.length === 0 && plan.plan.every(e => e.action !== 'skip');
}

// hexToken is the token for TOKEN_BYTES random bytes (an array of numbers),
// or null when there are not enough of them.
export function hexToken(bytes) {
    if (!bytes || bytes.length < TOKEN_BYTES)
        return null;
    return Array.from(bytes.slice(0, TOKEN_BYTES), b => b.toString(16).padStart(2, '0')).join('');
}

// Offer is the pending offer: its profile and the one-time token of its Load
// action (FR-1108, security audit G-06). take() accepts the token once.
export class Offer {
    constructor() {
        this._token = null;
        this.profile = null;
    }

    start(profile, token) {
        if (typeof token !== 'string' || token.length < 2 * TOKEN_BYTES)
            throw new Error('autostart: no token');
        this.profile = profile;
        this._token = token;
    }

    get pending() {
        return this._token !== null;
    }

    // take: true only for the token of the pending offer; the offer ends.
    take(token) {
        if (this._token === null || typeof token !== 'string' || token !== this._token)
            return false;
        this._token = null;
        return true;
    }

    end() {
        this._token = null;
    }
}

// --- Texts of the notifications.

export function offerText(profile, windows) {
    return {title: `Restore profile ${clean(profile)}?`, body: `${windows} window(s)`};
}

export function clearedText(profile) {
    return {title: `Autostart turned off: profile ${clean(profile)} not found`,
        body: 'Save the profile again and turn autostart on in Preppy.'};
}

export function notRestoredText(profile, message) {
    return {title: `Profile ${clean(profile)} not restored`, body: message};
}
