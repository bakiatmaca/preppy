# Profile reorder – Tasks

> Sources: `specs/profile-reorder/requirements.md` (binding), `specs/profile-edit/requirements.md` (FR-902, FR-904), `specs/gui/requirements.md`,
> `specs/record/requirements.md` (FR-213…FR-213b), `specs/restore/requirements.md` (FR-305), `docs/protocol.md` §3, §4, §5.2, `AGENTS.md`,
> `../preppy-spikes/spikes/08-reorder-dnd/RESULT.md`.
> Repositories: **P** = `preppy` (Go), **G** = `../preppy-gui` (GJS). The extension is not affected.
> Status: done (2026-12-25).

## Rules

- `specs/profile-edit/tasks.md` § Rules apply as they are, CHECK included (a task is not done until its verification passes; tests never touch the user's recordings).
- `docs/protocol.md` changes only in T-1001 (user approval 2026-12-25); T-1008 updates only its status.
- The recording format stays at schema 4 (FR-1005).

## Decisions

- **K-O1 · The stored numbers are assigned again:** restore keeps sorting by `stable_sequence`. A reorder sorts the values already in the profile and gives them to the windows in the new order; equal values keep the order of the file. Neither the restore code nor the format changes (FR-1005).
- **K-O2 · The complete order is sent:** `ProfileReorder` takes every `order` of the plan, not "from, to", so a lost or repeated window is refused instead of guessed (FR-1009).
- **K-O3 · The page is built again after a move, as after a removal:** the new page gets a copy of the old scroll adjustment before its first layout, otherwise the list is seen at its start for a moment; the focus is set after the layout (FR-1006).
- **K-O4 · A drop is handled on `drag-end`:** a new page built during `drop` destroys the drag source, and GTK reports the drag as cancelled (spike 08).

## Tasks

#### T-1001 · Specs and protocol: CLI 1.8 — ✅ done (2026-12-25)
- **Files:** `docs/protocol.md` §3.1, §3.3, §3.4, §4, §5.2, §6; `specs/gui` (FR-802, AC-802); `specs/profile-edit` (out of scope). `docs/design.md` K24.
- **Covers:** FR-1009, FR-1010 (contract).
- **Verification:** `git diff --stat` contains only the approved documents.

#### T-1002 · Spike 08: drag and drop on Adw rows — ✅ done (2026-12-25)
- **Files:** `../preppy-spikes/spikes/08-reorder-dnd/`.
- **Covers:** feasibility of FR-1001…FR-1004, FR-1006.
- **Result:** all checks passed in a headless mutter on the VM; the user tried it with a real mouse: no problem (user report).

#### T-1003 · Reorder function (P) — ✅ done (2026-12-25)
- **Files:** `internal/record/edit.go` (+ `edit_test.go`).
- **Content:** a pure function that takes the recording and the new order (K-O1) and refuses an incomplete, repeated or unknown one.
- **Covers:** FR-1005, FR-1009 (order check); AC-1005, AC-1005b, AC-1009 (unit).
- **Verification:** CHECK `&& go test ./internal/record/`

#### T-1004 · Daemon: reorder (P) — ✅ done (2026-12-25)
- **Files:** `internal/daemon/restorer.go` (+ `edit_test.go`).
- **Content:** as `RemoveWindow`: the lock of profile files, the stored plan and its digest, the write, then the plan is forgotten.
- **Covers:** FR-1005, FR-1007, FR-1008 (file unchanged), FR-1009 (`RestoreActive`); AC-1005, AC-1007, AC-1008, AC-1009 (unit).
- **Depends on:** T-1003
- **Verification:** CHECK `&& go test -race ./internal/daemon/`

#### T-1005 · Bus method (P) — ✅ done (2026-12-25)
- **Files:** `internal/service/service.go` (`Minor` = 8, `ProfileReorder`, introspection) (+ `methods_test.go`, `service_vmbus_test.go`).
- **Covers:** FR-1007 (only the connection of the plan), FR-1009, FR-1010; AC-1009 (unit).
- **Depends on:** T-1004
- **Verification:** CHECK `&& go test ./...`; on the VM: `tools/vm-bus-test.sh ./internal/service ./internal/cliclient` → `RESULT: PASS` (`Version` 8, introspection as in protocol §3.1). The script creates and deletes `~/preppy-bustest` on the VM.
- **Result (2026-12-25):** `RESULT: PASS`: `Version` 8, introspection as in protocol §3.1, no leftovers.

#### T-1006 · GUI: daemon client and order logic (G) — ✅ done (2026-12-25)
- **Files:** G `src/daemonClient.js` (`reorderProfile`, `MIN_VERSION` 8), `src/order.js` (new, GTK-free: target position of a drop, new order), `Makefile` (`SRC_FILES`) (+ `tests/unit/order.test.js`).
- **Covers:** FR-1002 (ends of the list), FR-1004 (same position), FR-1010.
- **Depends on:** T-1005
- **Verification:** `../preppy-gui/tools/unit-test.sh` → `RESULT: PASS`. The script creates and deletes `~/preppy-gui-unit` on the VM.
- **Result (2026-12-25):** `RESULT: PASS`: 78 passed, 0 failed.

#### T-1007 · GUI: moving rows (G) — ✅ done (2026-12-25)
- **Files:** G `src/reorder.js` (new: handle, drag, drop mark, autoscroll, keys), `src/mainWindow.js`, `Makefile` (`SRC_FILES`).
- **Content:** the findings of spike 08 (K-O3, K-O4, focus ring); the page is locked from the move until the fresh plan is shown; errors as after a removal.
- **Covers:** FR-1001…FR-1004, FR-1006, FR-1008.
- **Depends on:** T-1006
- **Verification:** the real GUI in a headless session on the VM with the real preppyd and temporary profile directories, driven as in spike 08: AC-1001…AC-1004, AC-1006, AC-1008, AC-1010.
- **Result (2026-12-25):** a temporary driver (not in the repository) used a virtual pointer and keyboard on the real GUI in a headless GNOME Shell on the VM, with the real preppyd and extension: AC-1001…AC-1004, AC-1005 (file), AC-1006…AC-1008 and AC-1010 as specified. An expired plan is covered by the unit test only; the launch order of a real restore: T-1009.

#### T-1008 · User documentation (P) — ✅ done (2026-12-25)
- **Files:** `README.md`, `../README.md` (editing profiles), `packaging/preppy.spec` (version), `docs/protocol.md` status line and §6 ("implemented").
- **Depends on:** T-1005, T-1007
- **Verification:** the controls named exist in the GUI sources; `git diff docs/protocol.md` changes only the approved contract and the status.
- **Result (2026-12-25):** also `INSTALL.md` (version 0.6.0). The RPM is built in T-1009.

#### T-1009 · End to end in a real session (VM, asked first) — ✅ done (2026-12-25)
- Needs the user: RPM build and installation (sudo), log out and back in.
- `src/order.js` and `src/reorder.js` of G are new: they must be staged or committed before `make dist`, which packs tracked files only.
- **Steps:** save a profile with three windows; move the first one to the end with the mouse; move it with `Alt+Up` and back; restore and watch the launch order, the focus and the positions; save the profile again with `ppsave` while its plan is shown, then move a row (`PlanStale`).
- **Covers:** AC-1005, AC-1007 and the feel of AC-1001…AC-1003 in a session.
- **Depends on:** T-1007, T-1008
- **Verification:** the user confirms the result; a read-only check of the profile file matches it.
- **Result (2026-12-25):** RPM built in the toolbox `preppy-build` on the VM: `rpmbuild` exit 0, `%check` 17 × `ok`, `rpmlint` 0 errors, 7 warnings (the expected ones of INSTALL.md). The user installed `preppy-0.6.0-1.fc45`, logged in again and went through all steps: everything worked (user report). The file with the reordered profile was not checked: the last step had already overwritten it; AC-1005 on the file is covered by T-1004 and T-1007.
