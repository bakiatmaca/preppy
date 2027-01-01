# GNOME 50 support – Requirements

## Goal
Preppy is officially supported on Fedora 44 (GNOME 50) and Fedora 45 (GNOME 51) with the same
package and the same source code. GNOME 50 support adds no new code path: it comes from version
declarations, package dependencies and a reproducible test environment, so the behaviour is the
same on both releases and is verified by CI.

## In scope
- Extension declaration: `shell-version` in `preppy-shell-extension/metadata.json` is `["50", "51"]`.
- Test variants: `tests/ext-out-of-date` declares a version that neither GNOME 50 nor 51 loads
  (`"49"`); `tests/ext-error` is loaded on both.
- Packaging: `packaging/preppy.spec` requires `gnome-shell >= 50`; the same spec builds an RPM
  for Fedora 44.
- GNOME 50 test environment: a script that builds the Fedora 44 container image on the test VM;
  `tools/nested-test.sh` and `tools/integration-test.sh` can run against that image.
- The false positive of `tests/no-outgoing.sh` in the GNOME 50 container (a call made by
  gnome-shell itself) is removed.
- CI: unit tests and the metadata check also run on Fedora 44; `tools/check-metadata.js`
  requires both "50" and "51".
- Documentation: the target lines of the AGENTS.md files are updated; a change suggestion for
  `docs/design.md` is written for the user.

## Out of scope
- A real-session test on a Fedora 44 VM (log out and back in, RPM install, the K18 flow).
- Nested shell tests in CI: the GNOME 50 nested tests run only on the test VM.
- A version-specific code path: Preppy's source code does not branch on the GNOME version. If a
  release behaves differently, work stops and the user is asked.
- GNOME 49 and earlier, GNOME 52 and later.
- Upload to extensions.gnome.org (already out of scope, design.md K15).
- Publishing the Fedora 44 RPM (COPR or a repository): the package only has to build.
- The "GNOME Shell 51 …" source references in code comments are not changed.

## Requirements
Approved by the user on 2027-01-01.

- **FR-1301** `preppy-shell-extension/metadata.json` MUST declare `"shell-version": ["50", "51"]`.
- **FR-1302** `tools/check-metadata.js` MUST fail unless `shell-version` contains both `"50"` and
  `"51"`.
- **FR-1303** `tests/ext-out-of-date/metadata.json` MUST declare only `"49"`, and
  `tests/ext-error/metadata.json` MUST declare `["50", "51"]`, so that `tools/integration-test.sh`
  reports `ExtensionOutOfDate` and `ExtensionError` on both GNOME 50 and GNOME 51.
- **FR-1304** `packaging/preppy.spec` MUST require `gnome-shell >= 50` and MUST build with
  `rpmbuild` in a Fedora 44 and a Fedora 45 container, with no `rpmlint` errors on either.
  (Fedora 44's gnome-shell 50 also requires `gtk4` and `libadwaita >= 1.5.0`, so the FR-406
  reasoning for not naming the libraries still holds.)
- **FR-1305** A script in `preppy-shell-extension/tools/` MUST build the GNOME 50 test image on the
  test VM from a `fedora:44` base pinned by digest, with a fixed package list. Running it again
  MUST rebuild the image without a manual step.
- **FR-1306** `tools/nested-test.sh` and `tools/integration-test.sh` MUST accept an image name
  (e.g. `NESTED_IMAGE`). When it is set, the nested session MUST run in that image on the test VM,
  and every existing scenario MUST pass there. When it is unset, the behaviour MUST be unchanged.
- **FR-1307** `tests/no-outgoing.sh` MUST pass on GNOME 50 and GNOME 51, and MUST still fail when
  the extension itself makes a method call before the first incoming `GetWindows`.
- **FR-1308** CI MUST run the `extension` and `gui` unit tests and the metadata check in a
  Fedora 44 container pinned by digest, in addition to Fedora 45. A failure on either release
  MUST fail the workflow.
- **FR-1309** The AGENTS.md files (root, extension, GUI) and the READMEs (root, `preppy/`,
  extension) MUST name GNOME 50 and 51 as supported targets. `docs/design.md` is not edited: a
  change suggestion MUST be given to the user.
- **FR-1310** This spec amends `specs/packaging` FR-406 (`gnome-shell >= 50`) and
  `specs/ci-js-tests` FR-1206 and its out-of-scope line (Fedora 44 added). Those requirements MUST
  be updated to match, with a note that points to this spec.

## Acceptance criteria
Approved by the user on 2027-01-01.

- **AC-1301** (FR-1301) Given the repository, When `metadata.json` is read, Then `shell-version` is
  exactly `["50", "51"]`.
- **AC-1302** (FR-1302) Given `metadata.json` with, in turn, `shell-version` `["51"]`, `["50"]` and
  `["49"]`, When `gjs -m tools/check-metadata.js` runs, Then it fails in all three cases; with
  `["50", "51"]` it passes.
- **AC-1303** (FR-1303) Given the GNOME 50 image and, separately, the VM's GNOME 51, When
  `tools/integration-test.sh` runs, Then the out-of-date run reports `ExtensionOutOfDate` with its
  own exit code, the ext-error run reports `ExtensionError`, and the result is `RESULT: PASS` on
  both.
- **AC-1304** (FR-1304) Given Fedora 44 and Fedora 45 containers with `rpm-build`, `rpmlint` and the
  spec's BuildRequires, When the RPM is built from the `make dist` archives, Then `rpmbuild`
  succeeds and `rpmlint` reports 0 errors on both, and `rpm -qp --requires` lists
  `gnome-shell >= 50`.
- **AC-1305** (FR-1305) Given the test VM with no GNOME 50 image, When the image script runs twice in
  a row, Then both runs succeed, and `gnome-shell --version` in the image prints `GNOME Shell 50.x`.
- **AC-1306a** (FR-1306) Given `NESTED_IMAGE` set to the GNOME 50 image, When every scenario of
  `tests/` runs (smoke, interface, no-outgoing, caller-smoke, caller-exit, caller-check,
  get-windows, frame-rect, place-window) and `tools/integration-test.sh` runs, Then every run ends
  with `RESULT: PASS`, and the main session state check passes.
- **AC-1306b** (FR-1306) Given `NESTED_IMAGE` unset, When the same runs are made, Then every run ends
  with `RESULT: PASS` on the VM's GNOME 51, as before the change.
- **AC-1307** (FR-1307) Given a temporary extension variant that calls `GetNameOwner` in `enable()`,
  When `tests/no-outgoing.sh` runs with it on GNOME 50 and on GNOME 51, Then it fails on both; with
  the real extension it passes on both.
- **AC-1308** (FR-1308) Given a temporary failing unit test, When the workflow runs, Then both the
  Fedora 44 and the Fedora 45 jobs are red; without it, all jobs are green.
- **AC-1309** (FR-1309) Given the repository, When `grep -rn "GNOME Shell 51\|GNOME 51"` runs over
  the AGENTS.md files and the READMEs, Then every match also names GNOME 50 (or is a source
  reference); the `docs/design.md` suggestion is in the reply to the user.
- **AC-1310** (FR-1310) Given `specs/packaging/requirements.md` and `specs/ci-js-tests/requirements.md`,
  When they are read, Then FR-406 says `gnome-shell >= 50`, FR-1206 and the out-of-scope line
  include Fedora 44 / GNOME 50, and each change has a note that points to `specs/gnome50-support`.

## Background (findings of 2027-01-01)
Checked on the test VM in a Fedora 44 container (GNOME Shell 50.7, mutter 50.7, gjs 1.88.1,
GTK 4.22.5, libadwaita 1.9.4), run with `--userns=keep-id --security-opt label=disable` and the
VM's system bus socket (gnome-shell needs logind at start-up), on a temporary copy of the
extension repository with `shell-version` `["50", "51"]`:
- every nested scenario and `tools/integration-test.sh` passed, except `tests/no-outgoing.sh`: it
  saw `GetNameOwner("org.gnome.Settings.SearchProvider")`, sent by gnome-shell itself on the shared
  connection (no gnome-control-center in the container); on the VM's GNOME 51 the same scenario
  saw no such call;
- the extension and GUI unit tests passed; the GUI started on the nested display without errors
  (no preppyd);
- all used Meta/Shell/Gtk/Gdk/Adw symbols exist, and the signatures of the used methods are
  identical to GNOME 51 (typelib comparison);
- `misc/extensionUtils.js`, `misc/fileUtils.js` and `ui/shellDBus.js` are identical in 50.7 and
  51.2; `ui/extensionSystem.js` of 51 only adds the async-`disable()` error and an enable mutex;
- Fedora 44: golang 1.26.12 (go.mod: 1.26.11), toolbox 0.4, nautilus 50.5 (has
  `OpenWindowsWithLocations`).

## Open questions
- ~~`tests/no-outgoing.sh` on GNOME 50~~ **Decision (user, 2027-01-01):** add gnome-control-center
  to the GNOME 50 image; the scenario is not changed. **Revised (user, 2027-01-01):** that did not
  work (gnome-shell already requires gnome-control-center; the lookup stays), so the scenario does
  not count the shell's own GetNameOwner for a search provider's BusName (read from
  `gnome-shell/search-providers/*.ini`); gnome-control-center is not listed in the image script.
- ~~`NESTED_IMAGE` with `--security-opt label=disable` and the VM's system bus socket~~
  **Decision (user, 2027-01-01):** accepted as a permanent mode, only on the test VM; the tool
  documents the risk in a comment.
- ~~Name of the image script and tag~~ **Decision (user, 2027-01-01):**
  `preppy-shell-extension/tools/build-gnome50-image.sh`, image `localhost/preppy-gnome50:44`.
- ~~CI layout~~ **Decision (user, 2027-01-01):** a Fedora 44 / 45 matrix on the existing
  `extension` and `gui` jobs, each image pinned by digest.
- ~~When is GNOME 50 dropped?~~ **Decision (user, 2027-01-01):** decided when GNOME 52 support is
  requested: at that point it is checked whether GNOME 50 is dropped.
