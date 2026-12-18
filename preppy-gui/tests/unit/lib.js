// SPDX-License-Identifier: GPL-2.0-or-later
// Tiny assertion helpers for the unit tests (run with gjs -m; no GTK).
import system from 'system';

let failed = 0, passed = 0;

export function eq(name, got, want) {
    const g = JSON.stringify(got), w = JSON.stringify(want);
    if (g === w) {
        passed++;
        print(`ok   ${name}`);
    } else {
        failed++;
        print(`FAIL ${name}: got ${g}, want ${w}`);
    }
}

export function done() {
    print(`${passed} passed, ${failed} failed`);
    system.exit(failed ? 1 : 0);
}
