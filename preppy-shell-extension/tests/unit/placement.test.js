// SPDX-License-Identifier: GPL-2.0-or-later
// Unit tests for placement.js (restore T-302). Run without a shell:
// gjs -m tests/unit/placement.test.js (tools/unit-test.sh runs them on the test VM).
// Exit 0 if all pass, 1 otherwise.
import system from 'system';
import {KEY_TYPES, InvalidArgs, parsePlacement, planSteps, STEP_KEY, globalRect, isReady,
    MAX_WORKSPACE, MAX_COORD, isPlaceable} from '../../placement.js';

let failed = 0, passed = 0;
function eq(name, got, want) {
    const g = JSON.stringify(got), w = JSON.stringify(want);
    if (g === w) {
        passed++;
        print(`ok   ${name}`);
    } else {
        failed++;
        print(`FAIL ${name}: got ${g}, want ${w}`);
    }
}
function throwsInvalid(name, f) {
    try {
        f();
        failed++;
        print(`FAIL ${name}: no exception`);
    } catch (e) {
        eq(name, e instanceof InvalidArgs, true);
    }
}

// --- keys of §2.6 with their types
eq('KEY_TYPES', KEY_TYPES, {
    monitor: 's', rect: '(iiii)', workspace: 'i', on_all_workspaces: 'b', maximized: 'b',
    fullscreen: 'b', minimized: 'b', above: 'b', activate: 'b',
});

// --- parsePlacement
const all = [
    ['monitor', 's', 'HDMI-1'], ['rect', '(iiii)', [50, 60, 800, 600]], ['workspace', 'i', 2],
    ['on_all_workspaces', 'b', false], ['maximized', 'b', true], ['fullscreen', 'b', false],
    ['minimized', 'b', false], ['above', 'b', true], ['activate', 'b', true],
];
eq('all known keys parsed', parsePlacement(all), {
    placement: {
        monitor: 'HDMI-1', rect: [50, 60, 800, 600], workspace: 2, on_all_workspaces: false,
        maximized: true, fullscreen: false, minimized: false, above: true, activate: true,
    },
    unknown: [],
});
eq('empty placement', parsePlacement([]), {placement: {}, unknown: []});
eq('unknown keys returned sorted, known ones kept',
    parsePlacement([['zeta', 's', 'x'], ['above', 'b', false], ['alpha', 'i', 1]]),
    {placement: {above: false}, unknown: ['alpha', 'zeta']});
// A wrong type of a known key refuses everything, even with unknown keys present.
for (const [key, type, value] of [
    ['monitor', 'i', 1], ['rect', '(ii)', [1, 2]], ['rect', 'ai', [1, 2, 3, 4]], ['workspace', 'u', 1],
    ['maximized', 's', 'true'], ['activate', 'i', 1], ['on_all_workspaces', 'v', true],
])
    throwsInvalid(`wrong type ${key}:${type}`, () => parsePlacement([['x', 's', ''], [key, type, value]]));
throwsInvalid('workspace -1', () => parsePlacement([['workspace', 'i', -1]]));
eq('workspace 0 is valid', parsePlacement([['workspace', 'i', 0]]).placement, {workspace: 0});
throwsInvalid('empty monitor', () => parsePlacement([['monitor', 's', '']]));
eq('rect with w = 0 is valid (size unchanged)', parsePlacement([['rect', '(iiii)', [5, 6, 0, 0]]]).placement,
    {rect: [5, 6, 0, 0]});
eq('negative position is valid', parsePlacement([['rect', '(iiii)', [-10, -5, 100, 100]]]).placement,
    {rect: [-10, -5, 100, 100]});

// --- planSteps: the order of §2.6
eq('full order (Spike 06)', planSteps(parsePlacement(all).placement),
    ['unminimize', 'workspace', 'unstick', 'unmake_fullscreen', 'monitor', 'rect', 'maximize',
        'make_above', 'activate']);
eq('unminimize first, then workspace; un-maximize/-fullscreen before monitor and rect',
    planSteps({minimized: false, workspace: 1, maximized: false, fullscreen: false, monitor: 'M', rect: [0, 0, 1, 1]}),
    ['unminimize', 'workspace', 'unmaximize', 'unmake_fullscreen', 'monitor', 'rect']);
eq('maximize / fullscreen after rect, then above, minimize, activate last',
    planSteps({activate: true, minimized: true, above: true, fullscreen: true, maximized: true, rect: [0, 0, 0, 0]}),
    ['rect', 'maximize', 'make_fullscreen', 'make_above', 'minimize', 'activate']);
eq('stick right after workspace', planSteps({on_all_workspaces: true, workspace: 0}), ['workspace', 'stick']);
eq('unstick, unmake_above', planSteps({on_all_workspaces: false, above: false}), ['unstick', 'unmake_above']);
eq('activate false is ignored', planSteps({activate: false}), []);
eq('nothing requested, nothing done', planSteps({}), []);
eq('every step has a key', planSteps(parsePlacement(all).placement).every(s => STEP_KEY[s] !== undefined), true);
eq('each key of a step is a known key', Object.values(STEP_KEY).every(k => k in KEY_TYPES), true);

// --- globalRect: relative to the monitor's top-left corner (AC-306b)
eq('second monitor + (50, 60)', globalRect([50, 60, 800, 600], {x: 1280, y: 0}), [1330, 60, 800, 600]);
eq('first monitor', globalRect([0, 0, 0, 0], {x: 0, y: 0}), [0, 0, 0, 0]);

// --- isReady
eq('mapped', isReady(true, 0, 0), true);
eq('not mapped, 0x0 (Wayland before the first buffer)', isReady(false, 0, 0), false);
eq('not mapped, known size (X11 CSD)', isReady(false, 640, 480), true);
eq('not mapped, one side 0', isReady(false, 640, 0), false);

// --- limits (security audit F-04, F-10)
eq('workspace MAX_WORKSPACE is valid', parsePlacement([['workspace', 'i', MAX_WORKSPACE]]).placement,
    {workspace: MAX_WORKSPACE});
throwsInvalid('workspace MAX_WORKSPACE + 1', () => parsePlacement([['workspace', 'i', MAX_WORKSPACE + 1]]));
throwsInvalid('workspace 2^31-1', () => parsePlacement([['workspace', 'i', 2147483647]]));
eq('rect at the limits is valid', parsePlacement([['rect', '(iiii)', [-MAX_COORD, MAX_COORD, MAX_COORD, 0]]]).placement,
    {rect: [-MAX_COORD, MAX_COORD, MAX_COORD, 0]});
throwsInvalid('rect x beyond MAX_COORD', () => parsePlacement([['rect', '(iiii)', [MAX_COORD + 1, 0, 1, 1]]]));
throwsInvalid('rect y below -MAX_COORD', () => parsePlacement([['rect', '(iiii)', [0, -MAX_COORD - 1, 1, 1]]]));
throwsInvalid('rect negative width', () => parsePlacement([['rect', '(iiii)', [0, 0, -1, 1]]]));
throwsInvalid('rect huge height', () => parsePlacement([['rect', '(iiii)', [0, 0, 1, 2147483647]]]));

// --- isPlaceable (F-10)
eq('NORMAL is placeable', isPlaceable(false, 'NORMAL'), true);
eq('DIALOG is placeable', isPlaceable(false, 'DIALOG'), true);
eq('override-redirect is not', isPlaceable(true, 'NORMAL'), false);
eq('DESKTOP is not', isPlaceable(false, 'DESKTOP'), false);
eq('DOCK is not', isPlaceable(false, 'DOCK'), false);
eq('unknown type is not', isPlaceable(false, undefined), false);

print(`${passed} passed, ${failed} failed`);
system.exit(failed ? 1 : 0);
