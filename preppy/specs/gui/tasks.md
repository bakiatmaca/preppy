# GUI – Tasks

> Sources: `specs/gui/requirements.md` (binding), `specs/record/requirements.md` (FR-204), `specs/restore/requirements.md` (FR-310),
> `specs/profiles/requirements.md` (FR-601, FR-606), `docs/protocol.md` §3, §4, §5.2, `AGENTS.md`.
> Repositories: **P** = `preppy` (Go), **G** = `../preppy-gui` (GJS). The extension is not affected.
> Status: done (2026-12-18).

## Rules

- `specs/record/tasks.md` § Rules apply as they are (a task is not done until its verification passes; the SPDX line; in git only `status`, `diff`, `log`, `show`; anything that changes the VM is asked about first; on a conflict with the requirements, stop and ask).
- `docs/protocol.md` changes only in T-801 and only for the approved change (user approval 2026-12-18): CLI 1.5.
- Shared verification (**CHECK** below): `go build ./... && go vet ./... && go vet -tags vmbus ./... && test -z "$(gofmt -l .)"`

## Decisions

- **K-G1 · The daemon lists the profiles** (`ListProfiles`) with `record.Profiles()`, so the GUI reads no files and the order is the CLI's (profiles FR-606).
- **K-G2 · One predicate for "a window of the GUI"** (`extproto.Window.PreppyGUI`), used by the recording filter (record FR-204) and the already-open check (restore FR-310).

## Tasks

#### T-801 · Protocol: CLI 1.5 — ✅ done (2026-12-18)
- **Files:** `docs/protocol.md` §3.1, §3.3, §4, §6; `specs/record` FR-204; `specs/restore` FR-310.
- **Covers:** FR-804, FR-813 (contract).
- **Verification:** `git diff docs/protocol.md specs/record specs/restore` contains only the approved change.

#### T-802 · Daemon: `ListProfiles`, `Version` 5 (P) — ✅ done (2026-12-18)
- **Files:** `internal/service/service.go` (+ `profiles_test.go`, `service_vmbus_test.go`).
- **Covers:** FR-804; AC-804 (unit, bus).
- **Verification:** CHECK `&& go test ./internal/service/`

#### T-803 · Daemon: GUI windows not recorded, not open (P) — ✅ done (2026-12-18)
- **Files:** `internal/extproto/windows.go`, `internal/record/normalize.go`, `internal/restore/caller.go` (+ tests).
- **Covers:** FR-813; AC-813 (unit).
- **Verification:** CHECK `&& go test ./internal/extproto/ ./internal/record/ ./internal/restore/`

#### T-804 · Bus check on the VM (P) — ✅ done (2026-12-18)
- **Files:** `tools/vm-bus-test.sh` (if needed).
- **Covers:** AC-804 (introspection §3.1 v1.5, `ListProfiles` reply).
- **Verification:** `tools/vm-bus-test.sh ./internal/service` passes (asked first: runs on the VM).

#### T-805 · GUI project skeleton (G) — ✅ done (2026-12-18)
- **Files:** G `AGENTS.md`, `Makefile`, `bin/preppy-gui.in`, `data/` (`.desktop`, symbolic icon), `src/main.js`; root `AGENTS.md`.
- **Verification:** `desktop-file-validate` on the VM (the VM has no `make`) and `make install DESTDIR=$tmp` locally (tree as FR-815); every module imports with gjs 1.90.2 / libadwaita 1.10 / GTK 4.24 on the VM. AC-801 in T-810.
- **Covers:** FR-801, FR-815.

#### T-806 · Daemon client, handshake, extension check, messages (P + G)
- **Files:** P `internal/extproto/guimessages_test.go` (generates and checks `../preppy-gui/src/messages.js`); G `src/daemonClient.js`, `src/extension.js`, `src/text.js`.
- **Covers:** FR-802, FR-803, FR-814.
- **Status:** ✅ done (2026-12-18); behaviour in a session: T-810.
- **Verification:** `go test ./internal/extproto/ -run TestGUIMessages` (passes) `&& ../preppy-gui/tools/unit-test.sh`

#### T-807 · Profile list and restore (G) — ✅ done (2026-12-18, unit); behaviour in a session: T-810
- **Files:** G `src/mainWindow.js`, `src/main.js`, `src/text.js` (+ `tests/unit/text.test.js`).
- **Covers:** FR-805…FR-808.
- **Verification:** `../preppy-gui/tools/unit-test.sh`; AC-805…AC-808 in T-810.

#### T-808 · Save / Stop (G) — ✅ done (2026-12-18, unit); behaviour in a session: T-810
- **Files:** G `src/stopWindow.js`, `src/main.js`.
- **Covers:** FR-809…FR-812.
- **Verification:** `../preppy-gui/tools/unit-test.sh`; AC-809…AC-812 in T-810.

#### T-809 · Packaging (P + G) — ✅ done (2026-12-18)
- **Files:** `Makefile`, `packaging/` (RPM `Requires: gjs, libadwaita`), `specs/packaging` change (to be approved). The GUI's own `make install` exists (T-805); this task wires it into the single package (K15).
- **Covers:** FR-815; AC-815; packaging FR-401, FR-405, FR-406 (changed 2026-12-18 with the user's approval).
- **Result:** G `make dist`; `.spec` `Source2`, `Requires: gjs, hicolor-icon-theme`, `BuildRequires: desktop-file-utils`, `%check` `desktop-file-validate`, Release 4; `INSTALL.md`. VM toolbox `preppy-build` (G archive made by hand from the untracked tree): `rpmbuild` exit 0, `%check` 17 × `ok` + `desktop-file-validate`; `rpmlint` 0 errors, 7 warnings (`no-manual-page-for-binary` ×4, `invalid-url Source0…2`); `rpm -qlvp` = INSTALL.md table. `Requires: libadwaita` (and the typelib paths) was the rpmlint error `explicit-lib-dependency`; GTK 4 and libadwaita ≥ 1.5 come with `gnome-shell >= 51`.

#### T-810 · End to end in a real session (VM, asked first) — ✅ done (2026-12-18)
- **Covers:** AC-801…AC-815 that need a session.
- **Result:** the user installed `preppy-0.3.0-4.fc45` on the VM, logged in again and ran the INSTALL.md "The GUI" steps (save into a new profile with the name check, restore from the plan): everything worked as specified (user report). Read-only check afterwards: `profiles/coding-work.json` holds only `org.gnome.Nautilus.desktop` and `org.gnome.Ptyxis.desktop`, no window of `io.github.bakiatmaca.Preppy.Gui` (AC-813); no GUI process left, every `app-gnome-io.github.bakiatmaca.Preppy.Gui-*.scope` of the test ended (FR-808, FR-812).

## Bug fix: leaving recording mode without saving (user report 2026-12-18)

The GUI could not leave recording mode without saving: the Stop dialog's "Cancel" returns to recording mode (FR-811), and a recording left open in the daemon made every "Save" end in `RecordingActive` with only "Stop" offered (FR-810). The daemon had no way to close a recording without writing it (the CLI neither: only stopping preppyd, record FR-214). User decision: `RecordCancel` (CLI 1.6) and `ppsave cancel`.

#### T-811 · Protocol 1.6 and daemon `RecordCancel` (P) — ✅ done (2026-12-18)
- **Files:** `docs/protocol.md` §3.1, §3.3, §4, §5.2, §6; `specs/record` FR-220, AC-220; `internal/daemon/recorder.go` (`Cancel`), `internal/service/service.go` (`RecordCancel`, `Version` 6) (+ `recorder_test.go`, `methods_test.go`, `service_vmbus_test.go`).
- **Covers:** record FR-220; gui FR-816.
- **Verification:** CHECK `&& go test ./internal/daemon/ ./internal/service/ && tools/vm-bus-test.sh ./internal/service`
- **Note:** the first bus run failed: `ListProfiles` read the VM user's real profile (`coding-work`), because `TestService` did not isolate `XDG_STATE_HOME` (a gap of T-802's test). `TestService` now sets `XDG_STATE_HOME` and `XDG_CONFIG_HOME` to a temporary directory; nothing was written or removed on the VM.

#### T-812 · CLI `ppsave cancel` (P) — ✅ done (2026-12-18)
- **Files:** `internal/cliclient/client.go` (`RecordCancel`, `RequireCancel`), `cmd/preppy/main.go`, `README.md` (+ tests).
- **Covers:** record FR-220; AC-220 (unit).
- **Verification:** CHECK `&& go test ./internal/cliclient/ ./cmd/preppy/`

#### T-813 · GUI "Discard recording" (G) — ✅ done (2026-12-18)
- **Files:** `src/stopWindow.js`, `src/main.js`, `src/ui.js` (`choose`), `src/daemonClient.js` (`recordCancel`, `MIN_VERSION` 6).
- **Covers:** FR-802 (1.6), FR-810, FR-816; AC-816.
- **Verification:** `../preppy-gui/tools/unit-test.sh` (passes); every module imports on the VM (passes); RPM `preppy-0.3.0-5` built (`%check` 17 × ok, rpmlint 0 errors); AC-816 in a real session: the user installed `0.3.0-5` and confirmed that everything works (2026-12-18). On the first try the old GUI process (started before the upgrade) was still running and the new launch only raised it; after it was stopped the new code ran. INSTALL.md now says to quit Preppy on an upgrade.
