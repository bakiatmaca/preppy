// SPDX-License-Identifier: GPL-2.0-or-later
// Text of the GUI that does not need GTK (specs/gui FR-806, FR-808, FR-811,
// FR-812, FR-814). No GI imports: tests/unit runs it with plain `gjs -m`.
// The wording follows the CLI (preppy/cmd/preppy/restore.go, clean.go).
import {MESSAGES, DETAIL_NOT_RUNNING, NOT_RUNNING_MESSAGE} from './messages.js';

// --- V-03: strings from the daemon are shown as plain text with control and
// bidi formatting characters escaped (preppy/cmd/preppy/clean.go, same set).
// Line and paragraph separators break a GTK label and invisible characters
// hide text, so they are escaped too (security audit G-05). ZWJ (U+200D) is
// kept: emoji need it.

function unsafeCodePoint(c) {
    return c <= 0x1f || (c >= 0x7f && c <= 0x9f) ||
        c === 0x00ad || c === 0x061c || c === 0x180e ||
        c === 0x200b || c === 0x200e || c === 0x200f ||
        c === 0x2028 || c === 0x2029 ||
        (c >= 0x202a && c <= 0x202e) ||
        c === 0x2060 ||
        (c >= 0x2066 && c <= 0x2069) ||
        c === 0xfeff;
}

export function clean(s) {
    let out = '';
    for (const ch of String(s)) {
        const c = ch.codePointAt(0);
        if (!unsafeCodePoint(c))
            out += ch;
        else if (c < 0x100)
            out += `\\x${c.toString(16).padStart(2, '0')}`;
        else
            out += `\\u${c.toString(16).padStart(4, '0')}`;
    }
    return out;
}

// --- Results (docs/protocol.md §5.2): the CLI's message for a result name
// and detail (preppy internal/extproto Result.Message).

export function messageFor(name, detail = '') {
    if (name === 'ExtensionMissing' && detail === DETAIL_NOT_RUNNING)
        return NOT_RUNNING_MESSAGE;
    if (!Object.hasOwn(MESSAGES, name))
        return detail ? `${clean(name)}: ${clean(detail)}` : clean(name);
    const msg = MESSAGES[name];
    return msg.includes('%s') ? msg.replace('%s', () => clean(detail)) : msg;
}

// --- Profile names (specs/profiles FR-601; preppy internal/record/profile.go).

export const MAX_PROFILE_NAME = 64;
export const DEFAULT_PROFILE = 'default';

export function validProfile(name) {
    return name.length <= MAX_PROFILE_NAME && /^[a-z0-9]+(-[a-z0-9]+)*$/.test(name);
}

const LATIN = {'ç': 'c', 'ğ': 'g', 'ı': 'i', 'ö': 'o', 'ş': 's', 'ü': 'u', 'â': 'a', 'î': 'i', 'û': 'u'};

// suggestProfile derives a valid name ("Coding Work" → "coding-work"); "" if
// there is none.
export function suggestProfile(name) {
    let s = '', dash = false;
    for (const ch of name) {
        // One code point, as Go's unicode.ToLower ("İ" → "i", not "i̇").
        let r = String.fromCodePoint(ch.toLowerCase().codePointAt(0));
        r = LATIN[r] ?? r;
        if (/^[a-z0-9]$/.test(r)) {
            if (dash && s.length > 0)
                s += '-';
            dash = false;
            s += r;
        } else if (/^[\p{L}\p{Nd}]$/u.test(r)) {
            return ''; // leaving it out would give another word
        } else {
            dash = true;
        }
    }
    if (s.length > MAX_PROFILE_NAME)
        s = s.slice(0, MAX_PROFILE_NAME).replace(/-+$/, '');
    return s;
}

// profileNameError is the detail of ProfileInvalid for name.
export function profileNameError(name) {
    const shown = JSON.stringify([...name].slice(0, 80).join(''));
    let s = `${clean(shown)} (use lower-case letters, digits and single dashes, at most ${MAX_PROFILE_NAME} characters)`;
    const p = suggestProfile(name);
    if (p !== '')
        s += `; try ${p}`;
    return s;
}

// --- Plan (docs/protocol.md §3.2; the CLI's planReport).

const STATE_NAMES = {maximized: 'maximized', fullscreen: 'fullscreen', minimized: 'minimized', above: 'always on top'};

export const STATUS_NAMES = {
    placed: 'placed',
    partial: 'partially placed',
    not_placed: 'not placed',
    not_opened: 'not opened',
    launch_failed: 'launch failed',
    skipped: 'skipped',
    already_open: 'already open, skipped',
};

function named(names, v) {
    return Object.hasOwn(names, v) ? names[v] : clean(v);
}

export function appName(id) {
    return id ? clean(id) : '(no AppID)';
}

export function launches(plan) {
    return plan.filter(e => e.action === 'launch').length;
}

function placementText(e) {
    const parts = [];
    if (!e.monitor) {
        parts.push('no monitor, position will not be set');
    } else {
        const [x, y, w, h] = e.rect;
        let pos = `${clean(e.monitor)}, (${x}, ${y})`;
        pos += w > 0 ? ` ${w}×${h}` : ', size unknown';
        parts.push(pos);
    }
    if (e.workspace >= 0)
        parts.push(`workspace ${e.workspace + 1}`);
    for (const s of e.state ?? [])
        parts.push(named(STATE_NAMES, s));
    return parts.join(', ');
}

// planRow is what one plan entry shows: a title and the lines under it.
export function planRow(e) {
    const title = `${e.order}. ${appName(e.app_id)}`;
    const lines = [];
    switch (e.action) {
    case 'launch':
        lines.push(`will launch (${clean(e.command)})`);
        lines.push(`place: ${placementText(e)}`);
        for (const d of e.documents ?? [])
            lines.push(`document: ${clean(d)}`);
        break;
    case 'skip':
        lines.push(`will be skipped: ${clean(e.reason)}`);
        break;
    case 'already_open':
        lines.push('already open, will be skipped');
        break;
    default:
        lines.push(clean(e.action));
    }
    return {title, lines};
}

export function planHeading(plan) {
    return `${plan.length} window(s), ${launches(plan)} to launch`;
}

// --- Notifications (FR-808, FR-812).

// restoreSummary counts the results per status, in the order of
// STATUS_NAMES, unknown statuses last: "2 placed, 1 not opened".
export function restoreSummary(results) {
    const counts = new Map();
    for (const r of results)
        counts.set(r.status, (counts.get(r.status) ?? 0) + 1);
    const order = [...Object.keys(STATUS_NAMES), ...[...counts.keys()].filter(k => !Object.hasOwn(STATUS_NAMES, k))];
    const parts = order.filter(k => counts.has(k)).map(k => `${counts.get(k)} ${named(STATUS_NAMES, k)}`);
    return parts.length ? parts.join(', ') : 'nothing to restore';
}

export function stopSummary(profile, windows, warnings) {
    let s = `${windows} window(s) saved to profile ${clean(profile)}`;
    for (const w of warnings)
        s += `\n${clean(w)}`;
    return s;
}

// --- Editing profiles (specs/profile-edit).

// removeQuestion is the confirmation before a plan entry is removed from the
// profile (FR-901); last: it is the only one (FR-903).
export function removeQuestion(profile, entry, last) {
    const heading = `Remove ${appName(entry.app_id)}?`;
    if (last)
        return {heading, body: `This is the last window of profile ${clean(profile)}: the profile will be deleted too.`};
    return {heading, body: `This window is removed from profile ${clean(profile)}. The other windows stay.`};
}

// deleteQuestion is the confirmation before a profile is deleted (FR-910);
// autostart: it is the autostart profile (specs/autostart-profile FR-1109).
export function deleteQuestion(profile, autostart = false) {
    const body = 'The saved layout is deleted. This cannot be undone.';
    return {heading: `Delete profile ${clean(profile)}?`, body: autostart ? `${body} Autostart will be turned off.` : body};
}

export function addSummary(profile, windows, warnings) {
    return [`${windows} window(s) added to profile ${clean(profile)}`, ...warnings.map(clean)].join('\n');
}

// appendEnds: after this result of RecordStopAppend the recording is closed or
// the daemon is gone; after any other one it is still open (FR-908).
export function appendEnds(result) {
    return ['NothingRecorded', 'RecordWriteFailed', 'ShellRestarted', 'NoRecording',
        'DaemonNotRunning', 'DaemonFailed'].includes(result);
}
