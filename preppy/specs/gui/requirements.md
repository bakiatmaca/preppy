# GUI – Requirements

## Goal
Let the user use preppy without a terminal, from a GNOME-native application window: see the saved profiles, restore a profile after reviewing and confirming its plan, and prepare a new layout in recording mode and save it into an existing or a new profile. Long-running work runs in the background; the result arrives as a notification and the application quits by itself.

## In scope
- Profile list: name, window count, last modified; an unreadable profile is shown with its error.
- Restore flow: select a profile → show its plan (applications and warnings) → "Restore" confirms → work runs in the background → summary notification → the application quits.
- Save flow: "Save" starts a recording → the window closes → a persistent notification with a "Stop" action → "Stop" asks for an existing profile (overwrite confirmation) or a new name → result notification → the application quits.
- Launching the application again during a recording goes straight to "Stop"; an open recording left in the daemon (`RecordingActive`, e.g. after the GUI crashed) is offered to be stopped.
- Extension check at start (as the CLI, K18): if the GNOME extension is disabled, ask for consent and enable it; if the user declines or it cannot be enabled, show why and quit.
- Daemon additions: D-Bus method `ListProfiles` (CLI interface v1.5); the GUI's own windows are never recorded.
- Error messages use the same result names and messages as the CLI (protocol §5.2).
- `.desktop` file, icon, installation in the single package (K15).

## Out of scope
- Renaming profiles. Deleting them: `specs/profile-edit` (changed 2026-12-21 with the user's approval).
- Restoring a part of the plan: it is confirmed or cancelled as a whole. Removing a window from the profile and adding windows to it: `specs/profile-edit` (changed 2026-12-21 with the user's approval).
- Automatic restore at login: an offer at session start is `specs/autostart-profile` (changed 2026-12-31 with the user's approval).
- A top bar indicator or any UI inside the extension.
- Flatpak distribution (the daemon refuses Flatpak callers, protocol §3.3).
- Translation (i18n): English only in the first version.
- A live window list during a recording.

## Requirements
### Application and start
- **FR-801** The GUI MUST be a single-instance GApplication with the id `io.github.bakiatmaca.Preppy.Gui`. A second launch MUST activate the running instance and MUST NOT start a second process.
- **FR-802** At start the GUI MUST read the `Version` of `io.github.bakiatmaca.Preppy1`. If the interface is missing or `Version` < 9 (changed 2026-12-18: `RecordCancel`, FR-816; 2026-12-21: `specs/profile-edit` FR-912; 2026-12-25: `specs/profile-reorder` FR-1010; 2026-12-31: `specs/autostart-profile` FR-1102), it MUST show "Daemon and CLI versions are incompatible" and quit. If the daemon cannot be reached, it MUST show "preppyd is not running" and quit. In both cases it MUST make no other call.
- **FR-803** After FR-802 the GUI MUST read the extension state with `GetExtensionInfo`:
  - If `enabled` is not true, it MUST ask for consent before enabling. On "yes" it MUST call `EnableExtension` and wait up to 5 s for `ACTIVE`.
  - On "no", on a failed enable, or for an extension the running shell has not scanned yet, it MUST show the reason and quit ("log out and log back in" for the not-scanned case).
  - When `enabled` is true but the extension is not running (screen locked), it MUST NOT offer to enable it.

### Profiles
- **FR-804** The daemon MUST publish `ListProfiles() → a(stus)` (name, mtime in unix seconds, window count, error text; `""` = readable) in the order of `record.Profiles()` (`default` first). It MUST apply the caller check of protocol §3.3 and set `Version` = 5.
- **FR-805** The main window MUST show every profile from `ListProfiles` with its name, window count and modification date. A profile with an error MUST be shown with its error text and MUST NOT be restorable. With no profiles, it MUST show an empty state with the "Save" action.

### Restore
- **FR-806** Selecting a readable profile MUST call `RestorePlanProfile` and show every plan entry (`app_id`, `action`, `method`, `command`, `reason`, `documents`) and every warning. Nothing MUST be launched before the user presses "Restore". "Cancel" MUST return to the list without calling `RestoreRun`.
- **FR-807** "Restore" MUST call `RestoreRun` with that `plan_id` on the same D-Bus connection that made the plan. It MUST hide the window and keep the process alive until the reply arrives, with a call timeout of (number of `launch` entries × 30 s + 30 s).
- **FR-808** When `RestoreRun` returns, the GUI MUST send exactly one notification: on success with the count per `status`, on error with the result message (e.g. `PlanStale`). It MUST quit afterwards.

### Save / Stop
- **FR-809** "Save" MUST call `RecordStart`. On success it MUST close all its windows, keep the process alive, and show a notification "Recording" with a "Stop" action and the priority `urgent` (it stays on screen until it is used or dismissed; needs no extra permission; user decision 2026-12-18).
- **FR-810** While a recording is open, activating the application (a new launch, or the notification body) MUST open the Stop dialog. If `RecordStart` returns `RecordingActive`, the GUI MUST offer to open the Stop dialog or to discard the recording (FR-816; changed 2026-12-18 with the user's approval).
- **FR-811** The Stop dialog MUST offer the existing profiles and a new-name entry. A new name MUST be checked against the FR-601 rules before any call; on an invalid name it MUST show the rule and the suggestion. Choosing an existing profile MUST ask for overwrite confirmation. Confirming MUST call `RecordStopProfile(name)`. "Cancel" MUST return to recording mode with the notification shown again.
- **FR-812** After `RecordStopProfile` the GUI MUST send one notification: on success with the window count and the warnings; on `NothingRecorded`, `RecordWriteFailed` or other errors with the result message. It MUST quit afterwards. On `ProfileInvalid` it MUST stay in the dialog instead.

- **FR-816** Discard (added 2026-12-18 with the user's approval; user report: the GUI could not leave recording mode without saving): the Stop dialog MUST offer "Discard recording". After a confirmation it MUST call `RecordCancel` (record FR-220), send one notification "Recording discarded" and quit. On "Cancel" of the confirmation the dialog stays open. A `NoRecording` reply counts as discarded (the recording is already closed). Discarding from the `RecordingActive` question of FR-810 keeps the main window open instead and shows the result there.

### Daemon
- **FR-813** At Stop the daemon MUST drop every window whose `gtk_application_id` is `io.github.bakiatmaca.Preppy.Gui` or whose `app_id` is `io.github.bakiatmaca.Preppy.Gui.desktop`. In restore such a window MUST never count as `already_open`.

### Display and packaging
- **FR-814** For every result of protocol §5.2, the GUI MUST show the same message as the CLI. The GUI keeps a copy of the message table of `internal/extproto`, generated from it; a Go test MUST fail when the copy differs from the table (user decision 2026-12-18; the protocol does not change). Every string from the daemon MUST be shown as plain text (no Pango markup), with control and bidi characters escaped as in V-03.
- **FR-815** `make install` MUST install the GUI sources, a launcher, the `.desktop` file and the icon. `desktop-file-validate` MUST pass on the `.desktop` file.

## Acceptance criteria
- **AC-801** (FR-801) Given: the GUI is running. When: it is launched again. Then: the existing window comes to the front and there is a single GUI process (`pgrep -f preppy-gui` → 1).
- **AC-802** (FR-802) Given: a daemon with `Version` 8 (or preppyd stopped and not activatable). When: the GUI starts. Then: it shows "Daemon and CLI versions are incompatible" (or "preppyd is not running") and quits, and the daemon log shows no other call.
- **AC-803a** (FR-803) Given: the extension is disabled. When: the GUI starts and the user answers "yes". Then: `EnableExtension` is called, the extension becomes `ACTIVE` within 5 s, and the profile list is shown.
- **AC-803b** (FR-803) Given: the extension is disabled. When: the user answers "no". Then: the GUI shows the reason and quits, and the extension stays disabled.
- **AC-803c** (FR-803) Given: the screen is locked (`INACTIVE`, `enabled` true). When: the GUI starts. Then: no consent question is asked.
- **AC-804** (FR-804) Given: profiles `default`, `work` and a broken `bad.json`. When: `gdbus call … ListProfiles`. Then: three entries, `default` first, `bad` with a non-empty error text; introspection shows `Version` 5. When: the same call is made from a Flatpak sandbox. Then: `AccessDenied`.
- **AC-805** (FR-805) Given: the profiles of AC-804. When: the main window opens. Then: all three are listed with window count and date; `bad` shows its error and cannot be selected for restore. Given: no profiles. Then: an empty state with "Save" is shown.
- **AC-806** (FR-806) Given: profile `work` with two applications. When: the user selects it. Then: the plan with two entries and the warnings is shown, and no new window or process appears. When: "Cancel". Then: the list is shown again and `RestoreRun` is never called (daemon log).
- **AC-807** (FR-807) Given: the plan of AC-806. When: "Restore". Then: the window disappears, the GUI process keeps running during the restore, and the two applications open.
- **AC-808** (FR-808) Given: AC-807 running. When: `RestoreRun` returns. Then: one notification with the per-status counts appears, and the GUI process exits. Given: the profile file was changed after the plan. Then: the notification shows the `PlanStale` message.
- **AC-809** (FR-809) Given: the profile list. When: "Save". Then: no GUI window is open, a "Recording" notification with a "Stop" action is shown, and the GUI process is alive.
- **AC-810a** (FR-810) Given: a recording opened by the GUI. When: the GUI is launched again. Then: the Stop dialog opens.
- **AC-810b** (FR-810) Given: a recording opened with `ppsave start` (the GUI is not running). When: the GUI is launched and "Save" is pressed. Then: `RecordingActive` is reported and opening the Stop dialog or discarding the recording is offered.
- **AC-811** (FR-811) Given: the Stop dialog. When: the new name `Coding Work` is entered. Then: the rule and the suggestion `coding-work` are shown, and no D-Bus call is made. When: the existing `work` is chosen. Then: an overwrite confirmation is asked. When: "Cancel". Then: the recording is still open and the notification is shown again.
- **AC-812** (FR-812) Given: a recording with two new windows. When: Stop into `new-one`. Then: `profiles/new-one.json` is written, a notification with "2 windows" appears, and the GUI exits. Given: no new windows. Then: the `NothingRecorded` message is shown, and the previous file is unchanged.
- **AC-813** (FR-813) Given: a recording. When: the Stop dialog is open during the `RecordStopProfile` call. Then: the written recording contains no window of `io.github.bakiatmaca.Preppy.Gui` (unit test of the filter, and a VM check). Given: a GUI window open during restore. Then: no plan entry is `already_open` because of it.
- **AC-814** (FR-814) Given: a plan whose `command` contains `<b>`, a control character and a bidi override. When: the plan is shown. Then: `<b>` appears literally and the others appear as `\xNN` / `\uNNNN`.
- **AC-816** (FR-816) Given: "Save" was pressed, two applications were opened. When: Stop dialog → "Discard recording" → confirm. Then: a "Recording discarded" notification, the GUI process exits, no profile file changed; launching the GUI again shows the profile list, and "Save" starts a new recording (no `RecordingActive`). Given: a recording left open by a killed GUI. When: "Save" → "Discard". Then: "Recording discarded" is shown, the profile list stays open, and "Save" starts a new recording.
- **AC-815** (FR-815) Given: `make install DESTDIR=$tmp`. Then: the launcher, sources, `.desktop` and icon are present in the tree, and `desktop-file-validate` returns 0.

## Changes to other specs

Applied on 2026-12-18 with the user's approval: `docs/protocol.md` CLI interface v1.5 (`ListProfiles`: §3.1, §3.3, §4, §6); record FR-204 (GUI windows dropped at Stop); restore FR-310 (a GUI window never counts as open). Later the same day (FR-816): CLI interface v1.6 (`RecordCancel`); record FR-220 (`ppsave cancel`).

## Open questions
- [x] ~~**Source of the message texts**~~ → a generated JS copy of the `internal/extproto` table, checked by a Go test; the daemon's error body does not change (user decision 2026-12-18; FR-814).
- [x] ~~**Persistence of the recording notification**~~ → `urgent` (no extra permission needed; user decision 2026-12-18; FR-809).
- [x] ~~**Project location and tests**~~ → `../preppy-gui` (a fourth project of the monorepo); GJS unit tests run on the test VM with `gjs -m`, as the extension's `tools/unit-test.sh` (user decision 2026-12-18).
- [x] ~~**Icon**~~ → a simple symbolic icon for now; the user replaces the files when the design is ready (user decision 2026-12-18).
- [x] ~~**Changes to other specs** (protocol v1.5, record behaviour)~~ → approved by the user 2026-12-18; applied (see "Changes to other specs").
- [x] ~~Does clicking the restore result notification do anything?~~ → **No: the notification is informational only** (user decision 2026-12-18; FR-808).
