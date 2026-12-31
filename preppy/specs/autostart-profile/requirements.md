# Autostart Profile – Requirements

## Goal

At the start of a GNOME session the user is offered to restore one chosen profile, without opening a terminal. A notification names the profile and offers Load and Cancel; nothing is started without a click (Principle 6). The profile and whether the offer is made are set in the GUI. Main use: the same profile is restored after most boots (today the user runs `pprestore` by hand, profiles Goal).

## In scope

- Choosing one profile for autostart and turning autostart on or off, in the GUI only.
- The daemon keeps the setting in `~/.config/preppy/` and writes or removes an XDG autostart entry in `~/.config/autostart/`.
- At session start: waiting for the extension, then a notification with Load and Cancel.
- Load: a restore without further confirmation if the pre-check has no warnings; otherwise the GUI plan page, where Restore confirms.
- Clearing the setting when its profile is removed (GUI, `ppsave forget`) or found missing at session start.
- New daemon methods in CLI interface 1.9 (`docs/protocol.md` §3).
- `preppy profiles` marks the autostart profile.
- Changing the "Out of scope: automatic restore at login" lines of specs/restore, specs/profiles, specs/gui and specs/packaging.

## Out of scope

- Restoring without a click (countdown or silent restore; user decision 2026-12-31: Principle 6).
- More than one autostart profile, or a profile chosen by day, time or monitor set.
- Setting autostart from the CLI.
- Closing windows that are already open at session start (profiles Out of scope).
- Autostart for other users or a system-wide setting.
- Offering the restore again later in the same session (after Cancel or after the notification is gone).

## Requirements

- **FR-1101** Setting: the daemon must keep the autostart setting as (enabled, profile name) in `~/.config/preppy/`, written atomically, directory 0700, file 0600 (MUST). A missing or unreadable file means "off"; an unreadable file is reported as a warning to the GUI and is not overwritten until the user sets autostart again. The profile name is checked as in profiles FR-601.
- **FR-1102** Daemon interface: CLI interface 1.9 (`Version` = 9) must add a method that returns the setting and a method that sets it (MUST; `docs/protocol.md` §3, caller check §3.3; protocol change approved by the user 2026-12-31). Setting `enabled` true for a profile that does not exist → `RecordingMissing` (17), nothing is written. The GUI needs 1.9; with an older daemon it shows the message of gui FR-802.
- **FR-1103** Autostart entry: while the setting is on, the daemon must keep `~/.config/autostart/io.github.bakiatmaca.Preppy.Autostart.desktop`, which starts the GUI in autostart mode, with `TryExec=` for the GUI binary; when the setting is turned off or cleared it must remove that file (MUST). It must not touch any other file in that directory.
- **FR-1104** Removed profile: when the autostart profile is removed by `ProfileDelete` (GUI) or by `ppsave forget`, the setting must be cleared and the autostart entry removed in the same command (MUST; user decision 2026-12-31). Removing another profile must not change the setting.
- **FR-1105** Session start: in autostart mode the GUI must open no window (MUST). If the setting is off, it exits without a notification. If the profile file does not exist, the setting is cleared (FR-1104), a notification says "Autostart turned off: profile `<name>` not found", and nothing is started. If the profile file exists but cannot be read as a recording, a notification names the error, the setting is kept and nothing is started (user decision 2026-12-31).
- **FR-1106** Waiting for the extension: before the notification, the extension must be waited for for up to 30 s (MUST). If it is still not active, a notification names the problem (the message of `docs/protocol.md` §5.2) and offers no Load; nothing is started.
- **FR-1107** Notification: there must be one notification with the profile name, the number of windows (profiles FR-606) and the actions Load and Cancel (MUST). Nothing is started before Load. Cancel or dismissing the notification starts nothing and does not change the setting (user decision 2026-12-31). The notification must be withdrawn after 3 minutes, and when the setting is changed in the same session (user decision 2026-12-31). After that, Load is no longer possible and nothing is started.
- **FR-1108** Load: when Load is clicked, the plan must be made at that moment (restore FR-304) (MUST). If the plan has no warning and no "will be skipped" window, it is run on the same connection without another question; the result is a notification (opened / not opened / skipped counts). Otherwise the GUI plan page opens with that plan and only its Restore button runs it (K24). Windows that are already open (restore FR-310) are not warnings (user decision 2026-12-31). The Load action of the notification is an exported application action (gui security audit G-06): it must carry a random one-time token of at least 128 bits made for that notification, and it must start nothing without that token, after the notification was withdrawn, or a second time (user decision 2026-12-31; an exception to G-06).
- **FR-1109** GUI setting: the GUI must offer a profile choice and an on/off switch (MUST). The current setting is shown with the profiles. Removing the profile in the GUI shows that autostart will be turned off.
- **FR-1110** Listing: `preppy profiles` must mark the autostart profile while the setting is on (MUST). It reads the setting file without the daemon (profiles FR-606); an unreadable setting file adds no mark and does not stop the list.
- **FR-1111** Spec changes: the "automatic restore at login" lines in specs/restore, specs/profiles, specs/gui and specs/packaging must point to this spec (MUST; user decision 2026-12-31).
- **FR-1112** Leftover entry: every time the daemon starts, if the setting is on and the GUI binary does not exist, it must clear the setting and remove the autostart entry (MUST; user decision 2026-12-31).
- **FR-1113** Recording open: while a recording is open, `RestorePlan` and `RestorePlanProfile` must return `RecordingActive` (13) and start nothing, for every caller: Load, the GUI and `pprestore` (MUST; user decision 2026-12-31; changes specs/restore: the windows a restore opens would otherwise be recorded as new). After Load a notification gives the reason; the recording and the setting are unchanged.

## Acceptance criteria

- **AC-1101** (FR-1101) Given: no setting file. When: the GUI reads the setting. Then: off. Given: a setting file with invalid JSON. When: the GUI reads the setting. Then: off + a warning; the file is unchanged. When: autostart is set for `coding-work`. Then: the file is written with mode 0600 in a 0700 directory.
- **AC-1102** (FR-1102) Given: `coding-work` exists, `writing` does not. When: the set method with (true, `coding-work`). Then: the get method returns it. When: (true, `writing`). Then: `RecordingMissing`, the file is unchanged. When: (true, `Coding Work`). Then: `ProfileInvalid`. When: introspection. Then: `Version` 9, both methods listed; a Flatpak-sandboxed caller gets `AccessDenied`.
- **AC-1103** (FR-1103) Given: another file in `~/.config/autostart/`. When: autostart is turned on, then off. Then: the Preppy entry is created with `TryExec=`, then removed; the other file is byte for byte unchanged.
- **AC-1104** (FR-1104) Given: autostart on for `coding-work`. When: `ppsave forget coding-work`. Then: the setting is off and the entry is removed; a following `ppsave stop coding-work` does not turn it on again. The same with `ProfileDelete` from the GUI. When: `ppsave forget writing` (another profile). Then: the setting is unchanged.
- **AC-1105** (FR-1105) Given: autostart on for `coding-work`, the file removed by hand. When: log in. Then: the notification "Autostart turned off: profile `coding-work` not found", no window opens, the setting is off and the entry is removed. Given: the file is corrupt. When: log in. Then: an error notification, the setting is unchanged, nothing is started.
- **AC-1106** (FR-1106) Given: the extension is disabled. When: log in. Then: after at most 30 s a notification with the `ExtensionMissing` message and no Load action; nothing is started.
- **AC-1107** (FR-1107) Given: autostart on, profile with 3 windows. When: log in. Then: one notification "coding-work · 3 windows" with Load and Cancel; nothing has started. When: Cancel (and again: dismiss). Then: nothing starts, the setting is unchanged; the next login shows the notification again.
- **AC-1108** (FR-1108) Given: the plan has no warnings. When: Load. Then: the applications open without another question and a result notification follows. Given: a recorded monitor is missing. When: Load. Then: the GUI plan page opens with the warning; nothing starts until Restore. Given: one recorded application is already open. When: Load. Then: no plan page; it is skipped as already open.
- **AC-1109** (FR-1109) Given: profiles `default`, `coding-work`. When: choosing `coding-work` and switching on in the GUI. Then: the setting is (true, `coding-work`) and the GUI shows it after a restart. When: deleting `coding-work` in the GUI. Then: the confirmation says that autostart will be turned off.
- **AC-1110** (FR-1110) Given: autostart on for `coding-work`. When: `preppy profiles`. Then: `coding-work` is marked, the others are not. Given: an unreadable setting file. When: `preppy profiles`. Then: no mark, exit code 0.
- **AC-1111** (FR-1111) When: the four specs are read. Then: each points to `specs/autostart-profile` instead of saying the feature is out of scope.
- **AC-1107b** (FR-1107) Given: the notification is shown. When: 3 minutes pass without a click. Then: the notification is gone and nothing has started. When: the setting is changed in the GUI while the notification is shown. Then: the notification is gone at once.
- **AC-1112** (FR-1112) Given: autostart on, the GUI binary removed. When: the daemon starts (any CLI call). Then: the setting is off and the entry is removed.
- **AC-1113** (FR-1113) Given: the notification is shown and a recording was started in the GUI. When: Load. Then: nothing starts; a notification gives the `RecordingActive` reason; the recording is still open and the setting is unchanged. When: `pprestore` while the recording is open. Then: exit code 13, nothing starts.
- **AC-1108b** (FR-1108) Given: the notification is shown. When: another process activates the Load action without the token, with a wrong token, or with the right token after the notification was withdrawn or after a first Load. Then: nothing starts.

## Open questions

- Method names and the setting file name of FR-1101, FR-1102: settled in `docs/protocol.md` §3 (tasks T-1101).

Decided 2026-12-31 (user): FR-1112 runs at every daemon start; FR-1113 is enforced by the daemon for every restore; Load uses a one-time token (FR-1108, G-06).
