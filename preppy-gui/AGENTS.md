# preppy-gui
GTK4/libadwaita application of Preppy (GJS, ESM): profile list, restore plan + confirmation,
recording mode with a notification. A client of preppyd's `io.github.bakiatmaca.Preppy1`, like the CLI.
Requirements: ../preppy/specs/gui/requirements.md · Tasks: ../preppy/specs/gui/tasks.md
Contract with the daemon: ../preppy/docs/protocol.md §3

## Commands
- Unit tests (GTK-free modules, `gjs -m`): `tools/unit-test.sh` (copies to the VM and runs there) or
  `tools/unit-test.sh --local` (where gjs is installed: CI, a Fedora 44 or 45 container, the VM)
- CI: job `gui` in `../.github/workflows/ci.yml` (owner: preppy, `../preppy/specs/ci-js-tests`): unit tests,
  `make check-desktop`, `make dist` check. Reproduce on the VM as in `../preppy-shell-extension/AGENTS.md`.
- Install tree: `make install DESTDIR=<dir>`; `.desktop` check: `make check-desktop` (on the VM)
- `src/messages.js` is generated: `cd ../preppy && go test ./internal/extproto/ -run TestGUIMessages -update-gui`

## Rules
- Target: GNOME 50 and 51 (GTK 4, libadwaita 1, gjs). Do not write APIs from memory; verify them against
  gjs.guide and the installed versions on the VM and in the GNOME 50 test image. Use ESM; do not use `imports.*`.
- Every string from the daemon goes through `clean()` (src/text.js) and is shown without Pango markup
  (`use_markup: false` on Adw rows; specs/gui FR-814).
- Do not edit `src/messages.js` by hand.
- Do not modify `../preppy/docs/protocol.md`; stop and ask if changes are required.
- The first line of every new source file must be: `// SPDX-License-Identifier: GPL-2.0-or-later`
- Permitted git commands: `status`, `diff`, `log`, `show`. Commits are to be performed by the user.

## Test VM
- `ssh preppy-vm '<command>'`. No `sudo` or package installations; ask before changing VM state.
