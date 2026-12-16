// SPDX-License-Identifier: GPL-2.0-or-later
// Pure part of the caller check (FR-102, docs/protocol.md §2.2 steps 4-5).
// No dependency on gnome-shell, GSettings, GLib or the bus: the extension reads
// /proc/<pid>/exe and PREPPY_DEV_DAEMON (GLib.getenv) itself and passes the strings here.

export const DELETED_SUFFIX = ' (deleted)';

// Fixed allow-list entries (FR-102).
export const FIXED_PATHS = Object.freeze(['/usr/bin/preppyd', '/usr/libexec/preppyd']);

// Strip " (deleted)" once, only when the string ends with exactly that suffix.
// The kernel appends it to /proc/<pid>/exe when the binary was replaced or removed.
export function trimDeleted(raw) {
    return raw.endsWith(DELETED_SUFFIX) ? raw.slice(0, -DELETED_SUFFIX.length) : raw;
}

// True when exe is exactly one of FIXED_PATHS, or exactly devPath when devPath is a
// non-empty string. No normalisation: no trailing-slash, case, "//" or symlink handling.
// Strings come from GLib as UTF-8, so string equality is byte equality.
export function isAllowed(exe, devPath) {
    if (typeof exe !== 'string' || exe === '')
        return false;
    if (FIXED_PATHS.includes(exe))
        return true;
    return typeof devPath === 'string' && devPath !== '' && exe === devPath;
}

// processState(statText) → the state letter of /proc/<pid>/stat (field 3), or '' if the
// text cannot be parsed. comm (field 2) may contain spaces and ')': the state follows the
// last ')'.
export function processState(statText) {
    if (typeof statText !== 'string')
        return '';
    const i = statText.lastIndexOf(')');
    if (i < 0 || statText[i + 1] !== ' ')
        return '';
    return statText.slice(i + 2, i + 3);
}

// identityProblem(fact) → null when the facts of an allowed caller also pass the identity
// checks, otherwise the reason (security audit F-01, F-02; docs/protocol.md §2.2 step 5):
//   ourNs, theirNs: /proc/self/ns/mnt and /proc/<pid>/ns/mnt link targets. The exe path
//     means the same file only in the same mount namespace: a bind mount in a private
//     namespace or a container does not pass.
//   state: processState of the caller. A stopped process ('T', 't') does not pass: a
//     process stopped right after exec of the daemon path while another process uses
//     its connection.
//   devCaller: the exe matched PREPPY_DEV_DAEMON, not a fixed path.
//   ownsName: the sender is the owner of io.github.bakiatmaca.Preppy. Required for a fixed
//     path: a process that connected first and exec'd preppyd later does not own the name
//     while the real daemon runs. The development path is exempt (dev tools and tests
//     call without the name).
export function identityProblem({ourNs, theirNs, state, devCaller, ownsName}) {
    if (!ourNs || ourNs !== theirNs)
        return `mount namespace ${theirNs || '?'} is not ${ourNs || '?'}`;
    if (state === '' || state === 'T' || state === 't')
        return `process state ${state || '?'}`;
    if (!devCaller && ownsName !== true)
        return 'caller does not own io.github.bakiatmaca.Preppy';
    return null;
}
