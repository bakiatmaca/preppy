# CI for the GJS unit tests – Tasks

> Sources: `specs/ci-js-tests/requirements.md` (binding), `.github/workflows/ci.yml`, `AGENTS.md` (root and the
> three projects), `../preppy-shell-extension/tools/unit-test.sh`, `../preppy-gui/tools/unit-test.sh`.
> Repositories: **P** = `preppy`, **E** = `../preppy-shell-extension`, **G** = `../preppy-gui`, **R** = the repository
> root (`.github/`, root `AGENTS.md`).
> Status: T-1201…T-1206 done (2027-01-01); T-1207: CI green, negative checks skipped by the user (not done).

## Rules

- A task is not done until its verification passes (`preppy/AGENTS.md`).
- The local machine has no gjs: the `--local` mode is verified on preppy-vm or in a Fedora 45 container.
- Every VM step that changes state (`podman pull`, creating a toolbox container, files outside a temporary
  directory) is asked first. No sudo, no package installation on the VM itself (inside a container is allowed).
- `docs/design.md` and `docs/protocol.md` do not change.
- AGENTS.md files change only with the user's approval of the exact text (FR-1209).
- The remote mode of both `unit-test.sh` scripts must behave as before (FR-1201).

## Design notes

- **D-1 · Local mode.** `--local` is parsed first; the test loop (`for t in tests/unit/*.test.js`, `env -u
  DBUS_SESSION_BUS_ADDRESS timeout 60 gjs -m`, `exit=` lines, `RESULT:` line) moves into one shell function
  used by both modes (FR-1202): the remote mode sends the same function to the VM, the local mode runs it in
  the project directory. No copy and no clean-up in local mode.
- **D-2 · Metadata check.** `preppy-shell-extension/tools/check-metadata.js`, ESM, `import GLib from
  'gi://GLib'`, reads `metadata.json` from the path given as the first argument, exits 0 or 1 with one line
  per failed check (FR-1206). Lives in `tools/`, so `make dist` leaves it out.
- **D-3 · Archive check.** A small shell step per job: `make dist`, then `tar -tzf` on the archive; fails if a
  path matches `/(tests|tools|logs|\.claude)/` or ends in `/AGENTS.md` or `/SECURITY_*.md`; for the extension
  also fails if a file of `EXT_FILES` (read from the Makefile with `make -s -p` or `sed`) is missing (FR-1207).
- **D-4 · Job layout.** `container: registry.fedoraproject.org/fedora:45@sha256:<digest>` (pin comment: image +
  release, updated by hand). Step order: `dnf -y install <FR-1204 list>` **before** `actions/checkout` (without
  git in the container, checkout downloads the tree without `.git` and `git ls-files` in `make dist` fails);
  checkout with `persist-credentials: false`; `working-directory` = the project directory. If git reports
  "dubious ownership", add `git config --global --add safe.directory "$GITHUB_WORKSPACE"` as the first step
  after checkout (to be verified in T-1204; checkout may already set it). The host runner stays
  `ubuntu-latest`, as in the `check` job (user, 2027-01-01): GitHub has no Fedora runner, and every `run:`
  step runs inside the Fedora 45 container.
- **D-5 · Reproduction.** The VM command (FR-1208): `podman run --rm -v <repo>:/src:Z -w /src/<project> <image>
  bash -c 'dnf -y install … && <job steps>'`, with the same digest; the working copy is read-only or a
  temporary copy so the container leaves nothing behind.

## Tasks

#### T-1201 · FR-1206 wording (P) — ✅ done (2027-01-01)
- **Files:** `specs/ci-js-tests/requirements.md` (FR-1206, Open questions).
- **Content:** `gjs -c` → an ESM module run with `gjs -m` (user decision 2027-01-01).
- **Verification:** `grep -n 'gjs -c' specs/ci-js-tests/requirements.md` shows only the decision note.
- **Result (2027-01-01):** the only match is the decision note under Open questions.

#### T-1202 · Extension: `--local` and the metadata check (E) — ✅ done (2027-01-01)
- **Files:** `tools/unit-test.sh`, `tools/check-metadata.js` (new, SPDX first line).
- **Content:** D-1, D-2.
- **Covers:** FR-1201, FR-1202, FR-1206; AC-1201a, AC-1201b, AC-1201c, AC-1202, AC-1206 (script level).
- **Verification:** on the VM (no container needed, gjs is installed there), in a temporary copy of the
  repository: `tools/unit-test.sh --local` → `RESULT: PASS`, exit 0; with one expectation broken → `exit=1`,
  `RESULT: FAIL`, exit 1; with `tests/unit/*.test.js` removed → exit 1; `gjs -m tools/check-metadata.js
  metadata.json` → exit 0, and exit 1 for each of the three broken files of AC-1206. From the development
  machine: `tools/unit-test.sh` (remote mode) → `RESULT: PASS`, `~/preppy-unit` gone.
- **Result (2027-01-01):** on preppy-vm (gjs 1.90.2) in a temporary `~/preppy-t1202.*` copy (deleted, checked):
  `--local` → both files `exit=0`, `RESULT: PASS`, exit 0 (AC-1201a); `FIXED_PATHS` expectation broken →
  `callerCheck.test.js exit=1`, `RESULT: FAIL`, exit 1 (AC-1201b); no test files → exit 1 in local and remote
  mode (AC-1202); `check-metadata.js` → exit 0 on `metadata.json`, exit 1 with one `FAIL` line each for broken
  JSON, no `uuid`, `shell-version` `["50"]` (AC-1206, script level). Remote mode → `RESULT: PASS`, exit 0,
  `~/preppy-unit` gone (AC-1201c). The test loop is one function `run_tests`, sent to the VM with `declare -f`
  (D-1). A first verification run with `set -e` stopped at the expected exit 1 and left the temporary
  directory; it was removed and the run repeated with an `EXIT` trap.

#### T-1203 · GUI: `--local` (G) — ✅ done (2027-01-01)
- **Files:** `tools/unit-test.sh`.
- **Content:** D-1.
- **Covers:** FR-1201, FR-1202; AC-1201a, AC-1201b, AC-1201c, AC-1202.
- **Verification:** as T-1202 without the metadata part (`~/preppy-gui-unit` gone after the remote run).
- **Result (2027-01-01):** the script is the extension's script with the GUI's `UNIT_FILES` (`src tests/unit`),
  directory name and description. On preppy-vm in a temporary `~/preppy-t1203.*` copy (deleted, checked):
  `--local` → the four files `exit=0`, `RESULT: PASS`, exit 0 (AC-1201a); one `order.test.js` expectation
  broken → that file `exit=1`, `RESULT: FAIL`, exit 1 (AC-1201b); no test files → exit 1 in local and remote
  mode (AC-1202). Remote mode → `RESULT: PASS`, exit 0, `~/preppy-gui-unit` gone (AC-1201c).

#### T-1204 · Workflow jobs `extension` and `gui` (R) — ✅ done (2027-01-01)
- **Files:** `.github/workflows/ci.yml`.
- **Content:** D-3, D-4. The `check` job is not changed.
- **Covers:** FR-1203, FR-1204, FR-1205, FR-1206 (job), FR-1207; AC-1204, AC-1207.
- **Depends on:** T-1202, T-1203, T-1205 (the digest)
- **Verification:** `git diff .github/workflows/ci.yml` touches only the two new jobs; AC-1204 review
  (`grep -nE 'npm|pip|curl|wget' .github/workflows/ci.yml` empty); the job steps run in the container of
  T-1205 → all pass.
- **Result (2027-01-01):** `git diff --stat`: `ci.yml` +81 lines, no line removed (`check` unchanged); the
  YAML parses (PyYAML on the VM): jobs `check`, `extension`, `gui`, no `needs`, triggers `push`,
  `pull_request`, `schedule`, `workflow_dispatch`; checkout with `persist-credentials: false`. AC-1204: one
  `dnf install` line per job (the extension job has no `desktop-file-utils`), no `npm|pip|curl|wget`. The job
  steps, taken from `ci.yml`, pass in the container (T-1205), AC-1207 included. `safe.directory` is not added:
  not needed in rootless podman (the mount owner is root in the container); to be seen in CI (T-1207).
- **Change (2027-01-01, after the first CI run, T-1207):** CI reported "dubious ownership" for
  `/__w/preppy/preppy`: a `git safe.directory` step (`$GITHUB_WORKSPACE` only) after checkout in both jobs
  (D-4). The failed git made `make dist` pack an **empty** archive without failing; the extension job caught
  it through `EXT_FILES`, the GUI job would not have. Both dist checks now also fail on an empty archive
  (FR-1207 "the archive exists"). Verified: the YAML parses with the new step; the check on an empty
  archive prints `dist: … is empty` and exits 1.

#### T-1205 · Image digest and reproduction on the VM (VM) — ✅ done (2027-01-01)
- **Files:** none in the repositories (the commands go into the AGENTS.md text of T-1206).
- **Content:** with the user's approval, `podman pull registry.fedoraproject.org/fedora:45` on preppy-vm,
  record the digest (`podman image inspect --format '{{.Digest}}'`); run the steps of T-1204 as in D-5;
  remove the image afterwards if the user wants.
- **Covers:** FR-1208; AC-1208, AC-1201a in the container.
- **Verification:** both projects → `RESULT: PASS`, the checks of FR-1205…FR-1207 pass; nothing left outside
  the container (`podman ps -a` empty for the run, no new files in the home directory).
- **Result (2027-01-01):** `podman pull registry.fedoraproject.org/fedora:45` (user approval; the image stays
  on the VM). Index digest `sha256:e6211d5eccca3efae455f5935b36c2a359b3e4a0d2350287f261786f84f13a2e`
  (`skopeo inspect --raw | sha256sum`; amd64 manifest `sha256:080ec862…c85`), pinned in `ci.yml`. The `run:`
  steps of each job were extracted from `ci.yml` with PyYAML and run with `podman run --rm` on a temporary
  copy of the repository: `extension` exit 0 (unit `RESULT: PASS`, `metadata: PASS`, dist check passed),
  `gui` exit 0 (unit `RESULT: PASS` 4 files, `desktop-file-validate` clean, dist check passed). The first
  `gui` run was interrupted by the user (exit 137) and repeated. The temporary directories were removed;
  no container left. A helper file `~/.preppy-t1205-dir` written in the first run was removed too.

#### T-1206 · AGENTS.md texts (R, E, G) — ✅ done (2027-01-01)
- **Files:** root `AGENTS.md` (CI line), `../preppy-shell-extension/AGENTS.md`, `../preppy-gui/AGENTS.md`
  (Commands).
- **Content:** the CI owner (`preppy/`, `specs/ci-js-tests`), `tools/unit-test.sh --local`, the container
  command of D-5. The exact text is shown to the user first.
- **Covers:** FR-1209; AC-1209.
- **Depends on:** T-1205
- **Verification:** the user approves the text; `git diff --stat` touches only the three AGENTS.md files.
- **Result (2027-01-01):** the user approved the three texts; written as approved. `git diff --stat` on the
  three files: root +3/-1, extension +6, GUI +4/-1. AC-1209: all three mention `--local` and
  `ci-js-tests` (the root one through its CI line).

#### T-1207 · CI run and negative checks (R) — ⏸ not done: negative checks skipped (user, 2027-01-01)
- **Content:** after the user pushes: AC-1203a (three green jobs, digest in the log). On a throw-away branch
  made by the user: AC-1203b, AC-1205, AC-1206 (job), AC-1207b, one at a time; the branch is deleted
  afterwards.
- **Covers:** FR-1203, FR-1205, FR-1206, FR-1207 in CI; AC-1203a, AC-1203b, AC-1205, AC-1206, AC-1207b.
- **Depends on:** T-1204, T-1206
- **Verification:** the CI results, read by the user or with `gh run list` / `gh run view` (user's terminal:
  the sandbox has no network).
- **Finding (2027-01-01), outside this spec (resolved):** `make dist` in `preppy-shell-extension/Makefile` and
  `preppy-gui/Makefile` does not fail when `git ls-files` fails (the pipe `git ls-files | grep | tar`
  returns the status of `tar`): an empty release archive is possible (specs/packaging FR-405). Given to the
  user; fixed in `specs/packaging` T-417 (user decision 2027-01-01).
- **Run 1 (2027-01-01):** `extension` red at `dist` ("dubious ownership", empty archive) → fixed in T-1204.
- **Run 2 (2027-01-01):** `check`, `extension`, `gui` green (reported by the user). AC-1203a passed as far as
  reported; the digest in the log and the `preppy-gui-<commit>` archive name were not reported. Open: AC-1203b,
  AC-1205, AC-1206 (job), AC-1207b on a throw-away branch.
- **Decision (2027-01-01, user):** the negative checks are not run. Not verified in CI: AC-1203b, AC-1205,
  AC-1206 (job), AC-1207b. Verified elsewhere: AC-1206 at script level (T-1202), the failure path of the
  unit test loop (AC-1201b, T-1202/T-1203), the empty-archive check (T-1204). The task stays open because its
  verification did not run in full (`preppy/AGENTS.md`).
