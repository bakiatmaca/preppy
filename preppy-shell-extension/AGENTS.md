# preppy-shell-extension
GNOME Shell extension for Preppy (GJS, ESM). Purpose: window detection and placement.
No event subscriptions. Design: ../preppy/docs/design.md (K1, K11, K12)
Contract with the daemon: ../preppy/docs/protocol.md

## Commands
- Test (in a VM, using a nested headless shell): `tools/nested-test.sh`
- Test on GNOME 50: `tools/build-gnome50-image.sh` once, then `NESTED_IMAGE=localhost/preppy-gnome50:44 tools/nested-test.sh`
  (also `tools/integration-test.sh`)
- Unit tests (pure modules, `gjs -m`): `tools/unit-test.sh` (copies to the VM and runs there) or
  `tools/unit-test.sh --local` (where gjs is installed: CI, a Fedora 44 or 45 container, the VM)
- Metadata check: `gjs -m tools/check-metadata.js metadata.json`
- CI: job `extension` in `../.github/workflows/ci.yml` (owner: preppy, `../preppy/specs/ci-js-tests`).
  Reproduce on the VM: run the job's `run:` steps with `podman run --rm` in the image pinned there,
  on a temporary copy of the repository with `.git`; delete the copy afterwards.

## Rules
- Target: GNOME Shell 50 and 51 (gnome-shell 51.1, mutter 51.2; gnome-shell 50.7, mutter 50.7 in the GNOME 50
  test image). Do not write APIs from memory; verify them against gjs.guide and the source code of both versions. Use ESM; do not use `imports.*`.
- `disable()` must be synchronous.
- Do not modify `protocol.md`; stop and ask if changes are required.
- The first line of every new source file must be: `// SPDX-License-Identifier: GPL-2.0-or-later`
- Permitted git commands: `status`, `diff`, `log`, `show`. Commits are to be performed by the user.

## Test VM
- `ssh preppy-vm '<command>'`. No `sudo` or package installations; do not touch the host session.
- The nested shell should only be run within the VM (as it may interfere with the host session's portals).
