// SPDX-License-Identifier: GPL-2.0-or-later
// Unit tests for src/extensionState.js (specs/gui FR-803, AC-803a…c).
// Run: gjs -m tests/unit/extensionState.test.js
import {eq, done} from './lib.js';
import {decide, stateOf, GO_ON, ASK, NOT_LOADED_QUIT} from '../../src/extensionState.js';

eq('shell unreachable', decide(null, true), GO_ON);
eq('active', decide({state: 1, enabled: true}, true), GO_ON);
eq('disabled (INACTIVE)', decide({state: 2, enabled: false}, true), ASK);
eq('disabled (INITIALIZED)', decide({state: 6}, true), ASK);
eq('screen locked: no question', decide({state: 2, enabled: true}, true), GO_ON);
eq('error state: daemon reports', decide({state: 3, enabled: true}, true), GO_ON);
eq('unknown uuid, system copy: not loaded', decide({}, true), NOT_LOADED_QUIT);
eq('unknown uuid, no copy: daemon reports', decide({}, false), GO_ON);
eq('non-integer state', stateOf({state: 1.5}), null);
eq('state of wrong type', stateOf({state: '1'}), null);

done();
