# Autostart Profile – Tasks

> Sources: `specs/autostart-profile/requirements.md` (binding), `specs/autostart-profile/design.md`, `docs/protocol.md` §3, §4, §5.2,
> `specs/gui/requirements.md`, `specs/profiles/requirements.md`, `specs/restore/requirements.md`, `AGENTS.md`.
> Repositories: **P** = `preppy` (Go), **G** = `../preppy-gui` (GJS). The extension is not affected.
> Status: not started (2026-12-31).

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

#### T-1102 · Atomic write that keeps the directory mode (P)
- **Files:** `internal/record/store.go` (+ `store_test.go`).
- **Content:** an option for `write`: no `restrictDir`, a temporary-file pattern (design D-2). `record.Write` unchanged.
- **Covers:** FR-1103 (directory not touched); AC-1103 (unit: a 0755 directory stays 0755).
- **Verification:** CHECK `&& go test ./internal/record/`

#### T-1103 · Package `internal/autostart` (P, new)
- **Files:** `internal/autostart/autostart.go` (+ `autostart_test.go`).
- **Content:** `Load`, `Set`, `Clear`, `ClearFor`, `CheckGUI` (design D-1, D-3); entry content (D-2); size limit; the write order.
- **Covers:** FR-1101, FR-1103, FR-1104 (function), FR-1112 (function); AC-1101, AC-1103, AC-1112 (unit).
- **Depends on:** T-1102
- **Verification:** CHECK `&& go test ./internal/autostart/`

#### T-1104 · Daemon: setting, profile delete, no restore while recording, start check (P)
- **Files:** `internal/daemon/restorer.go` (`AutostartGet`, `AutostartSet`, `DeleteProfile` + `ClearFor`, `RecordingOpen` in `RestorerDeps`) (+ `restorer_test.go`, `edit_test.go`); `cmd/preppyd/main.go` (`CheckGUI` at start, `RecordingOpen` wiring) (+ `main_test.go`).
- **Covers:** FR-1102 (`RecordingMissing`, `ProfileInvalid`), FR-1104 (GUI path), FR-1105 (`cleared`), FR-1112, FR-1113; AC-1102, AC-1104, AC-1105 (setting part), AC-1112, AC-1113 (unit).
- **Depends on:** T-1103
- **Verification:** CHECK `&& go test -race ./internal/daemon/ ./cmd/preppyd/`

#### T-1105 · Bus methods (P)
- **Files:** `internal/service/service.go` (`Minor` = 9, `AutostartGet`, `AutostartSet`, introspection, caller check) (+ `methods_test.go`, `service_vmbus_test.go`); `internal/cliclient/restore.go` (`RecordingActive` from `RestorePlan`: message and exit code 13) (+ tests).
- **Covers:** FR-1102, FR-1113 (CLI); AC-1102 (bus), AC-1113 (`pprestore` exit 13).
- **Depends on:** T-1104
- **Verification:** CHECK `&& go test ./...`; on the VM: `tools/vm-bus-test.sh ./internal/service ./internal/cliclient` → `RESULT: PASS` (`Version` 9, introspection as in protocol §3.1). The script creates and deletes `~/preppy-bustest` on the VM.

#### T-1106 · CLI: `ppsave forget` and `preppy profiles` (P)
- **Files:** `cmd/preppy/main.go` (`forget` + `ClearFor`, "Autostart turned off"), `cmd/preppy/profiles.go` (`(autostart)` mark) (+ `main_test.go`, `profiles_test.go`).
- **Covers:** FR-1104 (CLI path), FR-1110; AC-1104 (`ppsave forget`, then `ppsave stop` does not turn it on), AC-1110.
- **Depends on:** T-1103
- **Verification:** CHECK `&& go test ./cmd/preppy/`

#### T-1107 · GUI: daemon client and GTK-free logic (G)
- **Files:** G `src/daemonClient.js` (`autostartGet`, `autostartSet`, `MIN_VERSION` 9), `src/autostart.js` (new: start-check order, clean plan, token check), `src/extensionState.js` (wait without a window, D-9), `src/text.js` (notification texts), `Makefile` (`SRC_FILES`) (+ `tests/unit/autostart.test.js`, `tests/unit/extensionState.test.js`).
- **Covers:** FR-1105 (order), FR-1106 (30 s), FR-1108 (clean plan, `already_open` clean), FR-1108 token rules; AC-1108b (unit).
- **Depends on:** T-1105
- **Verification:** `../preppy-gui/tools/unit-test.sh` → `RESULT: PASS`. The script creates and deletes `~/preppy-gui-unit` on the VM.

#### T-1108 · GUI: autostart mode, notification, setting UI (G)
- **Files:** G `src/main.js` (`--autostart`, remote instance exits, hold, offer, 180 s timer, `autostart-load` / `autostart-cancel`, invariant comment D-10), `src/mainWindow.js` (group "At login", `_showPlan` with a given plan, delete confirmation text, `_waitActive` from `extensionState.js`), `SECURITY_AUDIT_GUI.md` (G-06 note; wording approved by the user first).
- **Covers:** FR-1105…FR-1109, FR-1113 (notification).
- **Depends on:** T-1107
- **Verification:** the real GUI in a headless session on the VM with the real preppyd, temporary `XDG_CONFIG_HOME` / `XDG_STATE_HOME`, driven as in profile-reorder T-1007: AC-1101, AC-1105, AC-1106, AC-1107, AC-1107b, AC-1108, AC-1108b (`gdbus call … org.gtk.Actions.Activate` with no, a wrong, a used token), AC-1109, AC-1113.

#### T-1109 · User documentation and packaging (P, G)
- **Files:** `README.md`, `../README.md` (autostart), `INSTALL.md`, `packaging/preppy.spec` (version), G packaging version; `docs/protocol.md` status line and §6 ("implemented").
- **Depends on:** T-1105, T-1106, T-1108
- **Verification:** the controls named exist in the GUI sources; `git diff docs/protocol.md` changes only the approved contract and the status; on the VM `systemctl --user show-environment` and the daemon's `PATH` contain the directory of `preppy-gui` (design D-5).

#### T-1110 · End to end in a real session (VM, asked first)
- Needs the user: RPM build and installation (sudo), log out and back in (several times).
- `internal/autostart/`, `src/autostart.js` are new: they must be staged or committed before `make dist`, which packs tracked files only.
- **Steps:** turn autostart on for a profile with three windows in the GUI; log out and back in: the notification, Load, the windows; again with Cancel, and with no click for 3 minutes; again with a missing monitor or a skipped window (plan page); remove the profile with `ppsave forget` (entry gone, no notification at the next login); remove the profile file by hand (the "turned off" notification); disable the extension (the notification after ≤ 30 s, no Load); start a recording in the GUI before Load (`RecordingActive`).
- **Covers:** AC-1103…AC-1108, AC-1113 in a session; the risks of design § Risks.
- **Depends on:** T-1109

#### T-1111 · Close the spec
- **Files:** this file (statuses, results), `docs/protocol.md` status line.
- **Depends on:** T-1110
- **Verification:** every AC of the requirements is named in a passed task result.
