// SPDX-License-Identifier: GPL-2.0-or-later
// Unit tests for callerCheck.js (T-033). Run without a shell: gjs -m tests/unit/callerCheck.test.js
// (tools/unit-test.sh runs them on the test VM). Exit 0 if all pass, 1 otherwise.
import system from 'system';
import {trimDeleted, isAllowed, FIXED_PATHS, processState, identityProblem} from '../../callerCheck.js';

let failed = 0, passed = 0;
function eq(name, got, want) {
    if (got === want) {
        passed++;
        print(`ok   ${name}`);
    } else {
        failed++;
        print(`FAIL ${name}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
    }
}

const DEV = '/home/u/preppy-nested/bin/preppyd-dev';
const NO_DEV = [['undefined', undefined], ['empty', ''], ['null', null]];

// --- allow-list content
eq('FIXED_PATHS is exactly the two fixed paths', JSON.stringify(FIXED_PATHS),
    JSON.stringify(['/usr/bin/preppyd', '/usr/libexec/preppyd']));

// --- fixed paths accepted, with or without devPath
for (const p of ['/usr/bin/preppyd', '/usr/libexec/preppyd']) {
    for (const [n, d] of NO_DEV)
        eq(`accept ${p} (devPath ${n})`, isAllowed(p, d), true);
    eq(`accept ${p} (devPath set)`, isAllowed(p, DEV), true);
}

// --- trimDeleted
eq('trim " (deleted)" once', trimDeleted('/usr/bin/preppyd (deleted)'), '/usr/bin/preppyd');
eq('trim twice-suffixed only once', trimDeleted('/usr/bin/preppyd (deleted) (deleted)'),
    '/usr/bin/preppyd (deleted)');
eq('no suffix: unchanged', trimDeleted('/usr/bin/preppyd'), '/usr/bin/preppyd');
eq('suffix in the middle: unchanged', trimDeleted('/usr/bin/preppyd (deleted)/x'),
    '/usr/bin/preppyd (deleted)/x');
eq('"(deleted)" without space: unchanged', trimDeleted('/usr/bin/preppyd(deleted)'),
    '/usr/bin/preppyd(deleted)');
eq('" (Deleted)" other case: unchanged', trimDeleted('/usr/bin/preppyd (Deleted)'),
    '/usr/bin/preppyd (Deleted)');
eq('trailing space after suffix: unchanged', trimDeleted('/usr/bin/preppyd (deleted) '),
    '/usr/bin/preppyd (deleted) ');
eq('only the suffix: empty', trimDeleted(' (deleted)'), '');

// --- trim + check (AC-102d logic)
for (const p of ['/usr/bin/preppyd', '/usr/libexec/preppyd'])
    eq(`accept ${p} (deleted) after trim`, isAllowed(trimDeleted(`${p} (deleted)`), undefined), true);
eq('accept dev path (deleted) after trim', isAllowed(trimDeleted(`${DEV} (deleted)`), DEV), true);
eq('reject (deleted) (deleted) after one trim',
    isAllowed(trimDeleted('/usr/bin/preppyd (deleted) (deleted)'), undefined), false);
eq('reject untrimmed (deleted)', isAllowed('/usr/bin/preppyd (deleted)', undefined), false);

// --- similar but different paths rejected (AC-102e logic)
const SIMILAR = ['/usr/bin/preppyd2', '/usr/libexec/preppyd2', '/tmp/preppyd',
    '/usr/bin/preppyd/', '/usr/libexec/preppyd/', '/usr/bin//preppyd', '/usr//bin/preppyd',
    '/usr/bin/./preppyd', '/usr/sbin/../bin/preppyd', 'usr/bin/preppyd', '/usr/bin/preppyd ',
    ' /usr/bin/preppyd', '/usr/bin/Preppyd', '/usr/local/bin/preppyd', '/usr/bin/preppy',
    '/usr/bin/preppyd\n', '/usr/bin/preppyd\0'];
for (const p of SIMILAR) {
    eq(`reject ${JSON.stringify(p)} (no devPath)`, isAllowed(p, undefined), false);
    eq(`reject ${JSON.stringify(p)} (devPath set)`, isAllowed(p, DEV), false);
}

// --- devPath
eq('accept devPath exactly', isAllowed(DEV, DEV), true);
for (const [n, d] of NO_DEV)
    eq(`reject dev path when devPath ${n}`, isAllowed(DEV, d), false);
eq('reject devPath + "/"', isAllowed(`${DEV}/`, DEV), false);
eq('reject devPath prefix', isAllowed('/home/u/preppy-nested/bin/preppyd', DEV), false);
eq('reject other path with devPath set', isAllowed('/tmp/preppyd', DEV), false);
eq('reject empty exe with empty devPath', isAllowed('', ''), false);
eq('reject empty exe with devPath unset', isAllowed('', undefined), false);
eq('reject non-string exe (null)', isAllowed(null, DEV), false);
eq('reject non-string exe (undefined)', isAllowed(undefined, undefined), false);

// --- processState
eq('state after comm', processState('42 (preppyd) S 1 42'), 'S');
eq('comm with ") T "', processState('42 (a) T (b) R 1 42'), 'R');
eq('stopped', processState('42 (preppyd) T 1'), 'T');
eq('unparsable', processState('garbage'), '');
eq('non-string', processState(undefined), '');

// --- identityProblem (security audit F-01, F-02)
const OK = {ourNs: 'mnt:[1]', theirNs: 'mnt:[1]', state: 'S', devCaller: false, ownsName: true};
eq('fixed path, same ns, running, owns name', identityProblem(OK), null);
eq('other mount namespace', identityProblem({...OK, theirNs: 'mnt:[2]'}) !== null, true);
eq('namespace unreadable', identityProblem({...OK, theirNs: ''}) !== null, true);
eq('own namespace unreadable', identityProblem({...OK, ourNs: '', theirNs: ''}) !== null, true);
eq('stopped (T)', identityProblem({...OK, state: 'T'}) !== null, true);
eq('traced (t)', identityProblem({...OK, state: 't'}) !== null, true);
eq('state unknown', identityProblem({...OK, state: ''}) !== null, true);
eq('fixed path without the name', identityProblem({...OK, ownsName: false}) !== null, true);
eq('dev path without the name', identityProblem({...OK, devCaller: true, ownsName: false}), null);
eq('dev path, other namespace', identityProblem({...OK, devCaller: true, theirNs: 'mnt:[2]'}) !== null, true);

print(`\ncallerCheck: ${passed} passed, ${failed} failed`);
system.exit(failed ? 1 : 0);
