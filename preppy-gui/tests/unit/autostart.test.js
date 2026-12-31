// SPDX-License-Identifier: GPL-2.0-or-later
// Unit tests for src/autostart.js and waitActive (specs/autostart-profile
// FR-1105…FR-1108, AC-1108b).
// Run: gjs -m tests/unit/autostart.test.js (tools/unit-test.sh runs them on the test VM).
import {eq, done} from './lib.js';
import {startDecision, extensionProblem, cleanPlan, hexToken, Offer, offerText, clearedText,
    TOKEN_BYTES, OFFER_SECONDS, EXTENSION_WAIT_MS} from '../../src/autostart.js';
import {waitActive} from '../../src/extensionState.js';
import {deleteQuestion} from '../../src/text.js';

// FR-1105: the start checks.
const profiles = [{name: 'default', windows: 2, error: ''}, {name: 'coding-work', windows: 3, error: ''},
    {name: 'broken', windows: 0, error: 'invalid JSON'}];
eq('off', startDecision({profile: '', cleared: ''}, profiles), {kind: 'quit'});
eq('cleared', startDecision({profile: '', cleared: 'writing'}, profiles), {kind: 'cleared', profile: 'writing'});
eq('offer', startDecision({profile: 'coding-work', cleared: ''}, profiles), {kind: 'offer', profile: 'coding-work', windows: 3});
eq('unreadable profile', startDecision({profile: 'broken', cleared: ''}, profiles), {kind: 'error', profile: 'broken', error: 'invalid JSON'});
eq('not in the list', startDecision({profile: 'gone', cleared: ''}, profiles).kind, 'error');

// FR-1106: the messages of protocol §5.2.
eq('shell unreachable', extensionProblem(null).startsWith('GNOME Shell is not running'), true);
eq('not installed', extensionProblem({}), 'GNOME extension is not installed or is disabled (not installed); install or enable the extension');
eq('disabled', extensionProblem({state: 2, enabled: false}).includes('(disabled)'), true);
eq('screen locked', extensionProblem({state: 2, enabled: true}).includes('screen locked'), true);
eq('error', extensionProblem({state: 3, error: 'boom'}), 'GNOME extension is in an error state: boom');
eq('out of date', extensionProblem({state: 4}).includes('update the extension'), true);
eq('busy', extensionProblem({state: 7}).includes('state 7'), true);

// FR-1108: a clean plan.
eq('clean', cleanPlan({warnings: [], plan: [{action: 'launch'}, {action: 'already_open'}]}), true);
eq('warning', cleanPlan({warnings: ['monitor missing'], plan: [{action: 'launch'}]}), false);
eq('skipped window', cleanPlan({warnings: [], plan: [{action: 'launch'}, {action: 'skip'}]}), false);
eq('empty plan', cleanPlan({warnings: [], plan: []}), true);

// FR-1108, AC-1108b: the token.
eq('128 bits', TOKEN_BYTES * 8 >= 128, true);
eq('hex token', hexToken([0, 1, 255, 16, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 171]), '0001ff100000000000000000000000ab');
eq('too few bytes', hexToken([1, 2, 3]), null);
const o = new Offer();
const token = 'a'.repeat(32);
eq('no offer', o.take(token), false);
let threw = false;
try {
    o.start('x', 'short');
} catch {
    threw = true;
}
eq('a short token is refused', threw, true);
o.start('coding-work', token);
eq('pending', o.pending, true);
eq('no token', o.take(undefined), false);
eq('wrong token', o.take('b'.repeat(32)), false);
eq('still pending after wrong tokens', o.pending, true);
eq('right token', o.take(token), true);
eq('second use', o.take(token), false);
o.start('coding-work', token);
o.end();
eq('after the offer ended', o.take(token), false);

// FR-1107: times and texts.
eq('3 minutes', OFFER_SECONDS, 180);
eq('30 seconds', EXTENSION_WAIT_MS, 30000);
eq('offer text', offerText('coding-work', 3), {title: 'Restore profile coding-work?', body: '3 window(s)'});
eq('cleared text', clearedText('coding-work').title, 'Autostart turned off: profile coding-work not found');

// FR-1109: deleting the autostart profile says so.
eq('delete autostart profile', deleteQuestion('coding-work', true).body.endsWith('Autostart will be turned off.'), true);
eq('delete another profile', deleteQuestion('coding-work', false).body.includes('Autostart'), false);

// FR-1106: waitActive polls until ACTIVE or the time is up.
let slept = 0;
const sleep = ms => {
    slept += ms;
    return Promise.resolve();
};
const replies = [null, {state: 6}, {state: 1}];
const r1 = await waitActive(() => Promise.resolve(replies.shift()), sleep, 30000, 1000);
eq('active after two polls', [r1.active, slept], [true, 2000]);
slept = 0;
const r2 = await waitActive(() => Promise.resolve({state: 2, enabled: false}), sleep, 3000, 1000);
eq('not active in time', [r2.active, r2.info.state, slept], [false, 2, 3000]);

done();
