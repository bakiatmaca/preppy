// SPDX-License-Identifier: GPL-2.0-or-later
// Unit tests for src/text.js (specs/gui FR-806, FR-808, FR-811, FR-814).
// Run: gjs -m tests/unit/text.test.js (tools/unit-test.sh runs them on the test VM).
import {eq, done} from './lib.js';
import {
    clean, messageFor, validProfile, suggestProfile, profileNameError,
    planRow, planHeading, restoreSummary, stopSummary,
    removeQuestion, deleteQuestion, addSummary, appendEnds,
} from '../../src/text.js';

// --- clean (V-03, AC-814)
eq('plain text unchanged', clean('a <b>x</b> & ç'), 'a <b>x</b> & ç');
eq('ESC and newline escaped', clean('a\x1b[2Jb\nc'), 'a\\x1b[2Jb\\x0ac');
eq('DEL and C1 escaped', clean('\x7f\x85'), '\\x7f\\x85');
eq('bidi override escaped', clean('a\u202eb\u2066'), 'a\\u202eb\\u2066');
eq('LRM escaped', clean('\u200e'), '\\u200e');
eq('line separators escaped (G-05)', clean('a\u2028b\u2029c'), 'a\\u2028b\\u2029c');
eq('ALM and invisible characters escaped (G-05)', clean('\u061c\u200b\u2060\ufeff\u180e'),
    '\\u061c\\u200b\\u2060\\ufeff\\u180e');
eq('soft hyphen escaped (G-05)', clean('a\u00adb'), 'a\\xadb');
eq('ZWJ kept for emoji', clean('\u{1F469}\u200d\u{1F4BB}'), '\u{1F469}\u200d\u{1F4BB}');

// --- messageFor (FR-814)
eq('message with detail', messageFor('PlanStale', 'expired'), 'Plan is out of date (expired); run pprestore again');
eq('message without %s', messageFor('NothingRecorded', 'x'), 'No new windows; the previous recording was kept');
eq('detail is cleaned', messageFor('RecordingInvalid', 'a\x1bb'), 'Could not read the recording: a\\x1bb');
eq('$ patterns in the detail are literal', messageFor('RecordingInvalid', "$&$'"), "Could not read the recording: $&$'");
eq('screen locked', messageFor('ExtensionMissing', 'enabled, not running'),
    'GNOME extension is enabled but not running now (is the screen locked?); unlock the screen and try again');
eq('unknown result', messageFor('Brand\nNew', 'd'), 'Brand\\x0aNew: d');
eq('prototype key is unknown', messageFor('toString', ''), 'toString');

// --- profile names (AC-601, AC-811)
for (const n of ['default', 'coding-work', 'a1', 'a'.repeat(64)])
    eq(`valid ${n.slice(0, 12)}`, validProfile(n), true);
for (const n of ['Coding Work', '../x', 'a--b', '-a', 'a-', 'iş', '', 'a'.repeat(65)])
    eq(`invalid ${JSON.stringify(n.slice(0, 12))}`, validProfile(n), false);
eq('suggest Coding Work', suggestProfile('Coding Work'), 'coding-work');
eq('suggest Turkish letters', suggestProfile('İş Günü'), 'is-gunu');
eq('suggest none for other scripts', suggestProfile('работа'), '');
eq('suggest trims long names', suggestProfile(`${'a'.repeat(63)} b`), 'a'.repeat(63));
eq('name error with suggestion', profileNameError('Coding Work'),
    '"Coding Work" (use lower-case letters, digits and single dashes, at most 64 characters); try coding-work');
eq('name error without suggestion', profileNameError('../'),
    '"../" (use lower-case letters, digits and single dashes, at most 64 characters)');

// --- plan rows (FR-806)
const launch = {
    order: 1, app_id: 'org.gnome.TextEditor.desktop', action: 'launch', method: 'dbus',
    command: 'org.gnome.TextEditor', reason: '', monitor: 'eDP-1', rect: [10, 20, 800, 600],
    workspace: 1, state: ['maximized', 'odd'], documents: ['/home/u/a.txt'],
};
eq('launch row', planRow(launch), {
    title: '1. org.gnome.TextEditor.desktop',
    lines: ['will launch (org.gnome.TextEditor)', 'place: eDP-1, (10, 20) 800×600, workspace 2, maximized, odd',
        'document: /home/u/a.txt'],
});
eq('launch row without monitor', planRow({...launch, monitor: '', workspace: -1, state: [], documents: []}).lines[1],
    'place: no monitor, position will not be set');
eq('size unknown', planRow({...launch, rect: [0, 0, 0, 0], workspace: -1, state: []}).lines[1],
    'place: eDP-1, (0, 0), size unknown');
eq('skip row', planRow({order: 2, app_id: '', action: 'skip', reason: 'no .desktop file'}),
    {title: '2. (no AppID)', lines: ['will be skipped: no .desktop file']});
eq('already open row', planRow({order: 3, app_id: 'a', action: 'already_open'}).lines, ['already open, will be skipped']);
eq('plan heading', planHeading([launch, {action: 'skip'}]), '2 window(s), 1 to launch');

// --- notifications (FR-808, FR-812)
eq('restore summary', restoreSummary([{status: 'not_opened'}, {status: 'placed'}, {status: 'placed'}, {status: 'new'}]),
    '2 placed, 1 not opened, 1 new');
eq('empty restore', restoreSummary([]), 'nothing to restore');
eq('stop summary', stopSummary('work', 2, ['w1']), '2 window(s) saved to profile work\nw1');

// --- editing profiles (specs/profile-edit FR-901, FR-903, FR-908…FR-910)
eq('remove question', removeQuestion('work', launch, false), {
    heading: 'Remove org.gnome.TextEditor.desktop?',
    body: 'This window is removed from profile work. The other windows stay.',
});
eq('remove the last window', removeQuestion('work', {app_id: ''}, true), {
    heading: 'Remove (no AppID)?',
    body: 'This is the last window of profile work: the profile will be deleted too.',
});
eq('delete question', deleteQuestion('a\x1b').heading, 'Delete profile a\\x1b?');
eq('add summary', addSummary('work', 2, ['w\n1']), '2 window(s) added to profile work\nw\\x0a1');
for (const r of ['NothingRecorded', 'RecordWriteFailed', 'ShellRestarted', 'NoRecording'])
    eq(`${r} ends the recording`, appendEnds(r), true);
for (const r of ['RecordingMissing', 'RecordingInvalid', 'RestoreActive', 'ProfileInvalid', 'ExtensionBusy'])
    eq(`${r} keeps the recording`, appendEnds(r), false);

done();
