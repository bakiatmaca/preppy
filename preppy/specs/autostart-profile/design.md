# Autostart Profile – Design

> Sources: `specs/autostart-profile/requirements.md` (binding), `docs/protocol.md` §3, §4, §5.2, `specs/gui/requirements.md`,
> `specs/profiles/requirements.md` (FR-601, FR-606, FR-607), `specs/profile-edit` (`ProfileDelete`), `../preppy-gui/SECURITY_AUDIT_GUI.md` (G-06).
> Repositories: **P** = `preppy` (Go), **G** = `../preppy-gui` (GJS). The extension is not affected.
> Status: implemented (2026-12-31).

## Overview

```mermaid
sequenceDiagram
  participant AS as gnome-session autostart
  participant G as preppy-gui --autostart
  participant D as preppyd
  participant S as GNOME Shell
  AS->>G: start (TryExec=preppy-gui)
  G->>D: Version ≥ 9, AutostartGet
  D-->>G: profile (or cleared / off)
  G->>D: ListProfiles (window count, unreadable?)
  G->>S: GetExtensionInfo, every 1 s, at most 30 s
  G->>S: notification "Restore coding-work?" [Load(token)] [Cancel]
  Note over G: 3 min timer
  S->>G: app.autostart-load(token)
  G->>D: AutostartGet (still the same profile?)
  G->>D: RestorePlanProfile
  alt no warnings, no skip
    G->>D: RestoreRun (same connection)
    G->>S: result notification
  else
    G->>G: main window, plan page of that plan
  end
```

The daemon owns the setting and every file it writes (FR-1101…FR-1104, FR-1112, FR-1113). The GUI owns the session-start flow, the notification and the token (FR-1105…FR-1109). The CLI only clears the setting in `ppsave forget` and marks the profile in `preppy profiles` (FR-1104, FR-1110).

## Decisions

### D-1 · Setting file (FR-1101)

- `$XDG_CONFIG_HOME/preppy/autostart.json` (default `~/.config/preppy/`): `{"version": 1, "profile": "coding-work"}`.
- **On = the file exists and holds a valid profile name; off = no file.** Turning autostart off removes the file, so "off" remembers no profile. This keeps one state for "cleared" (FR-1104, FR-1105, FR-1112) and "off", and avoids an `enabled: false` entry that names a deleted profile.
- Written with `record.Write` (atomic rename; directory 0700, file 0600), as the recordings. Read with a size limit (4 KiB).
- Unreadable (invalid JSON, unknown `version`, invalid name, not a regular file): treated as off, reported as a warning, never removed or rewritten except by `AutostartSet` (FR-1101). The `~/.config/preppy/` directory is also the old place of the default recording (record FR-213); nothing removes the directory, only files by name (`internal/daemon/recorder.go:236`, `internal/record/store.go:74`).

### D-2 · Autostart entry (FR-1103)

`$XDG_CONFIG_HOME/autostart/io.github.bakiatmaca.Preppy.Autostart.desktop`, written atomically like `record.Write` but **without `restrictDir`**: `~/.config/autostart/` belongs to the user and other programs, so its mode is never changed; it is created with 0700 only if missing. The entry has mode 0600, its temporary file is `.preppy-autostart-*.tmp` (not `*.desktop`, so gnome-session never reads a half-written file). `internal/record/store.go` gets a variant of `write` with a "keep the directory mode" option and a temporary-file pattern; `record.Write` itself does not change.

```ini
[Desktop Entry]
Type=Application
Name=Preppy autostart
Comment=Offers to restore a Preppy profile
Exec=preppy-gui --autostart
TryExec=preppy-gui
NoDisplay=true
X-GNOME-Autostart-enabled=true
```

- The profile name is not in the entry: the GUI reads the setting, so the entry never has to be rewritten when the profile changes.
- The daemon removes only this file name; other files in the directory are not read or changed (AC-1103).
- The entry is (re)written whenever the setting is set, so a missing entry is repaired by setting autostart again.

### D-3 · Go package `internal/autostart` (P, new)

Pure file functions with `getenv` and `lookPath` passed in, used by the daemon and the CLI:

| Function | Use |
|---|---|
| `Paths(getenv) (setting, entry string, err error)` | the two file paths |
| `Load(getenv) (profile, warn string, err error)` | `""` = off; `warn` for an unreadable file; `err` only when no path can be found |
| `Set(getenv, profile) error` | writes the file, then the entry |
| `Clear(getenv) error` | removes the entry, then the file |
| `ClearFor(getenv, profile) (cleared bool, err error)` | `Clear` only if the setting names `profile` (FR-1104) |
| `Exists(getenv, profile) (bool, error)` | the profile has a file (for `default` also the old place); a file that cannot be checked counts as existing |
| `CheckProfile(getenv) (cleared string, err error)` | FR-1105: on and `Exists` false → `Clear`, returns the name (`AutostartGet` `cleared`) |
| `CheckGUI(getenv, lookPath) (cleared bool, err error)` | FR-1112: on and `lookPath("preppy-gui")` fails → `Clear` |

Order: `Set` writes the file first, `Clear` removes the entry first. A failure halfway leaves either a setting without an entry (no offer at login; repaired by the next set) or nothing; never an entry without a setting that names a profile.

### D-4 · CLI interface 1.9 (FR-1102, protocol change approved 2026-12-31)

```xml
<!-- Autostart (specs/autostart-profile, v1.9).
     profile: "" = off. cleared: the profile whose setting was cleared by this
     call because its file is missing (FR-1105), else "". -->
<method name="AutostartGet">
  <arg name="profile" type="s" direction="out"/>
  <arg name="cleared" type="s" direction="out"/>
  <arg name="warnings" type="as" direction="out"/>
</method>
<!-- profile: "" turns autostart off. -->
<method name="AutostartSet">
  <arg name="profile" type="s" direction="in"/>
</method>
```

- Both check the caller (§3.3) and hold the profile-file lock (`Files`), like `ProfileDelete`. While a restore or a plan runs, `AutostartSet` returns `RestoreActive` like the other writing methods (protocol §3.5); `AutostartGet` does not wait.
- `AutostartSet`: an invalid name → `ProfileInvalid` (21); no file for the profile → `RecordingMissing` (17); a write error → `org.freedesktop.DBus.Error.Failed`. Nothing is written in an error case.
- `AutostartGet` clears the setting when its profile file does not exist and returns the name in `cleared` (FR-1105). The check is in the daemon so that the GUI main window and the session-start flow see the same result and the clear happens under the lock.
- `Version` = 9. The GUI needs 1.9 (`MIN_VERSION` 9). The CLI needs 1.9 for nothing: `preppy profiles` reads the file (FR-1110), `ppsave forget` clears it without the daemon (D-6).
- `RecordingActive` (13) becomes a result of `RestorePlan` and `RestorePlanProfile` (D-7, §5.2).

### D-5 · FR-1112 at daemon start

`cmd/preppyd/main.go` calls `autostart.CheckGUI` once after the bus name is owned, before serving. `lookPath` is `exec.LookPath` with the daemon's `PATH` (from the systemd user manager); `TryExec=` in the session uses the session `PATH`. Both contain `/usr/bin` on Fedora; a GUI in another prefix is a known limit (T-1109 checks the VM). An error is logged and does not stop the daemon.

### D-6 · Removing the profile (FR-1104)

- `ppsave forget <name>` (CLI, no daemon) and `Restorer.DeleteProfile` (daemon) call `autostart.ClearFor` after `record.ForgetProfile` succeeded, also when there was no file to remove.
- `ppsave forget` prints an extra line "Autostart turned off" when it cleared the setting.
- The CLI writes without the daemon's lock. Both sides use atomic writes; the only race is a `ppsave forget` and a GUI `AutostartSet` of the same profile at the same moment, which a later `AutostartGet` resolves (the profile file is missing → cleared).

### D-7 · No restore while recording (FR-1113)

`RestorerDeps` gets `RecordingOpen func() bool` (the recorder's state). `Restorer.Plan` returns `RecordingActive` before it reads the profile. `RestoreRun` needs a plan, so it is covered. The CLI prints the existing message ("A recording is already open; run `ppsave stop` first") and exits with 13. specs/restore gets the matching line (T-1101).

### D-8 · GUI autostart mode (FR-1105…FR-1108)

- Option `--autostart` (`add_main_option`, handled in `handle_local_options`). If another instance is already running (`get_is_remote()` after `register()`), the process exits with 0 and nothing is forwarded: a GUI that is already open needs no offer.
- The first activation in autostart mode runs the flow instead of opening the main window; the application holds itself (`hold()`) while the offer is pending.
- Order: handshake (older daemon → notification with the gui FR-802 message) → `AutostartGet` (off → quit silently; `cleared` → notification "Autostart turned off: profile `<name>` not found") → `ListProfiles` (an `error` for the profile → notification with it, FR-1105) → waiting for the extension (D-9) → offer.
- **Offer:** notification id `autostart`, title "Restore profile `<name>`?", body "`<n>` window(s)", buttons Load (`app.autostart-load`, target: the token) and Cancel (`app.autostart-cancel`). A 180 s timer withdraws it (FR-1107). Dismissing cannot be seen by the application (GNotification has no such signal); it changes nothing, and the timer ends the offer.
- **Load:** the token must equal the pending one; it is cleared before anything else (one use). Then the notification is withdrawn, `AutostartGet` must still return the offered profile (otherwise nothing happens: the setting was changed, e.g. by `ppsave forget`), `RestorePlanProfile` is called. Error → notification with `messageFor` (e.g. `RecordingActive`). A plan is "clean" when `warnings` is empty and no entry has `action` = `skip`; `already_open` is clean (FR-1108). Clean → the existing `runRestore(profile, planId, launchCount)`. Not clean → the main window opens and shows this plan (`_showPlan` gets the plan instead of asking for a new one; same connection, so the `plan_id` stays valid).
- **Cancel:** the token is cleared, the notification withdrawn, the hold released.
- **Setting changed in the same process** (the main window opened while the offer is pending): `AutostartSet` from the GUI ends the offer at once (FR-1107).
- The decisions (clean plan, token check, the order of the start checks) are in a GTK-free module `src/autostart.js` for the unit tests (`tools/unit-test.sh`).

### D-9 · Waiting for the extension (FR-1106)

`_waitActive` of `src/mainWindow.js` moves to `src/extensionState.js` as a function without a window (poll `GetExtensionInfo` every second, at most 30 s; `ENABLE_WAIT_MS` stays for the main window). The autostart mode never asks to enable the extension: no window may open (FR-1105). Not active → notification with the §5.2 message (`ExtensionMissing`, or "enabled but not running now" for INACTIVE, K18); no Load.

### D-10 · The token and G-06 (FR-1108)

- 16 bytes from `/dev/urandom` (`Gio.File.read` + `read_bytes(16)`), hex. `GLib.uuid_string_random()` gives 122 random bits, less than the 128 of FR-1108.
- `app.autostart-load` takes a string parameter. It does nothing outside a pending offer or with another string. `app.autostart-cancel` is harmless at any time.
- The invariant comment at `add_action` in `src/main.js` changes: actions open windows or end an offer; the only action that can start a restore is `autostart-load`, and only with the token of the pending offer. `SECURITY_AUDIT_GUI.md` gets a note under G-06 (an audit record: wording to be approved by the user, T-1107).
- Not a boundary against unsandboxed code of the same user, which could read the notification (K19, L-2). It keeps sandboxed apps with session-bus access from starting a restore through the action.

### D-11 · GUI setting (FR-1109)

- Profile page: a group "At login" with an `Adw.SwitchRow` "Offer to restore a profile" and an `Adw.ComboRow` of the profile names (shown when on). Turning on uses the selected profile (`default` first, as listed); changing the profile while on calls `AutostartSet` again.
- The setting is read with `AutostartGet` on every `reload()`; a `cleared` result shows a toast "Autostart turned off: profile `<name>` not found"; a warning is shown under the group.
- The delete confirmation of the autostart profile adds "Autostart will be turned off." (FR-1109).

### D-12 · `preppy profiles` (FR-1110)

The autostart profile gets `  (autostart)` at the end of its line. `autostart.Load` is read once; a warning is not printed (the list must not change for an unreadable setting file) and adds no mark.

### D-13 · Documents

- `docs/protocol.md`: §3.1 (two methods, v1.9 comment), §3.3 (caller list), §4 (Version 9; the GUI needs 1.9), §5.2 (`RecordingActive` also for `RestorePlan`), §6 (FR table). Approved by the user 2026-12-31 (FR-1102).
- specs/restore (Out of scope line; the `RecordingActive` case), specs/profiles, specs/gui, specs/packaging: FR-1111.
- `docs/design.md`: not changed by the agent; the K25 suggestion was given to the user (2026-12-31).

## Risks

- **Notification at login:** the GUI may start before GNOME Shell shows notifications; `org.gtk.Notifications` is a Shell service, and Shell is running when the Applications autostart phase starts. Verified only in T-1110.
- **Action activation:** GNOME Shell calls the action on the running application; the GUI holds itself for the 3 minutes, so it is running (the recording notification works the same way).
- **`PATH` difference** (D-5).
