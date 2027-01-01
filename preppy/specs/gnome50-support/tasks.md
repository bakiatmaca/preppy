# GNOME 50 support – Tasks

> Sources: `specs/gnome50-support/requirements.md` (binding), `specs/packaging/requirements.md` FR-406,
> `specs/ci-js-tests/requirements.md` FR-1206, `.github/workflows/ci.yml`,
> `../preppy-shell-extension/tools/{nested-test.sh,integration-test.sh,check-metadata.js}`, `packaging/preppy.spec`.
> Repositories: **P** = `preppy`, **E** = `../preppy-shell-extension`, **G** = `../preppy-gui`, **R** = the
> repository root (`.github/`, root `AGENTS.md`, root `README.md`).
> Status (2027-01-01): all tasks done.

## Rules

- A task is not done until its verification passes (`preppy/AGENTS.md`).
- Every VM step that changes state (pulling or rebuilding an image, files outside `~/preppy-nested` and
  `~/preppy-gnome50`) is asked first. No sudo, no package installation on the VM itself (inside a container
  is allowed).
- `docs/design.md` and `docs/protocol.md` do not change; the design.md suggestion goes to the user.
- AGENTS.md files change only with the user's approval of the exact text (ci-js-tests FR-1209).
- No change to the runtime code of the extension, the GUI or the daemon (out of scope: no
  version-specific code path). If a task needs one, stop and ask.

## Design notes

- **D-1 · Image.** `E/tools/build-gnome50-image.sh` runs on the development machine and drives the VM over
  ssh (`PREPPY_VM`, default `preppy-vm`), like `nested-test.sh`. On the VM: `podman pull` of
  `registry.fedoraproject.org/fedora:44@sha256:<index digest>` (pinned in the script, updated by hand), a
  temporary container, `dnf -y install --setopt=install_weak_deps=False` of a fixed list (gnome-shell, gjs,
  dbus-daemon, glib2, procps-ng, fuse3, make, tar, gzip, gnome-control-center), `podman commit` to
  `localhost/preppy-gnome50:44`, removal of the temporary container. Idempotent: an existing tag is
  replaced. Prints `gnome-shell --version` from the new image.
- **D-2 · `NESTED_IMAGE`.** When set, `nested-test.sh` runs its remote `bash -s` script through
  `podman run --rm -i --userns=keep-id --security-opt label=disable --tmpfs $HOME -e HOME=$HOME
  -v $HOME/preppy-nested:$HOME/preppy-nested -v /run/dbus/system_bus_socket:/run/dbus/system_bus_socket
  <image>`. The same paths as on the VM, so `PREPPY_DEV_DAEMON=~/preppy-nested/bin/preppyd-dev`, the caller
  copies and the log paths do not change; the main-session, leftover and cleanup checks still run on the VM.
  The value is validated (`^[a-z0-9./:_-]+$`). The comment states the risk (SELinux off for this container,
  the VM's system bus reachable with the VM user's rights, the same as a nested shell on the VM) and the
  reason (gnome-shell needs logind at start-up). `integration-test.sh` passes `NESTED_IMAGE` through.
- **D-3 · CI matrix.** `extension` and `gui` get `strategy.matrix.fedora: [44, 45]` with
  `fail-fast: false`; the container image comes from a matrix `include` with the pinned digest of each
  release. The job name contains the release.

## Tasks

- [x] **T-1301** (P) Amend the specs (FR-1310): `specs/packaging/requirements.md` FR-406 →
  `gnome-shell >= 50` (+ the Fedora 44 reasoning), `specs/ci-js-tests/requirements.md` FR-1206, AC-1206 and
  the out-of-scope line → Fedora 44 / GNOME 50, each with a note pointing to `specs/gnome50-support`.
  *Verify:* AC-1310 (read both files).
- [x] **T-1302** (E) `metadata.json` → `["50", "51"]`; `tools/check-metadata.js` requires both (FR-1301,
  FR-1302). *Verify:* AC-1301, AC-1302 in the GNOME 50 image and on the VM (gjs 1.88 and the VM's gjs);
  `tools/unit-test.sh` passes.
- [x] **T-1303** (E) Test variants (FR-1303): `tests/ext-out-of-date` → `["49"]` (+ its comments),
  `tests/ext-error` → `["50", "51"]`. *Verify:* AC-1303 (with T-1305).
- [x] **T-1304** (E) `tools/build-gnome50-image.sh` (FR-1305, D-1). Asks first: it replaces the VM's
  `localhost/preppy-gnome50:44`. *Verify:* AC-1305.
- [x] **T-1305** (E) `NESTED_IMAGE` in `tools/nested-test.sh` and `tools/integration-test.sh` (FR-1306, D-2).
  *Verify:* AC-1306a, AC-1306b, AC-1303.
- [x] **T-1306** (E) no-outgoing on both releases (FR-1307). *Verify:* AC-1307 with a temporary variant under
  a scratch copy (not committed).
- [x] **T-1307** (P) `packaging/preppy.spec` → `Requires: gnome-shell >= 50`, comment updated (FR-1304).
  *Verify:* AC-1304 in `--rm` Fedora 44 and Fedora 45 containers on the VM.
- [x] **T-1308** (R) CI matrix (FR-1308, D-3). *Verify:* the job steps reproduced on the VM in both pinned
  images (ci-js-tests FR-1208); AC-1308 after the push (see Results).
- [x] **T-1309** (R, E, G, P) Documentation (FR-1309): READMEs; AGENTS.md text shown to the user first;
  design.md suggestion in the reply. *Verify:* AC-1309.

## Results (2027-01-01)

- **T-1301:** FR-406 and FR-1206 / AC-1206 / the out-of-scope line amended. Also amended, because the FR-1308
  matrix needs it: the Goal, the in-scope job line and FR-1203 of `specs/ci-js-tests` (each with a note to this
  spec).
- **T-1302:** `metadata: PASS`; `["51"]`, `["50"]`, `["49"]` fail, with gjs 1.88.1 (image) and 1.90.2 (VM); unit
  tests 45 passed, 0 failed.
- **T-1303:** `tools/integration-test.sh` `RESULT: PASS` with `NESTED_IMAGE` (GNOME 50.7) and without (51.2):
  ExtensionOutOfDate (exit 11) and ExtensionError (exit 10) on both.
- **T-1304:** two runs in a row, both `RESULT: PASS`, `GNOME Shell 50.7`, no dangling image or build container
  left (the user approved the rebuild). Base digest `0bcd9520…` checked with skopeo: OCI index, 4 architectures,
  version label 44. Later the explicit `gnome-control-center` was dropped from the list (T-1306): gnome-shell
  requires it, so the image content is the same; AC-1305 run again with the changed script (user approved): two runs, both `RESULT: PASS`, GNOME Shell 50.7,
  gnome-control-center 50.5 present as a dependency, no build container or dangling image left; no-outgoing
  with the new image PASS. The sandbox cannot
  chmod there; the user made it executable (`-rwx------`, as the
  other scripts of `tools/`).
- **T-1305:** with `NESTED_IMAGE`: smoke, interface, caller-smoke, caller-exit, get-windows, frame-rect,
  place-window, caller-check (3 runs), integration (3 runs) PASS; no-outgoing FAIL (T-1306). Without: all PASS,
  no-outgoing included (AC-1306b). Runs made from a copy of the repository (the sandbox cannot write `logs/`).
- **T-1306:** first attempt (user decision: gnome-control-center in the image) did not work: with gnome-control-center in the image, gnome-shell 50 still calls
  `GetNameOwner("org.gnome.Settings.SearchProvider")` on its own connection about 2 s after enable (the provider
  reload of `ui/search.js` on `installed-changed`, `ui/remoteSearch.js`; the same code in 51.2, which does not
  reload there on the VM). An empty `/usr/share/gnome-shell/search-providers` (tmpfs, scratch test) did not stop
  it either; cause not found. gnome-shell requires gnome-control-center, so it was always in the image. Revised decision (user): the
  scenario does not count the shell's own GetNameOwner for a search provider's BusName (second monitor without
  `--profile`, matched by sender and serial). AC-1307: PASS three times on GNOME 50 (the lookup shown as a
  `SHELL` line) and on 51; the variant that calls GetNameOwner in `enable()` fails on both (its call is
  `BEFORE`, the shell's lookup in the same run is still `SHELL`). With this, AC-1306a passes completely.
- **T-1307:** `preppy-0.7.0-1.fc44` and `-1.fc45`: rpmbuild exit 0, `%check` 18 `ok` lines, rpmlint 0 errors and
  7 warnings (no-manual-page-for-binary ×4, invalid-url Source0…2 ×3: the FR-406 warnings plus the GUI's binary
  and archive), Requires `gnome-shell >= 50`.
- **T-1308:** the workflow parses (PyYAML on the VM); the `run:` steps of both jobs pass in the pinned Fedora 44
  and Fedora 45 images on a temporary copy with `.git` (deleted afterwards). AC-1308 closed by the user's decision (2027-01-01) before the first CI run; if that run fails, it is fixed
  then.
- **T-1309:** root, `preppy/` and extension READMEs updated; root, extension and GUI AGENTS.md updated with
  the text the user approved; `docs/design.md` updated (header line, K11, K17). The VM lines (`preppy/AGENTS.md`, `preppy-spikes/AGENTS.md`, `INSTALL.md`: "Fedora 45,
  GNOME 51") describe the test VM and stay.
