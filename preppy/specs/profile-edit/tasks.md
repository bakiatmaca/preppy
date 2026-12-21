# Profile edit – Tasks

> Sources: `specs/profile-edit/requirements.md` (binding), `specs/profiles/requirements.md` (FR-601, FR-602, FR-607), `specs/gui/requirements.md`,
> `specs/record/requirements.md` (FR-204, FR-213…FR-214a), `specs/restore/requirements.md` (FR-303…FR-305), `docs/protocol.md` §3, §4, §5.2, `AGENTS.md`.
> Repositories: **P** = `preppy` (Go), **G** = `../preppy-gui` (GJS). The extension is not affected.
> Status: done (2026-12-21).

## Rules

- `specs/record/tasks.md` § Rules apply as they are (a task is not done until its verification passes; the SPDX line; in git only `status`, `diff`, `log`, `show`; anything that changes the VM is asked about first; on a conflict with the requirements, stop and ask).
- `docs/protocol.md` changes only in T-901 and only for the approved change (user approval 2026-12-21): CLI 1.7; T-910 updates only its status.
- The recording format stays at schema 4 (FR-912).
- Tests never read, write or delete the user's recordings: `XDG_STATE_HOME` and `XDG_CONFIG_HOME` are set to a temporary directory. This also holds for the bus tests on the VM.
- Shared verification (**CHECK** below): `go build ./... && go vet ./... && go vet -tags vmbus ./... && test -z "$(gofmt -l .)"`

## Decisions

- **K-E1 · Pure edit functions in `internal/record`:** removing and appending take a `Loaded` and return a new `Recording`; no bus, clock or file system, like `Normalize` (record FR-212). The daemon reads, checks and writes. `recorded_at` stays the one of the profile, also after an append.
- **K-E2 · Session-specific numbers:** restore sorts by `stable_sequence` and activates by `stacking_index`. An append gives the **new** windows values above the highest stored ones, in their own order; the stored windows keep theirs (FR-907, FR-914).
- **K-E3 · A removal uses the stored plan:** `ProfileRemoveWindow` takes `plan_id` and `order`; the path and the digest come from the plan the daemon keeps, as for `RestoreRun` (FR-904). This also covers a `default` at the old place.
- **K-E4 · One lock for profile files:** the recorder and the restorer are separate today. Everything that reads, changes and writes a profile (`RecordStopProfile`, `RecordStopAppend`, `ProfileRemoveWindow`, `ProfileDelete`) must exclude the others, so that no update is lost between the digest check and the rename. The three new methods return `RestoreActive` while a plan or a restore runs (protocol §3.4).
- **K-E5 · Append checks the profile first:** it is read before the recording is closed, so `RecordingMissing` and `RecordingInvalid` leave the recording open (FR-908).

## Tasks

#### T-901 · Specs and protocol: CLI 1.7 — ✅ done (2026-12-21)
- **Files:** `docs/protocol.md` §3.1, §3.3, §3.4, §4, §5.2, §6; `docs/design.md` K22, K24; `specs/profiles`, `specs/gui`, `specs/record`.
- **Covers:** FR-912 (contract).
- **Verification:** `git show --stat c3ee691` contains only the approved documents.

#### T-902 · Edit functions (P) — ✅ done (2026-12-21)
- **Files:** `internal/record/edit.go` (new) (+ `edit_test.go`).
- **Content:** remove by `order` with renumbering; append with K-E2, focus, monitors added and frame rectangles converted to the stored geometry.
- **Covers:** FR-902, FR-907, FR-913, FR-914; AC-902, AC-907, AC-907b, AC-913, AC-914 (unit).
- **Verification:** CHECK `&& go test ./internal/record/`

#### T-903 · Daemon: remove and delete (P) — ✅ done (2026-12-21)
- **Files:** `internal/daemon/restorer.go`, `cmd/preppyd/main.go` (+ tests).
- **Content:** the lock of K-E4; removal by plan; the last window deletes the file; deletion with `record.ForgetProfile`.
- **Covers:** FR-902…FR-904, FR-911, FR-912 (`RestoreActive`); AC-902, AC-903, AC-904, AC-911, AC-912 (unit).
- **Depends on:** T-902
- **Verification:** CHECK `&& go test -race ./internal/daemon/ ./cmd/preppyd/`

#### T-904 · Daemon: append (P) — ✅ done (2026-12-21)
- **Files:** `internal/daemon/recorder.go`, `cmd/preppyd/main.go` (+ tests).
- **Content:** Stop and append share the reading of windows, processes, folders and monitors; only the target differs.
- **Covers:** FR-907, FR-908, FR-912 (`RestoreActive`), FR-913 (unknown topology); AC-907, AC-908, AC-912 (unit).
- **Depends on:** T-902, T-903
- **Verification:** CHECK `&& go test -race ./internal/daemon/ ./cmd/preppyd/`

#### T-905 · Bus methods (P) — ✅ done (2026-12-21)
- **Files:** `internal/service/service.go` (`Minor` = 7, three methods, introspection) (+ `methods_test.go`, `profiles_test.go`, `service_vmbus_test.go`).
- **Covers:** FR-904 (only the connection of the plan), FR-912; AC-912 (unit).
- **Depends on:** T-903, T-904
- **Verification:** CHECK `&& go test ./...`

#### T-906 · Bus test on the VM (P, asked first) — ✅ done (2026-12-21)
- The script creates and deletes `~/preppy-bustest` on the VM.
- **Covers:** FR-912; AC-912 (introspection as in protocol §3.1, `Version` 7, `../x` → `ProfileInvalid`, an unknown plan → `PlanStale`).
- **Depends on:** T-905
- **Verification:** `tools/vm-bus-test.sh ./internal/service ./internal/cliclient` → `RESULT: PASS`
- **Result (2026-12-21):** `RESULT: PASS`: `Version` 7, introspection as in protocol §3.1; no leftovers, main session unchanged.

#### T-907 · GUI: daemon client and texts (G) — ✅ done (2026-12-21)
- **Files:** G `src/daemonClient.js` (three calls, `MIN_VERSION` 7), `src/text.js` (dialog and notification texts) (+ `tests/unit/text.test.js`).
- **Covers:** FR-912 (`Version`), the texts of FR-901, FR-903, FR-909, FR-910.
- **Depends on:** T-905
- **Verification:** `../preppy-gui/tools/unit-test.sh` → `RESULT: PASS` (asked first: runs on the VM)
- **Result (2026-12-21):** `tools/unit-test.sh` → 56 passed, 0 failed.

#### T-908 · GUI: delete icons (G) — ✅ done (2026-12-21)
- **Files:** G `src/mainWindow.js`, `src/ui.js`.
- **Content:** a delete icon on every plan row and profile row, also on unreadable profiles (their row is insensitive today, which would disable the icon too); confirmation; fresh plan or list afterwards.
- **Covers:** FR-901…FR-904, FR-910.
- **Depends on:** T-907
- **Verification:** `../preppy-gui/tools/unit-test.sh`; every module imports on the VM; AC-901…AC-904, AC-910 in T-911.
- **Result (2026-12-21):** a temporary driver (not in the repository) pressed the buttons of the real GUI in a nested headless shell on the VM, with the real preppyd and extension: AC-901…AC-904 and AC-910 as specified, except AC-904 with an expired plan (unit test only).

#### T-909 · GUI: "Add applications" (G) — ✅ done (2026-12-21)
- **Files:** G `src/mainWindow.js`, `src/main.js`, `src/addWindow.js` (new), `Makefile` (`SRC_FILES`).
- **Content:** recording mode with a fixed target; the notification names it; the dialog with "Add", "Discard recording", "Cancel".
- **Covers:** FR-905, FR-906, FR-908 (dialog), FR-909.
- **Depends on:** T-907
- **Verification:** `../preppy-gui/tools/unit-test.sh`; every module imports on the VM; AC-905, AC-906, AC-908, AC-909 in T-911.
- **Result (2026-12-21):** the same driver: AC-905 (without an open recording), AC-906 (without "Discard recording"), AC-907, and AC-908 with an unreadable profile. The text of the notifications was not checked; T-911.

#### T-910 · User documentation (P) — ✅ done (2026-12-21)
- **Files:** `README.md`, `INSTALL.md`; `docs/protocol.md` status line and §6 ("implemented").
- **Depends on:** T-906, T-908, T-909
- **Verification:** the buttons and messages named exist in the GUI sources; `git diff docs/protocol.md` changes only the status.
- **Result (2026-12-21):** also package version 0.5.0-1 (`packaging/preppy.spec`). RPM built in the toolbox `preppy-build` on the VM from the uncommitted tree: `rpmbuild` exit 0, `%check` 17 × `ok`, `rpmlint` 0 errors, 7 warnings (the expected ones of INSTALL.md).

#### T-911 · End to end in a real session (VM, asked first) — ✅ done (2026-12-21)
- Needs the user: RPM build and installation (sudo), log out and back in, quit a running Preppy first.
- **Steps:** save a profile with three windows; remove one; add two, one of an application that is already in the profile; restore it; remove rows until the profile is gone; delete an unreadable profile; "Cancel" in every dialog.
- **Covers:** AC-901…AC-911 that need a session.
- **Depends on:** T-906, T-908, T-909
- **Verification:** the user confirms the result; a read-only check of the profile files matches it.
- **Result (2026-12-21):** the user installed `preppy-0.5.0-1.fc45` on the VM, logged in again and went through save, remove, add, discard, restore and delete: everything worked (user report).
