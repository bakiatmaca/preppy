# Packaging – Tasks

> Sources: `specs/packaging/requirements.md` (binding), `docs/protocol.md`, `docs/design.md`, `AGENTS.md`,
> `../preppy-shell-extension/AGENTS.md`, `specs/protocol/tasks.md` (K-T2).
> Repositories: **P** = `preppy` (Go), **E** = `preppy-shell-extension` (GJS; that repository's `AGENTS.md` applies).
> Status: done (2026-12-16; FR-409 added on 2026-12-16).

## Rules

- `specs/record/tasks.md` § Rules apply as they are (a task is not done until its verification command passes; the SPDX line; in git only `status`, `diff`, `log`, `show`; on the VM a new directory/script is asked about before first use; the main session is not touched; on a conflict with the requirements, stop and ask).
- In new files the SPDX line uses the comment style of the file type: `# SPDX-License-Identifier: GPL-2.0-or-later` (Makefile, `.service`, `.spec`, scripts).
- No new external dependency (FR-405). `vendor/` is not added to the repository; it is created only in the `make dist` archive.
- `docs/protocol.md` does not change. If a change is needed, the user is asked first.
- Installation tests write only under `DESTDIR`; nothing is installed into system paths (`/usr`). The real installation on the VM is done by the user (sudo).
- Shared verification (**CHECK** below): `go build ./... && go vet ./... && test -z "$(gofmt -l .)"`

## Decisions

- **K-P1 · How FR-408 is implemented** (user approval 2026-12-15; the text of FR-408 and AC-408 was corrected accordingly): the warning is given not by the daemon (`GetExtensionInfo` `path`) but by the CLI with its own file system check: a warning if `gnome-shell/extensions/preppy@bakiatmaca.github.io` exists under the user copy (`$XDG_DATA_HOME`, or `~/.local/share` if not set) **and** under the system copy (`$XDG_DATA_DIRS`, or `/usr/local/share:/usr/share` if not set). Reason: `RecordStart` and the version handshake do not return warnings (`docs/protocol.md` §3.1); the daemon route would need a protocol change. GNOME 51.1 scans the user directory first and does not load a second copy of the same UUID (`js/misc/fileUtils.js` L19–L22, `js/ui/extensionSystem.js` L729–L740) → if there are two copies, the one loaded is always the user copy. Exception: if `allow-extension-installation` is off, the user directory is not scanned (the warning still appears; a false positive, accepted). The phrase "(`GetExtensionInfo` `path`; protocol §4)" in the text of FR-408 is corrected accordingly.

## Tasks

### Prerequisite

#### T-401 · Package name check — ✅ done (2026-12-15)
- **Goal:** the FR-406 package name: does `preppy` conflict with a package name or a `/usr/bin/preppy` provider in the Fedora 45 repositories?
- **Files:** none. Read-only on the VM: `dnf repoquery preppy`, `dnf repoquery --whatprovides /usr/bin/preppy`, `dnf repoquery --whatprovides /usr/libexec/preppyd`.
- **Covers:** FR-406 (name).
- **Verification:** the query output is written to the task note; if there is a conflict, the name is `preppy-session` (decision) and `Name` in the `.spec` accordingly.
- **Result:** VM (Fedora 45) `dnf repoquery`: no package named `preppy` or `preppy-session`; no package provides `/usr/bin/preppy`, `/usr/bin/ppsave`, `/usr/bin/pprestore`, `/usr/libexec/preppyd` (that the query works was verified with `gnome-shell`). Name: `preppy`.

### Build and installation (P, E)

#### T-402 · Makefile: build and version (P) — ✅ done (2026-12-15)
- **Files:** `Makefile` (new): `all`/`build` (`preppy`, `preppyd`; `VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo 0.0.0-dev)`, `-ldflags "-X github.com/bakiatmaca/preppy/preppy/internal/version.Version=$(VERSION)"`, `-trimpath`; `-mod=vendor` if `vendor/` exists), `GOBUILD ?= go build`, `check` (CHECK + `go test ./...`), `clean`.
- **Covers:** FR-403, FR-406 (`GOBUILD`).
- **Verification:** `make VERSION=0.1.0 && ./preppy --version` → `0.1.0` and `./preppyd --version` → `0.1.0` (AC-403); `make check`.
- **Result:** `make VERSION=0.1.0` → `preppy 0.1.0`, `preppyd 0.1.0`; `make check` passed. Inside `check`, `gofmt -l cmd internal` (not `.`, because the dist tree has `vendor/`). The version ldflags are inside the default `GOBUILD`; the build rule does not add its own `-ldflags` (if it did, it would override the flags of `%{gobuild}`). With a `%gobuild`-like `GOBUILD` that reads `LDFLAGS` from the environment, `9.9.9` was embedded. `install` builds only missing binaries (so that `sudo make install` and `%install` do not rebuild); usage `make && sudo make install`.

#### T-403 · Service files (P) — ✅ done (2026-12-15)
- **Files:** `data/io.github.bakiatmaca.Preppy.service.in` (`[D-BUS Service]`, `Name=io.github.bakiatmaca.Preppy`, `Exec=@LIBEXECDIR@/preppyd`, `SystemdService=preppyd.service`), `data/preppyd.service.in` (`[Unit] Description`, `[Service] Type=dbus`, `BusName=io.github.bakiatmaca.Preppy`, `ExecStart=@LIBEXECDIR@/preppyd`). `@LIBEXECDIR@` is replaced at installation. No `[Install]` (it starts only through activation; out of scope: starting at login).
- **Covers:** FR-402.
- **Verification:** in the verification of T-404 (AC-402b).
- **Result:** `systemd-analyze verify --user` without warnings (T-407). `PartOf=`/`After=graphical-session.target` were added to the unit: when the session ends, the daemon stops too.

#### T-404 · Makefile: install (P) — ✅ done (2026-12-15)
- **Files:** `Makefile`: `install` → `$(DESTDIR)$(LIBEXECDIR)/preppyd` (0755), `$(DESTDIR)$(BINDIR)/preppy` (0755), `ppsave`/`pprestore` → relative link to `preppy`, `$(DESTDIR)$(DATADIR)/dbus-1/services/io.github.bakiatmaca.Preppy.service`, `$(DESTDIR)$(USERUNITDIR)/preppyd.service` (0644; `@LIBEXECDIR@` with `sed`). Defaults: `PREFIX=/usr`, `BINDIR=$(PREFIX)/bin`, `LIBEXECDIR=$(PREFIX)/libexec`, `DATADIR=$(PREFIX)/share`, `USERUNITDIR=$(PREFIX)/lib/systemd/user`. `uninstall`.
- **Covers:** FR-401, FR-402.
- **Depends on:** T-402, T-403.
- **Verification:** the AC-401, AC-401b, AC-402b sections of `tools/install-test.sh` (T-407).
- **Result:** `tools/install-test.sh` AC-401/AC-401b/AC-402b PASS.

#### T-405 · Makefile: install and dist (E) — ✅ done (2026-12-15)
- **Files:** `../preppy-shell-extension/Makefile` (new): reads `UUID` from `metadata.json`; `EXT_FILES = metadata.json extension.js callerCheck.js placement.js placeWindow.js` (the same list as `tools/nested-test.sh`; can `nested-test.sh` read this list from the Makefile for a single source → asked first under the E AGENTS rule, default: the same list in two places + a comparison in T-407); `install` → `$(DESTDIR)$(DATADIR)/gnome-shell/extensions/$(UUID)/` (0644); `dist` → `preppy-shell-extension-$(VERSION).tar.gz` (`git archive`; `tests/`, `tools/`, `logs/` not included); `uninstall`.
- **Covers:** FR-401 (extension), FR-405 (E archive).
- **Verification:** `tools/install-test.sh` (T-407): only five files in the extension directory; no `tests/`, `tools/` in the E archive.
- **Result:** Deviation: `dist` takes the working tree instead of `git archive HEAD` (`git ls-files -co --exclude-standard`: tracked + new non-ignored files); if the tree is not clean, it prints a warning. Reason: the uncommitted new Makefile did not get into `git archive` and could not be tested. A release archive must be made from a clean tree. `.gitignore`: the archive output.

#### T-406 · make dist (P) — ✅ done (2026-12-15)
- **Files:** `Makefile`: `dist` → `git archive HEAD` into a temporary directory (uncommitted changes in the working tree do not get in; prints a warning), `go mod vendor` inside it, `tools/`, `logs/`, `specs/` removed → `preppy-$(VERSION).tar.gz` (root directory `preppy-$(VERSION)/`).
- **Covers:** FR-405.
- **Verification:** the AC-405 section of `tools/install-test.sh`: the archive has `vendor/`, and no `tools/`, `logs/`, `specs/`; in the unpacked archive `GOFLAGS=-mod=vendor GOPROXY=off make VERSION=0.1.0 && make install DESTDIR=…` succeeds.
- **Result:** the same deviation as T-405 (working tree). `.gitignore`: `/preppy-*.tar.gz`, `/.dist/`, `/vendor/`. Offline build (`GOPROXY=off`, empty `GOMODCACHE`, a directory outside git) PASS.

#### T-407 · Installation test script (P) — ✅ done (2026-12-15)
- **Files:** `tools/install-test.sh` (a new script → the user is asked first): local only, in temporary directories; `make install DESTDIR` in both repositories; the expected file list and permissions (AC-401), the link targets, that the extension file list is the same as `EXT_FILES` of `nested-test.sh`; `PREFIX=/opt/p LIBEXECDIR=/opt/p/lx` (AC-401b); in the service files `Exec=`/`ExecStart=` are the same and point to the installed `preppyd`, `systemd-analyze verify --user` (if available; AC-402b); `make dist` in both repositories + an offline build (AC-405); `preppy --version` (AC-403). At the end the temporary directories are deleted; `RESULT: PASS|FAIL`.
- **Covers:** AC-401, AC-401b, AC-402b, AC-403, AC-405.
- **Depends on:** T-404, T-405, T-406.
- **Verification:** `tools/install-test.sh` → `RESULT: PASS`.
- **Result:** `RESULT: PASS` (39 checks); no temporary directory is left. Mutation: `Type=dbuss` + an unknown key in the unit → 3 FAIL. Note: `systemd-analyze verify` returns 0 even with a parse warning; the script counts any output as an error. `--user` needs an `XDG_RUNTIME_DIR` with a short path (`/tmp/preppy-rt.*`, deleted right away).

### CLI (P)

#### T-408 · Shadowing user copy warning — ✅ done (2026-12-15)
- **Files:** `internal/extdirs/extdirs.go` (+ test; pure: `fs.FS` + `Getenv`): `Shadowing(root fs.FS, getenv func(string) string, uuid string) (userPath string, shadowed bool)`; the XDG rules and defaults are the same as `dataDirs` in `internal/resolve` (relative entries are dropped). `cmd/preppy`: `preppy: warning: …` on stderr in the output of `preppy`, `save start` and `restore` (before the plan report) (gives the path to remove); the result and exit code do not change.
- **Covers:** FR-408 (with the K-P1 approval); AC-408 (at unit level).
- **Verification:** CHECK `&& go test ./internal/extdirs/ ./cmd/preppy/` (only a user copy → no warning; only a system copy → none; both → warning and path; `XDG_DATA_HOME`/`XDG_DATA_DIRS` empty/relative; the command's exit code the same with the warning).
- **Result:** `internal/extdirs.Find(fsys, getenv, uuid) (Shadow, bool)`; a copy = a directory that has `metadata.json` (GNOME Shell's condition). The XDG rules use the GLib defaults (no Flatpak directories; unlike `resolve.dataDirs`). `cmd/preppy`: `warnShadow` writes the warning to stderr before the command; for `preppy`, `save start`, `restore` (with valid flags); not for `save stop`, `--version` or a usage error. The tests replace `extensionShadow` (`init` in `shadow_test.go`: independent of the copies on the machine). CHECK + `go test ./...` passed. Mutation: with the `metadata.json` condition removed `TestFind` FAILs, with the `save start` warning removed `TestShadowWarning` FAILs. A try with the real binary and a fake HOME/`XDG_DATA_DIRS`: warning + path, the exit code the same as without the warning (1, no bus).

### Documentation and RPM (P)

#### T-409 · README — ✅ done (2026-12-15)
- **Files:** `README.md`: installation (`make && sudo make install`, two repositories; RPM), enabling the extension (`gnome-extensions enable preppy@bakiatmaca.github.io`) and logging out and back in, the daemon starting through D-Bus activation, the user copy shadowing the system copy and the fix (FR-408), that the development setup (`PREPPY_DEV_DAEMON`) is only for development. A short installation note in the README of the E repository.
- **Covers:** FR-404, FR-408 (README part).
- **Verification:** the user reads and approves.
- **Result:** P `README.md` and E `README.md`; the user approved (2026-12-15).

#### T-410 · RPM .spec — ✅ done (2026-12-15)
- **Files:** `packaging/preppy.spec` (new): `Name` (T-401), `Version: 0.1.0`, `License: GPL-2.0-or-later`, `Source0: preppy-%{version}.tar.gz`, `Source1: preppy-shell-extension-%{version}.tar.gz`, `BuildRequires: golang, systemd-rpm-macros, make`, `Requires: gnome-shell >= 51`; `%prep` two archives; `%build make VERSION=%{version} GOBUILD='%{gobuild}'`; `%install` `make install DESTDIR=%{buildroot} PREFIX=%{_prefix} LIBEXECDIR=%{_libexecdir} USERUNITDIR=%{_userunitdir}` in both repositories; `%files` (FR-401, FR-402, `%license COPYING`, `%doc README.md`); `%changelog`.
- **Covers:** FR-406.
- **Depends on:** T-401, T-406, T-405.
- **Verification:** the user: shares the output of `rpmbuild -ba packaging/preppy.spec` (or mock) and `rpmlint`; Claude compares the `rpm -qlp` list with the AC-401/AC-402 paths (AC-406). No `rpmlint` errors; warnings into the task note with a reason.
- **Status:** `packaging/preppy.spec` written; waiting for the user's `rpmbuild`/`rpmlint` output. Added: `BuildRequires: go-rpm-macros` (`%gobuild` and `%golang_arches` come from it; not a Go dependency but a build tool), `ExclusiveArch: %{golang_arches}`. The version is given with `export LDFLAGS="-X …Version=%{version}"`; the definition of `%gobuild` could not be verified because there was no network access, it is verified in AC-406 with `preppy --version`. `%check`: `go test -mod=vendor ./...` (the tests also pass without `DBUS_SESSION_BUS_ADDRESS`, verified locally). Since the unit has no `[Install]`, `%systemd_user_post` is not needed.
- **1st rpmbuild (VM toolbox `preppy-build`, Fedora 45):** `%build` error: `make GOBUILD='%{gobuild}'` → `No rule to make target 'want'`. `%gobuild` (go-rpm-macros 3.8.0) is a multi-line macro with comment lines and its own quotes; it cannot be a quoted make value. Its arguments are appended before the closing `;`. Also `GO111MODULE="${GO111MODULE:-off}"` and `-linkmode=external` (gcc). Fix: the `.spec` writes a `./gobuild` wrapper containing `%gobuild "$@"`, `make GOBUILD=./gobuild`; `export GO111MODULE=on`; `BuildRequires: gcc`. Local try (the `rpm --eval` output from the VM, `-extldflags` empty): version `0.1.0`, PIE, build-id present. The text of FR-406 was corrected accordingly (user approval 2026-12-15).
- **2nd rpmbuild — Result:** `preppy-0.1.0-1.fc45.x86_64.rpm` (+ `-debuginfo`, `-debugsource`, `.src.rpm`). `%check`: 17 packages `ok`. `rpm -qlvp`: the AC-401/AC-402 paths and permissions exactly (`/usr/bin/preppy` 0755, `ppsave`/`pprestore` → `preppy`, `/usr/libexec/preppyd` 0755, the two service files 0644, the five extension files 0644), plus only `%license`, `%doc` and the `.build-id` links. Requires: `gnome-shell >= 51` + libc/libresolv. Binaries extracted from the RPM payload: `preppy 0.1.0`, `preppyd 0.1.0` (AC-403, the `LDFLAGS` route works), PIE; `/usr/libexec/preppyd` in the service files. `rpmlint`: **0 errors**, 5 warnings: `no-manual-page-for-binary` ×3 (man pages are out of scope), `invalid-url Source0/Source1` (the archives are local `make dist` output; publishing is out of scope).

### End to end (VM, installed by the user)

#### T-411 · Verification with a real installation — ✅ done (2026-12-15)
- **Prerequisite (the user, on the VM):** the development setup is removed: `~/.config/environment.d/preppy.conf`, `~/.local/share/gnome-shell/extensions/preppy@bakiatmaca.github.io` (may be left once first for AC-408), the `~/preppy-try` daemon is stopped; the RPM is installed with `sudo dnf install`; the session is closed and reopened.
- **Steps (Claude, SSH; in the main session only CLI and read-only commands, the user is told before each step):**
  1. AC-404: with the extension not enabled, `ppsave start` → `ExtensionMissing`; `enabled-extensions` the same as before the installation.
  2. AC-408: if the user copy was left, the `ppsave start`/`preppy` warning; then the user deletes the copy.
  3. The user enables the extension, logs out and back in.
  4. AC-402: with the daemon not running, `preppy` → exit 0, `systemctl --user is-active preppyd` active, main process `/usr/libexec/preppyd`; AC-403: `preppy --version` = `rpm -q --qf '%{VERSION}'`.
  5. AC-407: the user `ppsave start` → an application → `ppsave stop` → closes the application → `pprestore --yes`; Claude compares `recording.json` and the window state (`preppyd --dump-windows` is not in the packaged binary → the comparison is the `pprestore` result report + the user's observation + no AccessDenied in the gnome-shell journal).
- **Covers:** FR-402, FR-403, FR-404, FR-407, FR-408; AC-402, AC-403, AC-404, AC-407, AC-408; protocol AC-102b (end to end).
- **Depends on:** T-409, T-410.
- **Verification:** the results of the steps into the task note; all as expected. Regression: `tools/vm-restore-test.sh` → `RESULT: PASS`.
- **Stage A (2026-12-15):** the user disabled the extension, stopped the development daemon, removed `environment.d/preppy.conf`, installed the RPM, logged out and back in. Result:
  - AC-404 ✅: `enabled-extensions` = `['background-logo@fedorahosted.org']` (the same as before the installation); `ppsave start` → "GNOME extension is not installed or is disabled", exit 2.
  - AC-408 ✅: a warning on stderr for `ppsave start` and `preppy` + `rm -r ~/.local/share/gnome-shell/extensions/preppy@bakiatmaca.github.io`; `preppy` exit 0.
  - Activation: with the daemon stopped, the first call started `preppyd.service`, MainPID `/usr/libexec/preppyd`.
  - Finding: deleting the `environment.d` file and logging out and back in did not remove `PREPPY_DEV_DAEMON`. The systemd user manager has been running since 09:40 (the SSH sessions keep it alive) and reads `environment.d` only when it starts; the variable stayed in the manager's environment and was passed to the new gnome-shell. Fix: `systemctl --user unset-environment PREPPY_DEV_DAEMON` + logging out and back in. Added to the README.
- **Stage B (2026-12-15):** the user ran `unset-environment`, deleted the user copy, enabled the extension, logged out and back in. Initial state: no `PREPPY_DEV_DAEMON` in the gnome-shell and systemd environments; the extension `Path: /usr/share/gnome-shell/extensions/preppy@bakiatmaca.github.io`, `ACTIVE`; `preppyd` inactive. Result:
  - AC-402 ✅: `preppy` → exit 0 (handshake); `preppyd.service` active, MainPID `/usr/libexec/preppyd` (`/proc/<pid>/exe`); journal: "Starting/Started preppyd.service".
  - AC-403 ✅: `preppy 0.1.0`, `preppyd 0.1.0`, `rpm -q --qf %{VERSION}` = `0.1.0`.
  - AC-102b (GetWindows) ✅: `pprestore --dry-run` → a plan with no warnings (`Plan` → `checker.Begin` does GetWindows; had it been rejected, there would have been a plan warning); no AccessDenied in the journal. PlaceWindow in the AC-407 round.
  - AC-407 ✅: the user `ppsave start` → moved Text Editor to the bottom right and resized it → `ppsave stop` → closed it (recording 11:33:51, packaged daemon: `(1071, 505) 759×491`, Virtual-1, workspace 1). `pprestore --yes` (Claude, SSH) → D-Bus activation, "placed", exit 0; no rejection in the journal. The user: the window opened at the same place and size. With this, protocol AC-102b is complete end to end (GetWindows + PlaceWindow, without `PREPPY_DEV_DAEMON`).
  - Regression: `tools/vm-restore-test.sh` → `RESULT: PASS` (`logs/vm-restore-packaging.log`); afterwards the extension in the main session is again `/usr/share/...`, ACTIVE.
- **Result:** ✅ done (2026-12-15).

### Enabling the extension from the CLI (FR-409; user decision 2026-12-16)

#### T-412 · %post notice — ✅ done (2026-12-16)
- **Files:** `packaging/preppy.spec`: `%post` prints to stderr what is left to do (enable the extension, log out and back in; after an upgrade stop `preppyd`). A notice only: no setting changes (FR-404). `INSTALL.md`: the build and installation guide.
- **Verification:** `rpmbuild -ba` + `rpmlint` on the VM.
- **Result:** rpmbuild exit 0, `%check` all `ok`; `rpmlint` 0 errors, the same 5 warnings as T-410; `rpm -qp --scripts` shows the scriptlet; new Requires only `/bin/sh`.

#### T-413 · CLI: offer to enable the extension — ✅ done (2026-12-16)
- **Files:** `internal/extdirs` (`System`: a system copy on disk; shares the system directory list with `Find`), `internal/extenable` (new: `Offer`, pure, a `Shell` interface for `GetExtensionInfo`/`EnableExtension`), `cmd/preppy/enable.go` (new: the D-Bus glue, the question read byte by byte so that the `Continue?` question of `pprestore` gets the next line, terminal check on stdin and stdout), `cmd/preppy/main.go` (`ppsave start` and `pprestore` call `extensionOffer` after the FR-408 warning and before the daemon). Tests: `extenable_test.go`, `extdirs_test.go` (`TestSystem`), `cmd/preppy/enable_test.go`.
- **Covers:** FR-409; AC-409a–d at unit level.
- **Verification:** CHECK `&& go test ./...`.
- **Result:** CHECK + `go test ./...` passed (also after the `enabled` rule of T-415). Mutation: `--yes` ignored in `Offer` → `TestNoConsent` FAILs; `pprestore --yes` passed as `false` → `TestExtensionOfferCalls` FAILs. Every call to GNOME Shell has its own 5 s timeout (the time the user takes to answer does not count). A character device counts as a terminal (`< /dev/null` too: then the answer is EOF = no, nothing is enabled).

#### T-414 · Documentation — ✅ done (2026-12-16)
- **Files:** `README.md` (the question as an alternative to the command; the `preppy` line says it checks only the daemon), `INSTALL.md` (step 6, error table), the `%post` text.
- **Verification:** the user reads and approves.

#### T-415 · VM: AC-409a–e — ✅ done (2026-12-16)
- **Steps (Claude, SSH; with the user's approval, the extension is disabled for the test and enabled again):** the new `preppy` binary in a test directory (the CLI needs no `/usr` path; the daemon stays `/usr/libexec/preppyd`); AC-409d (active: no output), AC-409b (disabled; `N`, `< /dev/null`, `pprestore --yes`: `enabled-extensions` unchanged, exit 2 for `ppsave start`), AC-409a (`ssh -t`, `y`: ACTIVE, recording started, then `ppsave stop`). AC-409c needs a fresh install in the running session: with the user's `dnf reinstall` it is not reproducible (the shell already knows the extension); covered by the unit test.
- **Verification:** the results into this note.
- **Round 1 (2026-12-16, CLI `0.1.0+fr409` in `~/preppy-fr409`, daemon `/usr/libexec/preppyd`):**
  - Finding: the VM screen was locked (`org.gnome.ScreenSaver.GetActive` → true; `idle-delay` 300, `lock-enabled` true). The extension has no `session-modes` in `metadata.json`, so GNOME Shell disables it on lock (journal `[Preppy] disable` 15:08:35, before the test) and enables it again on unlock: `state` INACTIVE, `enabled` true. FR-409 as written then asks to enable an extension that is already enabled.
  - AC-409b ✅ (with the extension disabled for the test): `N` on a pty → the question, then the command hint, `ExtensionMissing`, exit 2; `< /dev/null` and a pipe → no question, the hint, exit 2; `pprestore --dry-run --yes` on a pty → no question, the hint, the plan, exit 0. `enabled-extensions` unchanged in all three.
  - `y` while locked: `EnableExtension` → true, `enabled` true again, `state` stays INACTIVE → "did not become active (state: INACTIVE)", exit 2. `enabled-extensions` is back as before the test.
  - AC-409a, AC-409d: open; they need an unlocked screen.
  - `script` is not installed on the VM; the pty comes from `ssh -tt`.
  - Decision (user): only `enabled` not true is offered; enabled but INACTIVE gets a message (FR-409 and AC-409e added; `TestEnabledButNotRunning`, mutation: without the check it FAILs).
- **Round 2 (2026-12-16, screen unlocked, then locked by the user):**
  - AC-409d ✅: ACTIVE → `ppsave start` no question, exit 0; `ppsave stop` → NothingRecorded 15; `pprestore --dry-run` → the plan, no question, exit 0.
  - AC-409a ✅: disabled (`enabled` false, INACTIVE) → `ppsave start` on a pty, `y` → `Extension enabled.`, `Recording started.`, exit 0, without logging out; `state` 1, `enabled` true; journal `[Preppy] enable`.
  - AC-409e ✅ (new CLI, screen locked by the user): `state` 2, `enabled` true → "enabled but not running now (is the screen locked?)", no question, exit 2; `enabled-extensions` unchanged.
  - AC-409c: unit test only (see the steps).
  - `~/preppy-fr409` removed. The RPM on the VM does not contain FR-409 yet (rebuild + `dnf reinstall`).
- **Round 3 (2026-12-16, installed package):** archives from the clean tree at `fb6c135` (no dist warning); `rpmbuild` exit 0, `%check` 17 × `ok` (`extenable`, `extdirs` included); `rpmlint` 0 errors, the same 5 warnings; the `%post` notice in `rpm -qp --scripts`. The user ran `sudo dnf reinstall` (15:32), with the extension disabled beforehand (`enabled` false, INACTIVE) and `preppyd` stopped.
  - AC-409a ✅ with `/usr/bin/ppsave`: the question, `y` → `Extension enabled.`, `Recording started.`, exit 0; `state` 1, `enabled` true; `ppsave stop` → 15.
  - INSTALL.md step 7 ✅: `rpm -q` version = `preppy --version` = `0.1.0`; `rpm -V` clean; the extension `Path` `/usr/share/…`, `Enabled: Yes`, `State: ACTIVE`; no user copy, no `PREPPY_DEV_DAEMON`; `preppy` exit 0, `preppyd` active, `/proc/<pid>/exe` = `/usr/libexec/preppyd`; `ppsave start` 0 / `ppsave stop` 15; no AccessDenied in the gnome-shell journal; `is-enabled` `static`. (The daemon was already active from AC-409a, so the "inactive before the first call" line was not seen again in this round; it was seen in T-411 and in the smoke test before FR-409.)
- **Round 4 (2026-12-16, clean VM restored by the user; GNOME Shell 51.2):** no preppy package, no user copy, no `environment.d`, no `~/rpmbuild`, `enabled-extensions` `['background-logo@fedorahosted.org']`; the `preppy-build` toolbox was in the snapshot, so `toolbox create` was skipped as INSTALL.md says. INSTALL.md steps 1–4 run as written: archives from `fb6c135` (the dist warning came only from `specs/packaging/tasks.md`, which is not in the archive), `rpmbuild` exit 0 (`PIPESTATUS`), `%check` 17 × `ok`, `rpmlint` 0 errors / the 5 expected warnings, `rpm -qlvp` = the INSTALL.md table. The user ran `sudo dnf install` (first install, 15:38).
  - AC-404 ✅: `gsettings list-recursively org.gnome.shell` identical before the install, after it and after `ppsave start`.
  - AC-409c ✅ (first time on the VM): same session, `GetExtensionInfo` → `{}`; `ppsave start` on a pty → "installed, but GNOME Shell has not loaded it yet; log out and log back in", no question, exit 2 (`ExtensionMissing`, not installed).
  - AC-402 ✅: `preppyd` inactive and `static` before the first call; `ppsave start` activated it, `/proc/<pid>/exe` = `/usr/libexec/preppyd`.
  - The user rebooted the VM (instead of logging out). After login: `state` 6 INITIALIZED, `enabled` false, `preppyd` inactive.
  - AC-409a ✅ from INITIALIZED: the question, `y` → `Extension enabled.`, `Recording started.`, exit 0; `enabled-extensions` gained only `preppy@bakiatmaca.github.io`.
  - INSTALL.md step 7 ✅: version 0.1.0 = rpm; `rpm -V` clean; `Path` `/usr/share/…`, `Enabled: Yes`, `State: ACTIVE`; no user copy or `PREPPY_DEV_DAEMON`; daemon stopped, then `preppy` exit 0 → active, `/usr/libexec/preppyd` (journal: Stopping/Started); `ppsave start` 0, `ppsave stop` 15; no AccessDenied in the gnome-shell journal.
  - The two pre-install comparison files in `~` were removed.
  - AC-407 ✅ (same clean install, after the reboot): `ppsave start` (exit 0, extension ACTIVE, no earlier recording) → the user opened Text Editor and moved/resized it → `ppsave stop` → "Recording written … (1 window(s))", exit 0 → the user closed it → `pprestore --dry-run`: launch through D-Bus activation, place `Virtual-1, (1280, 491) 589×468, workspace 1` → `pprestore --yes`: `placed`, exit 0; no AccessDenied/reject in the journal. The user: the window opened at the same place and size.

#### T-416 · Locked screen: the daemon's message (protocol §5.3) and toolbox create from scratch — ✅ done (2026-12-16)
- **Decision (user, 2026-12-16):** the open items of T-415: (1) b: change `docs/protocol.md` §5.3: the daemon reads `enabled` for INACTIVE/INITIALIZED; `enabled` true → `ExtensionMissing` (same name, exit 2) with the detail `enabled, not running` and the message "enabled but not running now (is the screen locked?); unlock the screen and try again". The CLI's own FR-409 message for this case is dropped, so the message appears once. (2) b: test `toolbox create --assumeyes` with no container and no image.
- **Files:** `internal/extproto/classify.go` (`DetailNotRunning`, the message in `Result.Message`, so the CLI shows it after `ResultFromName`), `classify_test.go` (`TestClassifyEnabledNotRunning`; the INACTIVE+enabled row left `TestClassifyEnabledIgnored`), `internal/extenable` (silent for enabled-but-not-running), `docs/protocol.md` §5.3 (a new row, the `enabled` rule), `specs/protocol/requirements.md` (FR-109 a, AC-109a), `specs/packaging/requirements.md` (FR-409, AC-409e), `docs/design.md` (K18, the risk row), `INSTALL.md` (error table). The extension repository does not use §5.3: no change there.
- **Verification:** CHECK + `go test ./...` passed (17 packages). Mutation: without the `enabled` check, or without the message override, `TestClassifyEnabledNotRunning` FAILs.
- **VM:** `toolbox rm --force preppy-build` + `toolbox rmi --force --all` (no container, no image) → INSTALL.md step 3 as written: `toolbox create --assumeyes` downloaded the image and created the container without a question; `dnf install` "Complete!"; `rpmbuild` exit 0, 17 × `ok`; `rpmlint` 0 errors, 5 warnings (archive from the working tree with these uncommitted changes; dist warning). The user ran `sudo dnf reinstall` (15:56); old daemon stopped. The user locked the screen (`GetActive` true; `state` 2, `enabled` true):
  - AC-409e ✅: `ppsave start` → no question, one line "GNOME extension is enabled but not running now (is the screen locked?); unlock the screen and try again", exit 2; `enabled-extensions` unchanged.
  - `pprestore --dry-run` → the plan + pre-check warning `ExtensionMissing: GNOME extension is enabled but not running now (is the screen locked?) …`, exit 0 (protocol restore FR-308 unchanged); daemon `/usr/libexec/preppyd`.

## To list when done

- Decisions that are hard to change after the lock: the installation paths (`/usr/libexec/preppyd`, tied to the extension's allowlist), the D-Bus service and unit names, the package name.
- The package name `preppy` was kept (user decision 2026-12-15): in the Fedora 45 (fedora, updates) repositories there is no package named `*preppy*`, no package providing `preppy`/`python3dist(preppy)` and none providing `/usr/bin/preppy*`, `ppsave`, `pprestore`. The only known name outside Fedora: ReportLab's `preppy` Python library (from memory, not verified); in Fedora it would be named `python3-preppy`. The remaining theoretical risk is the command name (`~/.local/bin/preppy` through `pip install --user`), not the package name. Renaming after release needs `Obsoletes:`/`Provides:`.
- Suggestions for design.md (written to the user, the file is not changed).
- FR-409: K15 and the installation bullet updated, K18 and the locked-screen risk added to `docs/design.md` (the user asked for the change, 2026-12-16).

#### T-417 · `make dist` stops when git cannot list the files (P, E, G) — ✅ done (2027-01-01)
- **Found by:** `specs/ci-js-tests` T-1207, run 1: in the CI container git refused the checkout ("dubious
  ownership"); `make dist` still exited 0 and packed an empty archive, because the pipe
  `git ls-files | grep | tar` takes the status of `tar` only.
- **Files:** `Makefile` (P), `../preppy-shell-extension/Makefile` (E), `../preppy-gui/Makefile` (G): a first
  recipe line in `dist`, `git ls-files --error-unmatch Makefile >/dev/null` (fails if git cannot read the
  repository or the Makefile is not tracked), with the message `make dist: git cannot list the tracked files`.
  No `pipefail`: the recipes stay POSIX `sh`.
- **Covers:** FR-405 (the archive is never built from an empty file list). User decision 2027-01-01 (option 3:
  fix the defect, keep `make dist` and the CI check).
- **Verification:** in a temporary copy with `.git`: `make dist` in the three projects → exit 0, archive with
  files (P with `vendor/`); in the same copy without `.git` → exit 2, the message, no archive.
- **Result (2027-01-01):** with `.git`: E exit 0 (8 entries), G exit 0 (17 entries), P exit 0 (382 `vendor/`
  entries; `GOCACHE` in a temporary directory, `GOPROXY=off`, because the sandbox cannot write
  `~/.cache/go-build`). Without `.git`: E, G, P exit 2, `make dist: git cannot list the tracked files`,
  no archive.
