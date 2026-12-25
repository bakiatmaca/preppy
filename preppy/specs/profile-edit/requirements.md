# Profile edit – Requirements

> **Approved** (2026-12-21, user). "User decision" marks the points the user chose between alternatives.
> Sources: `specs/profiles/requirements.md`, `specs/gui/requirements.md`, `specs/record/requirements.md`, `specs/restore/requirements.md`, `docs/protocol.md` §3, §5.2.

## Goal

The user edits saved profiles in the GUI: removes a single window from a profile, adds newly opened windows to it, and deletes a whole profile. Today a profile can only be overwritten as a whole, and deleted only on the command line (`ppsave forget`).

## In scope

- Removing one window from a profile, from the restore plan page. Removing the last one deletes the profile.
- Adding windows to a profile with a recording started from the restore plan page.
- Deleting a profile from the profile list.
- A confirmation dialog before every removal and deletion.
- The daemon methods the GUI needs for this.

## Out of scope

- New CLI commands (user decision 2026-12-21); `ppsave forget` stays as it is.
- Renaming, copying or merging profiles.
- Changing the data of an existing entry (position, workspace, command, documents). Changing the launch order: `specs/profile-reorder` (added 2026-12-25 with the user's approval).
- Undoing a removal or a deletion.
- Adding windows that were already open when "Add applications" was pressed (record FR-204).
- Adding from the Stop dialog of "Save" (user decision 2026-12-21): there an existing profile is still overwritten (gui FR-811).

## Requirements

### Remove a window

- **FR-901** Every row of the plan page, whatever its `action` (`launch`, `skip`, `already_open`), MUST have a delete icon with a tooltip. One row is one recorded window (user decision 2026-12-21). Pressing the icon MUST ask for a confirmation that names the application and the profile. "Cancel" MUST change nothing.
- **FR-902** After the confirmation the daemon MUST remove only that window from the profile and renumber `order` from 1. All other data of the remaining windows, the monitors and `recorded_at` MUST stay the same. The file MUST be written as in record FR-213, FR-213a and FR-213b. The GUI MUST then show a fresh plan of the profile.
- **FR-903** If the window is the last one of the profile, the confirmation MUST say that the profile will be deleted too. The daemon MUST then delete the profile (as FR-911) instead of writing one without windows, and the GUI MUST return to the refreshed profile list.
- **FR-904** The removal MUST refer to the plan that is shown. If the profile's file changed after the plan, or the plan is unknown or expired, the result MUST be `PlanStale` and nothing must be written. The GUI MUST show the message and then a fresh plan; it MUST NOT repeat the removal by itself.

### Add windows

- **FR-905** The plan page MUST have an "Add applications" button (user decision 2026-12-21). It MUST call `RecordStart` and enter recording mode as in gui FR-809, with the profile of the page as the fixed target; the notification MUST name it. `RecordingActive` MUST be handled as in gui FR-810.
- **FR-906** In this mode "Stop", and activating the application again, MUST open a dialog that names the target profile and offers "Add", "Discard recording" (gui FR-816) and "Cancel" (back to recording mode, the notification is shown again). Only "Add" MUST write to the profile; the notification action itself MUST NOT (security audit G-06).
- **FR-907** The daemon MUST append the windows opened since the start (record FR-204) after the existing windows of the profile. A window MUST also be added when its application is already in the profile (user decision 2026-12-21). The existing windows MUST NOT change. The new windows MUST come after them in the launch order of restore FR-305, in their own opening order, also when they were recorded in another session.
- **FR-908** Errors (in every case the profile's file stays unchanged and none is created):
  - No new window: `NothingRecorded`; the recording is closed (record FR-214a).
  - The profile does not exist any more: `RecordingMissing`; it cannot be read: `RecordingInvalid`. The recording MUST stay open, and the dialog MUST show the message and stay open.
  - The file cannot be written: `RecordWriteFailed`; the recording is closed (record FR-213b).
- **FR-909** After a successful add the GUI MUST send one notification with the profile name, the number of added windows and the warnings, and quit. On `NothingRecorded`, `RecordWriteFailed` and other errors that close the recording it MUST send one notification with the result message and quit.

- **FR-913** Monitors (user decision 2026-12-21): a monitor of the current topology that the profile does not have MUST be added to it when an added window is on it. The monitors already in the profile MUST NOT change. If the geometry of such a monitor is different now, the frame rectangle of an added window on it MUST be converted to the stored geometry: relative to the monitor and scaled by the ratio of the sizes, as in restore FR-303. If the current topology cannot be read, the window MUST still be added, with a warning (record FR-208).
- **FR-914** Focus and stacking (user decision 2026-12-21): the stored focus MUST stay; an added window MUST NOT be recorded as focused, unless no window of the profile is. The added windows MUST be stacked above the existing ones, in their own stacking order.

### Delete a profile

- **FR-910** Every row of the profile list, including an unreadable profile, MUST have a delete icon with a tooltip. Pressing it MUST NOT open the plan and MUST ask for a confirmation that names the profile. "Cancel" MUST change nothing. After the deletion the list MUST be refreshed; if it fails, the GUI MUST show the error.
- **FR-911** The daemon MUST delete only the given profile. Deleting `default` MUST also remove the recording at the old place (profiles FR-607). A profile that does not exist any more MUST count as deleted.

### Daemon interface

- **FR-912** The new methods of `io.github.bakiatmaca.Preppy1` MUST check the caller (protocol §3.3) and, where they take one, the profile name (profiles FR-601, `ProfileInvalid`). While a restore runs they MUST return `RestoreActive` and change nothing. The CLI interface becomes 1.7 (`Version` = 7), and the GUI MUST require it (gui FR-802). The existing methods keep their signatures and meaning; the recording format stays at schema 4.

## Acceptance criteria

- **AC-901** (FR-901) Given: a plan with a `launch`, a `skip` and an `already_open` row. Then: each has a delete icon. When: the icon, then "Cancel". Then: the dialog named the application and the profile; the file is byte for byte unchanged.
- **AC-902** (FR-902) Given: `work` with two Text Editor windows and one Files window. When: the first Text Editor row is removed. Then: the file has two windows with `order` 1 and 2; except for `order` they, the monitors and `recorded_at` are unchanged; the file mode is 0600; the page shows the new plan with two rows.
- **AC-903** (FR-903) Given: `work` with one window. When: the delete icon. Then: the dialog says that the profile will be deleted. When: confirmed. Then: `profiles/work.json` does not exist, and the profile list is shown without `work`.
- **AC-904** (FR-904) Given: the plan of `work` is shown and `work` is then saved again with `ppsave stop work`. When: a row is removed. Then: the `PlanStale` message, the file is unchanged, and a fresh plan is shown. The same with a plan older than 10 minutes.
- **AC-905** (FR-905) Given: the plan page of `work`. When: "Add applications". Then: no GUI window is open, a notification that names `work` is shown, and the GUI process is alive. Given: a recording is already open. Then: the question of gui FR-810 is shown.
- **AC-906** (FR-906) Given: AC-905. When: "Stop" in the notification. Then: the dialog names `work`, and the file is unchanged. When: "Cancel". Then: the recording is still open and the notification is shown again. When: "Discard recording" and the confirmation. Then: the file is unchanged and no recording is open.
- **AC-907** (FR-907) Given: `work` with one Text Editor window. When: "Add applications", a Text Editor and a Files window are opened, "Stop", "Add". Then: the file has three windows; the first is unchanged; the others follow with `order` 2 and 3.
- **AC-907b** (FR-907) Given: a profile whose `stable_sequence` values are higher than those of the current session (recorded before a reboot). When: a window is added. Then: it is the last entry of the plan.
- **AC-908** (FR-908) Given: an add to `work`. When: "Add" with no new window. Then: `NothingRecorded`, the file is unchanged, no recording is open. When: `work` was removed with `ppsave forget work` before "Add". Then: `RecordingMissing` in the dialog, no file is created, the recording is still open. When: the file cannot be written. Then: `RecordWriteFailed`, the previous file is unchanged and no temporary file is left.
- **AC-909** (FR-909) Given: AC-907. Then: exactly one notification with `work` and 2 added windows appears, and the GUI process exits.
- **AC-910** (FR-910) Given: `default`, `work` and an unreadable `bad`. Then: each row has a delete icon. When: the icon of `work`, then "Cancel". Then: no plan was opened and all files are unchanged. When: `bad` is deleted and confirmed. Then: only `bad.json` is removed and the list shows the other two.
- **AC-911** (FR-911) Given: a `default` only at the old place (`~/.config/preppy/`), and `work`. When: `default` is deleted. Then: the old file is removed and `work` is unchanged. When: a profile that was removed in the meantime is deleted. Then: no error; the list is refreshed.
- **AC-912** (FR-912) Given: a restore is running. When: each new method is called. Then: `RestoreActive`, no file changes. When: called from a Flatpak sandbox. Then: `AccessDenied`. When: a method that takes a name is called with `../x`. Then: `ProfileInvalid`. Given: a daemon with `Version` 6. When: the GUI starts. Then: "Daemon and CLI versions are incompatible".

- **AC-913** (FR-913) Given: `work` with one window on monitor A (1920×1080). When: a window on A and one on a new monitor B are added. Then: the profile has A, unchanged, and B. Given: A is 3840×2160 now. When: a window at (1920, 1080) relative to A with the size 960×540 is added. Then: it is stored at (960, 540) relative to A with the size 480×270, and A is unchanged.
- **AC-914** (FR-914) Given: `work` with two windows, the first focused. When: two windows are added, the last one focused. Then: only the first window of the profile is recorded as focused; both added windows have a higher `stacking_index` than the existing ones and keep their order between them.

## Changes to other specs

Applied on 2026-12-21 with the user's approval:

- `specs/profiles`, `specs/gui`: "Out of scope"; gui FR-802 (`Version` 7) and AC-802.
- `specs/record`: FR-213 (a Stop can also append to a profile).
- `docs/protocol.md`: CLI interface 1.7 (`ProfileRemoveWindow`, `RecordStopAppend`, `ProfileDelete`: §3.1, §3.3, §3.4, §4, §5.2, §6).
- `docs/design.md`: K22, K24 (profile editing).

## Open questions

- [x] ~~Monitor layout changed between the save and the add~~ → FR-913 (user decision 2026-12-21).
- [x] ~~Focus and stacking after an add~~ → FR-914 (user decision 2026-12-21).
- [x] ~~Second window of a single-process application~~ → it is added without a warning; the restore result is enough (user decision 2026-12-21). Such a window may not open on restore if the application has no `new-window` action (known limitation, restore FR-302).
