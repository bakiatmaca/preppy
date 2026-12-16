# preppy-shell-extension
GNOME Shell extension for Preppy (GJS, ESM). Purpose: window detection and placement.
No event subscriptions. Design: ../preppy/docs/design.md (K1, K11, K12)
Contract with the daemon: ../preppy/docs/protocol.md

## Commands
- Test (in a VM, using a nested headless shell): `tools/nested-test.sh`

## Rules
- Target: GNOME Shell 51 (gnome-shell 51.1, mutter 51.2). Do not write APIs from memory; 
verify them against gjs.guide and the source code of the installed version. Use ESM; do not use `imports.*`.
- `disable()` must be synchronous.
- Do not modify `protocol.md`; stop and ask if changes are required.
- The first line of every new source file must be: `// SPDX-License-Identifier: GPL-2.0-or-later`
- Permitted git commands: `status`, `diff`, `log`, `show`. Commits are to be performed by the user.

## Test VM
- `ssh preppy-vm '<command>'`. No `sudo` or package installations; do not touch the host session.
- The nested shell should only be run within the VM (as it may interfere with the host session's portals).
