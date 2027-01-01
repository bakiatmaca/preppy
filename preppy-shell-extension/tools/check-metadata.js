// SPDX-License-Identifier: GPL-2.0-or-later
// Static check of metadata.json for CI (preppy specs/ci-js-tests FR-1206): valid JSON, a non-empty
// string "uuid", and a "shell-version" array that contains "51".
//
// Usage: gjs -m tools/check-metadata.js [path]   (default: metadata.json)
// Exit:  0 if every check passed, 1 otherwise; one "FAIL" line per failed check.
import GLib from 'gi://GLib';
import system from 'system';

const SHELL_VERSION = '51';

const path = ARGV[0] ?? 'metadata.json';
const failures = [];

let meta = null;
try {
    const [, bytes] = GLib.file_get_contents(path);
    meta = JSON.parse(new TextDecoder().decode(bytes));
} catch (e) {
    failures.push(`${path}: not readable as JSON (${e.message})`);
}

if (meta !== null) {
    if (typeof meta !== 'object' || Array.isArray(meta)) {
        failures.push(`${path}: top level is not an object`);
    } else {
        if (typeof meta.uuid !== 'string' || meta.uuid === '')
            failures.push(`${path}: "uuid" is missing or not a non-empty string`);
        const sv = meta['shell-version'];
        if (!Array.isArray(sv) || !sv.includes(SHELL_VERSION))
            failures.push(`${path}: "shell-version" is not an array containing "${SHELL_VERSION}"`);
    }
}

for (const f of failures)
    print(`FAIL ${f}`);
print(failures.length ? 'metadata: FAIL' : 'metadata: PASS');
system.exit(failures.length ? 1 : 0);
