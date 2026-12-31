# Autostart Profile – Tasks

> Sources: `specs/autostart-profile/requirements.md` (binding), `specs/autostart-profile/design.md`, `docs/protocol.md` §3, §4, §5.2,
> `specs/gui/requirements.md`, `specs/profiles/requirements.md`, `specs/restore/requirements.md`, `AGENTS.md`.
> Repositories: **P** = `preppy` (Go), **G** = `../preppy-gui` (GJS). The extension is not affected.
> Status: done (2026-12-31).

## Rules

- `specs/profile-edit/tasks.md` § Rules apply as they are, CHECK included (a task is not done until its verification passes; tests never touch the user's recordings or the user's `~/.config/autostart/`: they use temporary `XDG_CONFIG_HOME` and `XDG_STATE_HOME`).
- `docs/protocol.md` changes only in T-1101 (user approval 2026-12-31, FR-1102); T-1111 updates only its status.
- `docs/design.md` is not changed by the agent (K25 was given to the user as a suggestion).
- The recording format stays at schema 4.
- Every VM step that changes state (installing, logging out and back in, writing to the real `~/.config`) is asked first; sudo steps are done by the user.

## Tasks

#### T-1101 · Specs and protocol: CLI 1.9 — ✅ done (2026-12-31)
- **Files:** `docs/protocol.md` §3.1, §3.3, §4, §5.2, §6 (design D-4, D-7); `specs/restore` (Out of scope line, FR-301/FR-304 `RecordingActive` case), `specs/profiles`, `specs/gui` (FR-802 needs 1.9), `specs/packaging` (Out of scope lines → this spec).
- **Covers:** FR-1102 (contract), FR-1111, FR-1113 (contract).
- **Verification:** `git diff --stat` contains only these documents; each of the four specs points to `specs/autostart-profile` (AC-1111).
- **Result (2026-12-31):** `git diff --stat`: `docs/protocol.md` (header, §3.1, new §3.5, §3.3, §4, §5.2, §6) and the four specs only; specs/restore FR-304 also has the `RecordingActive` case (FR-1113), specs/gui FR-802/AC-802 need 1.9. AC-1111 passed.

#### T-1102 · Atomic write that keeps the directory mode (P) — ✅ done (2026-12-31)
- **Files:** `internal/record/store.go` (+ `store_test.go`).
- **Content:** an option for `write`: no `restrictDir`, a temporary-file pattern (design D-2). `record.Write` unchanged.
- **Covers:** FR-1103 (directory not touched); AC-1103 (unit: a 0755 directory stays 0755).
- **Verification:** CHECK `&& go test ./internal/record/`
- **Result (2026-12-31):** CHECK passed; `go test ./internal/record/` ok (`TestWriteSharedKeepsDir`, `TestWriteSharedCreatesDir`, `TestWriteSharedPattern` new; `TestWriteRestrictsDir`, `TestWriteFailureKeepsPrevious` unchanged and passing); `go test ./...` ok. `record.WriteShared(path, data, pattern)`.

#### T-1103 · Package `internal/autostart` (P, new) — ✅ done (2026-12-31)
- **Files:** `internal/autostart/autostart.go` (+ `autostart_test.go`).
- **Content:** `Load`, `Set`, `Clear`, `ClearFor`, `CheckGUI` (design D-1, D-3); entry content (D-2); size limit; the write order.
- **Covers:** FR-1101, FR-1103, FR-1104 (function), FR-1112 (function); AC-1101, AC-1103, AC-1112 (unit).
- **Depends on:** T-1102
- **Verification:** CHECK `&& go test ./internal/autostart/`
- **Result (2026-12-31):** CHECK passed; `go test ./internal/autostart/` ok, 10 tests (paths, missing/unreadable setting incl. size limit and a directory, set/clear with a 0755 autostart directory and another file, invalid names, entry write failure leaves the setting, `ClearFor`, `Exists` incl. the old default place, `CheckProfile`, `CheckGUI`). Passed: AC-1101, AC-1103, AC-1112 (unit). Added to design D-3: `Paths`, `Exists`, `CheckProfile`.

#### T-1104 · Daemon: setting, profile delete, no restore while recording, start check (P) — ✅ done (2026-12-31)
- **Files:** `internal/daemon/restorer.go` (`AutostartGet`, `AutostartSet`, `DeleteProfile` + `ClearFor`, `RecordingOpen` in `RestorerDeps`) (+ `restorer_test.go`, `edit_test.go`); `cmd/preppyd/main.go` (`CheckGUI` at start, `RecordingOpen` wiring) (+ `main_test.go`).
- **Covers:** FR-1102 (`RecordingMissing`, `ProfileInvalid`), FR-1104 (GUI path), FR-1105 (`cleared`), FR-1112, FR-1113; AC-1102, AC-1104, AC-1105 (setting part), AC-1112, AC-1113 (unit).
- **Depends on:** T-1103
- **Verification:** CHECK `&& go test -race ./internal/daemon/ ./cmd/preppyd/`
- **Result (2026-12-31):** CHECK passed; `go test -race ./internal/daemon/ ./cmd/preppyd/` ok. New `internal/daemon/autostart_test.go` (set/get, default at the old place, `RestoreActive` during a restore, missing profile cleared once, unreadable setting kept, `DeleteProfile` clears only its own profile, no plan while recording) and `TestCheckAutostartGUI` in `cmd/preppyd/main_test.go`. The `CheckGUI` check runs after `service.Start` under the `Files` lock; the restorer reads `Recorder.Open` through a closure set before the interface is published. Passed: AC-1102, AC-1104, AC-1105 (setting part), AC-1112, AC-1113 (unit).

#### T-1105 · Bus methods (P) — ✅ done (2026-12-31)
- **Files:** `internal/service/service.go` (`Minor` = 9, `AutostartGet`, `AutostartSet`, introspection, caller check) (+ `methods_test.go`, `service_vmbus_test.go`); `internal/cliclient/restore.go` (`RecordingActive` from `RestorePlan`: message and exit code 13) (+ tests).
- **Covers:** FR-1102, FR-1113 (CLI); AC-1102 (bus), AC-1113 (`pprestore` exit 13).
- **Depends on:** T-1104
- **Verification:** CHECK `&& go test ./...`; on the VM: `tools/vm-bus-test.sh ./internal/service ./internal/cliclient` → `RESULT: PASS` (`Version` 9, introspection as in protocol §3.1). The script creates and deletes `~/preppy-bustest` on the VM.
- **Result (2026-12-31, local):** CHECK passed; `go test ./...` ok (`TestAutostartMethods`; `RecordingActive` → 13 in `TestRestoreDaemonResults`; the vmbus test expects `Version` 9 and the two methods). The CLI needs no 1.9 (`RecordingActive` comes through the generic result mapping).
- **Result (2026-12-31, VM):** `tools/vm-bus-test.sh ./internal/service ./internal/cliclient` → `RESULT: PASS`: `Version` 9, introspection as in protocol §3.1 with `AutostartGet`/`AutostartSet`, subtest `Autostart` (off, `RecordingMissing`, off again); no leftover processes or files; main session gsettings and document portal unchanged.

#### T-1106 · CLI: `ppsave forget` and `preppy profiles` (P) — ✅ done (2026-12-31)
- **Files:** `cmd/preppy/main.go` (`forget` + `ClearFor`, "Autostart turned off"), `cmd/preppy/profiles.go` (`(autostart)` mark) (+ `main_test.go`, `profiles_test.go`).
- **Covers:** FR-1104 (CLI path), FR-1110; AC-1104 (`ppsave forget`, then `ppsave stop` does not turn it on), AC-1110.
- **Depends on:** T-1103
- **Verification:** CHECK `&& go test ./cmd/preppy/`
- **Result (2026-12-31):** CHECK passed; `go test ./cmd/preppy/` ok (`TestProfilesAutostartMark`, `TestForgetAutostart`). The mark is only in `preppy profiles`, not in the numbered list of `pprestore`.

#### T-1107 · GUI: daemon client and GTK-free logic (G) — ✅ done (2026-12-31)
- **Note (2026-12-31):** written from the `preppy` session with the Edit/Write tools at the user's request (Bash cannot write `../preppy-gui` there). No gjs and no node on the development machine: nothing of the GUI has run yet. `deleteQuestion(profile, autostart)` in `src/text.js` is tested here too (FR-1109).
- **Files:** G `src/daemonClient.js` (`autostartGet`, `autostartSet`, `MIN_VERSION` 9), `src/autostart.js` (new: start-check order, clean plan, token check), `src/extensionState.js` (wait without a window, D-9), `src/text.js` (notification texts), `Makefile` (`SRC_FILES`) (+ `tests/unit/autostart.test.js`, `tests/unit/extensionState.test.js`).
- **Covers:** FR-1105 (order), FR-1106 (30 s), FR-1108 (clean plan, `already_open` clean), FR-1108 token rules; AC-1108b (unit).
- **Depends on:** T-1105
- **Verification:** `../preppy-gui/tools/unit-test.sh` → `RESULT: PASS`. The script creates and deletes `~/preppy-gui-unit` on the VM.
- **Result (2026-12-31):** `RESULT: PASS` (gjs 1.90.2): `autostart.test.js` 36 passed, `extensionState.test.js` 10, `order.test.js` 12, `text.test.js` 56, 0 failed.

#### T-1108 · GUI: autostart mode, notification, setting UI (G) — ✅ done (2026-12-31; AC-1109 and the second half of AC-1107b verified by hand in T-1110)
- **Files:** G `src/main.js` (`--autostart`, remote instance exits, hold, offer, 180 s timer, `autostart-load` / `autostart-cancel`, invariant comment D-10), `src/mainWindow.js` (group "At login", `_showPlan` with a given plan, delete confirmation text, `_waitActive` from `extensionState.js`), `SECURITY_AUDIT_GUI.md` (G-06 note; wording approved by the user first).
- **Covers:** FR-1105…FR-1109, FR-1113 (notification).
- **Depends on:** T-1107
- **Result (2026-12-31, VM, nested headless gnome-shell 51, gjs 1.90.2):** a test driver outside the repository (scratchpad `autostart-vm/run.sh` + `scenario.sh`: extension from a temporary `XDG_DATA_HOME`, `preppyd` built here as `PREPPY_DEV_DAEMON`, the GUI from its sources, temporary config and state, `dbus-monitor` on `org.gtk.Notifications`, the actions called with `org.gtk.Actions.Activate`) → `RESULT: PASS`, 0 failures, no leftovers, main session unchanged; GUI log without errors. Passed: AC-1102, AC-1103 (0755 autostart directory and another file kept), AC-1104 (`ppsave forget`), AC-1105 (file removed by hand; off → no notification), AC-1106 (disabled extension: message after 30 s, no Load), AC-1107 (title, "1 window(s)", Load and Cancel; Cancel withdraws, starts nothing, keeps the setting), AC-1107b first half (withdrawn after 180 s), AC-1108 (clean plan: Calculator opens, result notification; skipped window: the GUI window opens, nothing starts), AC-1108b (no, wrong and used token: nothing starts), AC-1110, AC-1113 (Load and `pprestore --dry-run` exit 13 while recording; the recording stays open). Not verified: AC-1109 and the second half of AC-1107b (switch and profile choice in the main window need input on the GUI); the plan page content after Load (only that a window opens and nothing starts); a real click on the notification (T-1110).
- **Verification:** the real GUI in a headless session on the VM with the real preppyd, temporary `XDG_CONFIG_HOME` / `XDG_STATE_HOME`, driven as in profile-reorder T-1007: AC-1101, AC-1105, AC-1106, AC-1107, AC-1107b, AC-1108, AC-1108b (`gdbus call … org.gtk.Actions.Activate` with no, a wrong, a used token), AC-1109, AC-1113.

#### T-1109 · User documentation and packaging (P, G) — ✅ done (2026-12-31)
- **Files:** `README.md`, `../README.md` (autostart), `INSTALL.md`, `packaging/preppy.spec` (version), G packaging version; `docs/protocol.md` status line and §6 ("implemented").
- **Depends on:** T-1105, T-1106, T-1108
- **Verification:** the controls named exist in the GUI sources; `git diff docs/protocol.md` changes only the approved contract and the status; on the VM `systemctl --user show-environment` and the daemon's `PATH` contain the directory of `preppy-gui` (design D-5).

- **Result (2026-12-31):** version 0.7.0 (`packaging/preppy.spec` with a changelog entry, `INSTALL.md`, `README.md`); `README.md` (GUI "At login", profiles: no restore while recording and the `(autostart)` mark, stored data: the setting and the autostart entry); `../README.md` (GUI "At login"); `docs/protocol.md` only the status line and §6. The controls named exist in the GUI sources ("Offer to restore a profile", Load, Cancel, "At login", the delete text). The GUI package needs no own version: `make -C ../preppy-gui VERSION=… dist`; `%{_datadir}/preppy-gui/` in the spec takes `src/autostart.js`. On the VM the user manager's `PATH` contains `/usr/bin` (design D-5).

#### T-1110 · End to end in a real session (VM, asked first) — ✅ done (2026-12-31)
- Needs the user: RPM build and installation (sudo), log out and back in (several times).
- `internal/autostart/`, `src/autostart.js` are new: they must be staged or committed before `make dist`, which packs tracked files only.
- **Steps:** turn autostart on for a profile with three windows in the GUI; log out and back in: the notification, Load, the windows; again with Cancel, and with no click for 3 minutes; again with a missing monitor or a skipped window (plan page); remove the profile with `ppsave forget` (entry gone, no notification at the next login); remove the profile file by hand (the "turned off" notification); disable the extension (the notification after ≤ 30 s, no Load); start a recording in the GUI before Load (`RecordingActive`).
- **By hand (user decision 2026-12-31):** AC-1109 and the second half of AC-1107b, which the T-1108 driver did not cover: in the main window turn the switch on, choose a profile, change it, turn it off; open the main window while the offer is shown and change the setting (the offer must disappear at once); delete the autostart profile (the confirmation says that autostart will be turned off); look at the plan page that Load opens for a plan with a warning.
- **Covers:** AC-1103…AC-1109, AC-1113 in a session; the risks of design § Risks.
- **Depends on:** T-1109
- **Result (2026-12-31, VM Fedora 45, GNOME 51, real session):** RPM `preppy-0.7.0-1.fc45` built in the `preppy-build` toolbox (`rpmbuild -ba` exit 0, `%check` ok incl. `internal/autostart`, rpmlint 0 errors / 7 warnings: no man pages, Source URLs), installed by the user; extension ACTIVE, `Version` 9. Steps done by the user, checked with read-only commands (files, `AutostartGet`, `preppy profiles`, user journal):
  1. Switch on, profile `test3` (3 windows): `autostart.json` `{"version":1,"profile":"test3"}` 0600 in a 0700 directory, entry with `Exec=preppy-gui --autostart` and `TryExec=preppy-gui` 0600, `(autostart)` mark in `preppy profiles`.
  2. Login, real click on Load: the windows open, no GUI window (clean plan).
  3. Cancel: nothing starts, the setting stays.
  4. No click: the offer process ends after 3 minutes, nothing starts.
  5. Profile `warn` (terminal in `/tmp`, Text Editor) chosen in the main window (profile change): Load opens the plan page with the warning; its Restore starts the windows.
  6. Offer shown, main window opened, profile changed to `test3`: the offer disappears at once (AC-1107b second half).
  7. `ppsave start` before Load: nothing starts (AC-1113 in a session).
  8. Extension disabled: the notification without Load, the offer process ends after 29.7 s.
  9. Autostart profile deleted in the GUI: the confirmation says that autostart will be turned off; setting and entry removed.
  10. `ppsave forget test3` while it is the autostart profile: "Autostart turned off.", no notification at the next login.
  11. Profile file `manual.json` removed by hand: the "turned off" notification at login; setting and entry removed.
  12. Profile `last` chosen, then the switch turned off in the main window: setting and entry removed, the profile kept, `AutostartGet` `("", "", [])`.
  - Passed in a session: AC-1101 (modes), AC-1103, AC-1104, AC-1105, AC-1106, AC-1107, AC-1107b, AC-1108, AC-1109, AC-1110, AC-1113.

#### T-1111 · Close the spec — ✅ done (2026-12-31)
- **Files:** this file (statuses, results), `docs/protocol.md` status line.
- **Depends on:** T-1110
- **Verification:** every AC of the requirements is named in a passed task result.
- **Result (2026-12-31):** all 15 ACs are named in a passed result: AC-1101 (T-1103, T-1110), AC-1102 (T-1104, T-1108), AC-1103 (T-1103, T-1108, T-1110), AC-1104, AC-1105 (T-1104, T-1108, T-1110), AC-1106, AC-1107, AC-1107b, AC-1108, AC-1109, AC-1110 (T-1108 or T-1110), AC-1108b (T-1108), AC-1111 (T-1101), AC-1112 (T-1103, T-1104), AC-1113 (T-1104, T-1108, T-1110). Statuses set; design status "implemented"; `docs/protocol.md` status line names T-1110 (status only, contract unchanged).
