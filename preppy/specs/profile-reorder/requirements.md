# Profile reorder – Requirements

> **Approved** (2026-12-25, user). "User decision" marks the points the user chose or accepted in the discussion of 2026-12-25.
> Sources: `specs/profile-edit/requirements.md`, `specs/gui/requirements.md`, `specs/restore/requirements.md`, `specs/record/requirements.md`, `docs/protocol.md` §3, §5.2.

## Goal

The user changes the launch order of the windows of a saved profile in the GUI, by dragging them with the mouse or with the keyboard. Restore waits for the window of each application before it starts the next one (restore FR-305), so a heavy application moved to the end no longer delays the others. Today the launch order is always the order in which the windows were opened while recording.

## In scope

- Moving a window within its profile on the restore plan page: drag and drop, and `Alt+Up` / `Alt+Down`.
- Saving the new order at once.
- The daemon method the GUI needs for this.

## Out of scope

- A CLI command (user decision).
- Changing the focus, the stacking order, the position, the workspace or any other data of a window (user decision).
- Starting applications in parallel, and delays between launches.
- Moving windows between profiles, and ordering the profile list.
- An undo action: the user moves the window back.

## Requirements

### Moving a window

- **FR-1001** On the plan page every row, whatever its `action` (`launch`, `skip`, `already_open`), MUST be movable to any other position by drag and drop with the mouse (user decision). One row is one recorded window; windows of the same application MUST move independently of each other. Every row MUST show a drag handle, and the drop position MUST be visible during the drag. A profile with one window MUST NOT show a handle.
- **FR-1002** While a row or its handle has the keyboard focus, `Alt+Up` and `Alt+Down` MUST move the row by one position (user decision). On the first row `Alt+Up`, and on the last row `Alt+Down`, MUST do nothing.
- **FR-1003** During a drag near the upper or lower edge of a list that is longer than the window, the list MUST scroll, so that every position can be reached.

### Saving

- **FR-1004** A move MUST be saved at once, without a confirmation and without a separate "Save" action (user decision). A drop at the same position, a drop outside the list and a cancelled drag (`Esc`) MUST NOT call the daemon.
- **FR-1005** The daemon MUST write the windows in the new order, with `order` renumbered from 1, and MUST make it the launch order of restore FR-305: the `stable_sequence` values already in the profile are assigned again to the windows, ascending in the new order. All other data of the windows (focus and stacking included), the monitors and `recorded_at` MUST stay the same. The file MUST be written as in record FR-213, FR-213a and FR-213b. The recording format stays at schema 4.
- **FR-1006** After a successful move the GUI MUST show a fresh plan of the profile, and "Restore" MUST run that plan. From the move until the fresh plan is shown, further moves, "Restore", the delete icons and "Add applications" MUST NOT be possible. The scroll position MUST be kept, and after a keyboard move the moved row MUST have the focus again, so that the keys can be pressed repeatedly.

### Errors

- **FR-1007** The move MUST refer to the plan that is shown. If the profile's file changed after the plan, or the plan is unknown or expired, the result MUST be `PlanStale` and nothing must be written.
- **FR-1008** After any error the profile's file MUST be unchanged. The GUI MUST show the message and then a fresh plan; it MUST NOT repeat the move by itself. If there is no fresh plan (e.g. the profile does not exist any more), it MUST return to the refreshed profile list.

### Daemon interface

- **FR-1009** A new method of `io.github.bakiatmaca.Preppy1` MUST take the plan and the complete new order of its windows. An order that does not contain every window of the plan exactly once MUST be refused with `org.freedesktop.DBus.Error.InvalidArgs`, and nothing must be written. The method MUST check the caller (protocol §3.3). While a restore or a plan runs it MUST return `RestoreActive` and change nothing.
- **FR-1010** The CLI interface becomes 1.8 (`Version` = 8), and the GUI MUST require it (gui FR-802). The existing methods keep their signatures and meaning.

## Acceptance criteria

- **AC-1001** (FR-1001) Given: `work` with a `launch`, a `skip` and an `already_open` row. Then: each has a drag handle. When: the first row is dragged below the last one. Then: the drop position was visible during the drag, and the row is the last one. Given: `work` with two Text Editor windows and one Files window. When: the first Text Editor row is moved to the end. Then: the second one is first and Files is second. Given: a profile with one window. Then: there is no handle.
- **AC-1002** (FR-1002) Given: three rows, the first one focused. When: `Alt+Down` twice. Then: it is the last row. When: `Alt+Down` again. Then: nothing changes and the file is not written.
- **AC-1003** (FR-1003) Given: a profile whose rows do not fit in the window. When: the first row is dragged to the lower edge and held there. Then: the list scrolls, and the row can be dropped at the end.
- **AC-1004** (FR-1004) Given: `work` with three windows. When: a row is dropped at another position. Then: no dialog appears and the file has the new order. When: a row is dropped at its own position, dropped outside the list, or the drag is cancelled with `Esc`. Then: the file is not written.
- **AC-1005** (FR-1005) Given: windows A, B, C with `stable_sequence` 10, 20, 30; A focused. When: A is moved to the end. Then: the file has B, C, A with `order` 1, 2, 3 and `stable_sequence` 10, 20, 30; except for these two fields the windows, the monitors and `recorded_at` are unchanged, and the file mode is 0600. When: restore. Then: the applications are started in the order B, C, A, and at the end A has the focus.
- **AC-1005b** (FR-1005) Given: two windows with the same `stable_sequence`. When: they are swapped. Then: the plan shows them in the new order.
- **AC-1006** (FR-1006) Given: a scrolled plan page. When: a row is moved. Then: the scroll position is the same and the page shows the new plan. When: "Restore" is pressed next. Then: the restore runs without `PlanStale`. When: a row is moved with `Alt+Down`. Then: the same row has the focus.
- **AC-1007** (FR-1007) Given: the plan of `work` is shown and `work` is then saved again with `ppsave stop work`. When: a row is moved. Then: `PlanStale`, and the file is unchanged. The same with a plan older than 10 minutes.
- **AC-1008** (FR-1008) Given: AC-1007. Then: the GUI shows the message, then a fresh plan in the order of the file. Given: `work` was removed with `ppsave forget work`. When: a row is moved. Then: the message and the refreshed profile list, and no file is created. Given: the file cannot be written. When: a row is moved. Then: `RecordWriteFailed`, the previous file is unchanged and no temporary file is left.
- **AC-1009** (FR-1009) Given: a plan with three windows. When: the method is called with a missing, a repeated or an unknown window. Then: `InvalidArgs`, and the file is unchanged. When: it is called while a restore runs. Then: `RestoreActive`, and the file is unchanged. When: called from a Flatpak sandbox. Then: `AccessDenied`.
- **AC-1010** (FR-1010) Given: a daemon with `Version` 7. When: the GUI starts. Then: "Daemon and CLI versions are incompatible".

## Changes to other specs

Applied on 2026-12-25 with the user's approval:

- `docs/protocol.md`: CLI interface 1.8 (`ProfileReorder`: §3.1, §3.3, §3.4, §4, §5.2, §6).
- `specs/gui`: FR-802 (`Version` 8) and AC-802.
- `specs/profile-edit`: a note that `specs/profile-reorder` changes the launch order of existing entries.
- `docs/design.md`: K24 (profile editing needs CLI interface 1.8).

## Open questions

- [x] ~~A move changes the modification time of the file, so the profile moves up in the profile list (profiles FR-606) and its date changes~~ → accepted, as when windows are removed or added (user decision 2026-12-25).
