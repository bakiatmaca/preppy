# CI for the GJS unit tests – Requirements

## Goal
Every push and pull request runs the GJS unit tests of preppy-shell-extension and preppy-gui and cheap
static checks automatically, in the same Fedora 45 and Fedora 44 environments as the targets (Fedora 44 added by
`specs/gnome50-support`), so that a regression in the
extension's caller check logic (K19) or in the GUI's pure modules fails CI. The same check can be
reproduced on preppy-vm in a container.

## In scope
- The unit tests of the extension: `preppy-shell-extension/tests/unit/*.test.js`, run with `gjs -m`.
- The unit tests of the GUI: `preppy-gui/tests/unit/*.test.js`, run with `gjs -m`.
- Two new jobs in `.github/workflows/ci.yml`, in a `fedora:45` container image pinned by digest (and, as a
  matrix, `fedora:44`: `specs/gnome50-support` FR-1308).
- A local run mode of both `tools/unit-test.sh` scripts, so that CI, the VM and the container run the same
  script with the same test list.
- Static checks: `make check-desktop` (desktop-file-validate) for the GUI; for the extension, `metadata.json`
  is valid JSON, has a `uuid` and lists "50" and "51" in `shell-version` (amended by `specs/gnome50-support` FR-1302/FR-1310).
- `make dist` check in both projects: the archive is built and contains no development-only files
  (`tests/`, `tools/`, `AGENTS.md`, `SECURITY_*.md`).
- Verification on preppy-vm with the same image in a podman or toolbox container, with the same commands.
- Documentation: the commands and the CI line in the root AGENTS.md and in the AGENTS.md of both projects
  (with the user's approval).

## Out of scope
- Nested shell integration tests (`caller-check.sh`, `place-window.sh`, `tools/nested-test.sh` …): phase 2,
  needs a separate spike.
- The input gathering in `extension.js` (`/proc` reads, mount namespace, bus name ownership): only
  integration tests can verify it. K19 is covered only partly by unit tests; this is accepted.
- GTK-dependent GUI modules (`mainWindow.js`, `ui.js`, `addWindow.js` …) and running the GUI on screen.
- Lint and formatting (eslint, shellcheck): a new tool and a new dependency.
- The RPM build and `rpmlint`: they stay in the toolbox container on the VM.
- Environments other than Fedora 44 and Fedora 45 (Ubuntu gjs, other GNOME releases). Fedora 44 (GNOME 50) was
  added by `specs/gnome50-support` FR-1308/FR-1310 on 2027-01-01.
- Changes to the existing Go jobs (build, vet, gofmt, test, govulncheck).
- The remote behaviour of the VM scripts (copy over ssh, clean-up): unchanged; only a local mode is added.

## Requirements
- **FR-1201** Local mode: both `tools/unit-test.sh` scripts (preppy-shell-extension, preppy-gui) MUST accept
  `--local`. In this mode there is no ssh and no copy: each `tests/unit/*.test.js` file is run with `gjs -m`
  in the project directory, with `DBUS_SESSION_BUS_ADDRESS` unset and a 60 s timeout. The script MUST exit 0
  if every file exited 0, otherwise 1, and print the same per-file `exit=` lines and the `RESULT: PASS|FAIL`
  line as the remote mode. Without `--local` the behaviour MUST stay as it is today.
- **FR-1202** One test list: the files under test MUST be defined in one place per project (the glob
  `tests/unit/*.test.js`); the local and the remote mode MUST use the same list. If there is no test file,
  both modes MUST exit 1.
- **FR-1203** CI jobs: `.github/workflows/ci.yml` MUST run two jobs, `extension` and `gui`, on `push`,
  `pull_request`, `schedule` and `workflow_dispatch`. Both MUST run in a `registry.fedoraproject.org/fedora:45`
  image pinned by digest (the pin comment names the image and release), and, as a matrix of the same job, in a
  `registry.fedoraproject.org/fedora:44` image pinned the same way (amended by `specs/gnome50-support` FR-1308 on
  2027-01-01), in their own project directory, and
  call that project's `tools/unit-test.sh --local`. The existing `check` job MUST stay unchanged and the new
  jobs MUST NOT depend on it. `permissions: contents: read` and `persist-credentials: false` MUST be kept.
- **FR-1204** Packages: the container MUST install only the Fedora packages needed (`gjs`, `make`, `git`,
  `tar`, `gzip`, `desktop-file-utils`), listed explicitly in the workflow. Nothing MUST be downloaded from
  any other source (npm, pip, curl).
- **FR-1205** GUI static check: the `gui` job MUST run `make check-desktop`; if it fails, the job MUST fail.
- **FR-1206** Extension metadata check: the `extension` job MUST verify, with gjs (an ESM module run with
  `gjs -m`, `tools/check-metadata.js`; no extra package), that `metadata.json` is valid JSON, has a non-empty string `uuid`, and has a `shell-version` array
  containing `"50"` and `"51"` (amended by `specs/gnome50-support` FR-1302/FR-1310 on 2027-01-01; before: `"51"`).
  If any check fails, the job MUST fail.
- **FR-1207** `make dist` check: both jobs MUST run `make dist` and verify the archive: it exists and contains
  no `tests/`, `tools/`, `logs/`, `.claude/`, `AGENTS.md` or `SECURITY_*.md`; the extension archive also
  contains every file of `EXT_FILES` in its Makefile. Otherwise the job MUST fail.
- **FR-1208** Reproduction on the VM: the image and the commands of FR-1203 MUST be runnable on preppy-vm with
  podman without sudo (or in a toolbox container) and give the same result as CI. The commands MUST be
  documented.
- **FR-1209** Documentation: the CI line of the root AGENTS.md and the Commands section of the AGENTS.md of
  both projects MUST describe `--local` and CI. The changes are made with the user's approval.

## Acceptance criteria
- **AC-1201a** (FR-1201) Given a Fedora 45 container with gjs, When `tools/unit-test.sh --local` runs, Then
  every test file prints `exit=0`, the last line is `RESULT: PASS` and the exit code is 0 (in both projects).
- **AC-1201b** (FR-1201) Given an `eq` expectation broken on purpose in one test file (temporary), When
  `--local` runs, Then that file prints `exit=1`, the result is `RESULT: FAIL` and the exit code is 1.
- **AC-1201c** (FR-1201) Given no `--local`, When the script runs against preppy-vm, Then it copies to
  `~/preppy-unit` / `~/preppy-gui-unit`, runs, deletes the directory and prints `RESULT: PASS`, as today.
- **AC-1202** (FR-1202) Given no `*.test.js` under `tests/unit/` (in a temporary copy), When the local and the
  remote mode run, Then both exit 1.
- **AC-1203a** (FR-1203) Given a push, When CI runs, Then `check`, `extension` and `gui` run independently and
  all three are green; the logs of the two new jobs show the digest of the container image.
- **AC-1203b** (FR-1203) Given a broken unit test in the extension or the GUI, When CI runs, Then only that
  job is red and `check` stays green.
- **AC-1204** (FR-1204) Given the workflow file, When it is reviewed, Then the package installation is one
  `dnf install` line with the packages listed explicitly, and `npm`, `pip`, `curl` and `wget` do not appear.
- **AC-1205** (FR-1205) Given an invalid key in the `.desktop` file (temporary), When the `gui` job runs, Then
  `make check-desktop` fails and the job is red.
- **AC-1206** (FR-1206) Given `metadata.json` with, in turn, (a) broken JSON, (b) no `uuid`, (c)
  `shell-version` `["50"]`, (d) `shell-version` `["51"]` (d added by `specs/gnome50-support`), When the check
  runs, Then the job fails in all four cases; with the current file
  the check passes.
- **AC-1207** (FR-1207) Given a clean checkout, When `make dist` and the archive check run, Then the archive
  exists, no forbidden path is in it, and the extension archive contains all five `EXT_FILES`.
- **AC-1207b** (FR-1207) Given `DIST_EXCLUDE` changed so that `AGENTS.md` is not excluded (temporary), When
  the check runs, Then the job fails.
- **AC-1208** (FR-1208) Given preppy-vm, When the image with the same digest is started with `podman run`
  without sudo and the documented commands run, Then the output matches CI (`RESULT: PASS`, the same `exit=`
  lines) and nothing persistent is left on the VM outside the container. Pulling the image changes VM state:
  ask the user first.
- **AC-1209** (FR-1209) Given the three AGENTS.md files, When they are read, Then the `--local` command and
  the owner of CI (`preppy/`, `specs/ci-js-tests`) are written in them.

## Open questions
None open. Decided (2027-01-01, user):
- [x] Metadata check (FR-1206): gjs, no `jq` (FR-1204 lists no `jq`). Changed from `gjs -c` to an ESM module
  run with `gjs -m` (user, 2027-01-01): `gjs -c` needs `imports.*`, which the project rules forbid.
- [x] Image digest: updated by hand, like the action pins; no Dependabot/Renovate.
- [x] git "dubious ownership" in the container: if it occurs, `git config --global --add safe.directory`
  for the checkout directory only, at the start of the job; to be verified in the design.
- [x] Triggers: the new jobs run on every push (no `paths:` filter); `src/messages.js` of the GUI is
  generated from preppy/, so a change there can affect the GUI.
