# Spike 05 · Protocol checks: the sender's pid, `/proc/<pid>/exe`, the `frame_rect` unit

Related:
- `preppy/specs/protocol/requirements.md`: FR-101, FR-102, FR-103, FR-105, FR-109, FR-113 and the "To verify" section;
- `docs/design.md` → K11, A · Infrastructure.

Earlier spikes: 03b (fields), 04 (shell instance).

Date: 2026-12-14. Times are VM time. The user took a VM snapshot before Stage 1.

## Question

1. Can the extension, from **inside** gnome-shell, get the pid of the sender of a D-Bus method call and read `/proc/<pid>/exe`? Desired method: Gio async, the example in `notificationDaemon.js` L149-L163. Sub-questions:
   - What does the ` (deleted)` suffix seen after a package update look like?
   - Can the shell read the `PREPPY_DEV_DAEMON` variable from its own environment?
   - Can the shell read its own `(pid, starttime)`?
   - Can the extension publish an interface without owning a bus name?
   - Which error name does the daemon see when the extension is absent?
2. In which unit does `get_frame_rect()` return? Method: in the main session, at scale 1.0 and 1.25, a maximized window is compared with the logical monitor from `DisplayConfig.GetCurrentState`.

## Result (summary)

| Question | Result | Evidence |
|---|---|---|
| Sender pid (from inside the shell, async) | **Verified** | Raw output N4, N7, N8 |
| Reading `/proc/<pid>/exe` | **Verified** | Raw output N4, N7, N8 |
| ` (deleted)` suffix | **Verified.** For a caller that deleted its file, `caller_exe_raw` = `…/preppyd-del (deleted)`. After trimming, `…/preppyd-del` remains | Raw output N8 |
| Environment variable | **Verified.** `GLib.getenv('PREPPY_DEV_DAEMON')` read the value from the shell process's environment. The variable was given only to the nested shell | Raw output N7 |
| Shell `(pid, starttime)` | **Verified.** The pid 64052 that the extension read from `/proc/self/stat` is the same as these values: `$!`, `GetConnectionUnixProcessID(org.gnome.Shell)`. Starttime 1452566, the same as field 22 of `/proc/64052/stat` | Raw output N4, N9 |
| Same connection | **Verified.** The extension's `Gio.DBus.session.get_unique_name()` value is the same as the owner of `org.gnome.Shell` (`:1.1`; `:1.15` in the main session) | N4; source: `src/main.c` L86-L131 |
| Name ownership | **None.** The `ListNames` outputs taken before and after enabling are the same (diff rc=0) | Raw output N2 |
| Error name when the extension is absent | The daemon sees `org.freedesktop.DBus.Error.UnknownMethod` in both cases. With no object the message is "Object does not exist at path …", with the object present but no interface "No such interface … on object at path /org/gnome/Shell". `UnknownObject` or `UnknownInterface` **did not come** | Raw output N1, N11 |
| `AccessDenied` at the client | The call `invocation.return_dbus_error('org.freedesktop.DBus.Error.AccessDenied', …)` appears at the client with the same name | Raw output N6 |
| Reading `Version` | The getter receives no call info (invocation) and no sender. So the sender cannot be verified on a property read; consistent with the exemption in FR-103. `gdbus introspect` also calls the getter (`GetAll`) | Log lines 20 and 22; source: gjs 1.90.2 `modules/core/overrides/Gio.js` L421-L430 |
| **`frame_rect` unit** | **Logical pixels, verified.** In the 1920×1080 physical mode at scale 1.25, the logical monitor is `(0,0,1536,864)` and the `frame_rect` of the maximized window is `(0,32,1536,832)`. At scale 1.0 for the same mode, the values are `(0,0,1920,1080)` and `(0,32,1920,1048)` | `raw/main-scale-B.txt`, `raw/main-scale-C.txt` |
| `frame_rect` origin (global / relative to the monitor) | **Not verified.** There was a single monitor, and it was at (0,0) | — |

Extra observation: in a maximized window `buffer_rect` = `frame_rect`. In the non-maximized window in the nested session, `buffer_rect` is 25 px larger in each direction. This difference is probably the client-side shadow (CSD); not examined in the source. The contract should use only `frame_rect`.

## Sources

The upstream tags of gnome-shell 51.1, mutter 51.2 and gjs 1.90.2; the local copy downloaded in 03a. Fedora patches were not examined.

1. **The shell's session connection and name:** `src/main.c` L86-L131 `shell_dbus_init()`. `g_bus_get_sync (G_BUS_TYPE_SESSION)` gives the shared connection. The name is requested with `shell_dbus_acquire_name (…, SHELL_DBUS_SERVICE …)` (`"org.gnome.Shell"` at L35). On the JS side `Gio.DBus.session` is the same shared connection: `js/ui/shellDBus.js` L26 `export(Gio.DBus.session, '/org/gnome/Shell')`. In this spike the extension's unique name came out the same as the name owner.
2. **Promise-returning `call`:** `js/ui/environment.js` L29, `Gio._promisify(Gio.DBusConnection.prototype, 'call')`. Thanks to this, `await Gio.DBus.session.call(…)` works in the extension.
3. **Example of getting the pid:** `js/dbusServices/notifications/notificationDaemon.js` L149-L163, `GetConnectionUnixProcessID`.
4. **`checkInvocation`:** `js/misc/util.js` L344-L413. It does not use the pid, it compares names (see the "To verify" section in the spec).
5. **GJS export:** gjs 1.90.2 `modules/core/overrides/Gio.js`:
   - L392-L418: for a method, `${name}Async(params, invocation)` is looked up first; if absent, `UnknownMethod` is returned;
   - L421-L430: `_handlePropertyGet(info, impl, propertyName)` receives only the property name;
   - L437-L455: `wrapJSObject`.
6. **Getters that can return null** (for the "absent" values in protocol.md):
   - `meta_window_get_pid` can return 0: mutter `src/core/window.c` L7228-L7236, `client_pid`;
   - `meta_window_get_monitor` can return -1: `window.c` L4119-L4125, when `window->monitor` is null;
   - `shell_window_tracker_get_window_app` can return NULL: gnome-shell `src/shell-window-tracker.c` L702-L712, if there is no entry in the hash table. The documentation has no `nullable` note;
   - the order of `MetaWindowType` is in `src/meta/window.h` L47-L67, `MetaWindowClientType` in `window.h` L74-L78, `MetaMaximizeFlags` in `src/meta/meta-enums.h` L357-L360.

## Program

- `preppy-probe@local/`: a probe extension, not product code. It does **not verify** the caller, it only reports.
  - Interface `org.gnome.Shell.Extensions.PreppyProbe1`, path `/org/gnome/Shell/Extensions/PreppyProbe`, on `Gio.DBus.session`.
  - `WhoAmI()` → `a{sv}`.
  - `Rects()` → window and monitor geometry. Does not read titles.
  - `Deny()` → always `AccessDenied`.
  - `Version` (`u`): writes a log line on every read.
- `caller.js`: run with a copy of `gjs-console`, so that `/proc/self/exe` points to the copy. With `--unlink-self` it deletes its own file before the call.
- `run-nested.sh`: Stage 1. Isolation the same as `preppy-shell-extension/tools/nested-test.sh`:
  - `dbus-run-session`, `GSETTINGS_BACKEND=memory`;
  - a separate `XDG_DATA_HOME` and a separate `XDG_RUNTIME_DIR` (`~/spikes/05-protocol-checks/nested/runtime`, 0700);
  - `--no-x11`;
  - at the end the FUSE mounts are detached and the directory is deleted; leftover processes and the main session state are compared.

  `PREPPY_DEV_DAEMON` is given only to the environment of the nested `gnome-shell` process.

## Commands run

```bash
# Stage 1 (local)
./run-nested.sh                       # stamp 174158
# Stage 2 (main session, with the user's approval)
tar -cf - preppy-probe@local | ssh preppy-vm '… tar -C ~/.local/share/gnome-shell/extensions -xf -'
#   user: logged out and back in
ssh preppy-vm 'gnome-extensions enable preppy-probe@local'
#   user: maximized Text Editor                         → reading A (1799x926, 1.0)
#   user: 1920×1080, 100%                               → reading B
#   user: 125%                                          → reading C
ssh preppy-vm 'bash -s <label>' < read.sh   # Rects + GetCurrentState (logical monitors, current mode, layout-mode)
ssh preppy-vm 'gnome-extensions disable …; gsettings set … ; rm -rf …/preppy-probe@local; rmdir …/extensions'
```

## Raw output

### Stage 1 · nested shell (`raw/nested-174158.steps.log`, `raw/nested-174158.shell.log`)

```
N1 (before enabling)
$ gdbus call … --object-path /org/gnome/Shell/Extensions/PreppyProbe --method …PreppyProbe1.WhoAmI
Error: GDBus.Error:org.freedesktop.DBus.Error.UnknownMethod: Object does not exist at path “/org/gnome/Shell/Extensions/PreppyProbe”
$ gdbus call … --object-path /org/gnome/Shell --method …PreppyProbe1.WhoAmI
Error: GDBus.Error:org.freedesktop.DBus.Error.UnknownMethod: No such interface “org.gnome.Shell.Extensions.PreppyProbe1” on object at path /org/gnome/Shell
N2  ListNames diff (before -> after enable): diff rc=0
N3  interface org.gnome.Shell.Extensions.PreppyProbe1 { methods: WhoAmI(out a{sv} info); Rects(…); Deny(); signals: properties: readonly u Version = 1; }
    (GDBus's standard org.freedesktop.DBus.Properties interface and the PropertiesChanged signal also appear on the same node)
N4  WhoAmI from gdbus
({'sender': <':1.38'>, 'shell_pid': <uint32 64052>, 'shell_starttime': <'1452566'>, 'shell_unique_name': <':1.1'>,
  'org_gnome_shell_owner': <':1.1'>, 'dev_daemon_env': <'/home/preppy-onw/spikes/05-protocol-checks/nested/bin/preppyd-dev'>,
  'caller_pid': <uint32 64773>, 'caller_exe_raw': <'/usr/bin/gdbus'>, 'caller_exe': <'/usr/bin/gdbus'>, 'caller_starttime': <'1452850'>},)
N5  Properties.Get Version → (<uint32 1>,)     log: "[Preppy Probe] Version read (getter has no invocation)"
N6  Deny → Error: GDBus.Error:org.freedesktop.DBus.Error.AccessDenied: Deny is always denied
N7  caller …/nested/bin/preppyd-dev → caller_pid 64809, caller_exe_raw = caller_exe = …/nested/bin/preppyd-dev
N8  caller …/nested/bin/preppyd-del --unlink-self
    → caller_exe_raw "…/nested/bin/preppyd-del (deleted)", caller_exe "…/nested/bin/preppyd-del"
N9  GetConnectionUnixProcessID org.gnome.Shell → (uint32 64052,)
    shell pid from $!: 64052; /proc/64052/stat starttime: 1452566
N10 Rects (1280x800, scale 1.0, not maximized)
    frame_rect (290, 156, 700, 520), buffer_rect (265, 131, 750, 570), work_area (0, 32, 1280, 768); monitor geometry (0,0,1280,800) scale 1.0
N11 disable → WhoAmI: …UnknownMethod: Object does not exist at path “/org/gnome/Shell/Extensions/PreppyProbe”
```

No `JS ERROR` in the shell log (0 lines). The nested Text Editor could not activate `org.a11y.Bus` ("Permission denied"); this did not affect the spike.

End of script: `OK: no leftovers`, `OK: main session unchanged` (`enabled-extensions`, `disabled-extensions`, `xdg-document-portal=active`), `nested rc=0`.

### Stage 2 · main session

Installation (`raw/main-install.txt`): before, `enabled=['background-logo@fedorahosted.org']`, `disabled=@as []`, no `~/.local/share/gnome-shell/extensions`. After the session was reopened, gnome-shell pid 67213, the extension `INITIALIZED` → `ACTIVE`.

| Reading | Mode (physical) | Scale | `GetCurrentState` logical monitor | `display.get_monitor_geometry(0)` | `frame_rect` of the maximized window | `work_area` |
|---|---|---|---|---|---|---|
| A (`main-scale-A.txt`) | 1799×926@75 | 1.0 | `(0, 0, 1.0, …, primary)` | (0, 0, 1799, 926) | (0, 32, 1799, 894) | (0, 32, 1799, 894) |
| B (`main-scale-B.txt`) | 1920×1080@60 | 1.0 | `(0, 0, 1.0, …, primary)` | (0, 0, 1920, 1080) | (0, 32, 1920, 1048) | (0, 32, 1920, 1048) |
| C (`main-scale-C.txt`) | 1920×1080@60 | **1.25** | `(0, 0, 1.25, …, primary)` | **(0, 0, 1536, 864)** | **(0, 32, 1536, 832)** | (0, 32, 1536, 832) |

`layout-mode` is `1` in all three readings, i.e. logical layout. The 1799×926 mode supported only the `[1.0]` scale. So before the 1.25 scale the user chose the 1920×1080 mode.

## Comparison: the `frame_rect` unit

- In C the physical width is 1920 and 1920 / 1.25 = 1536. The logical monitor, `get_monitor_geometry` and the `frame_rect` width have the same value: 1536.
- Height: 1080 / 1.25 = 864. The window height is 864 − 32 (panel) = 832. The panel height is 32 regardless of the scale: 32 in B and 32 in C. This also shows that the panel is measured in logical units.
- If `frame_rect` were in physical pixels, the width in C would be 1920. **Result: `get_frame_rect()` returns logical pixels. Mutter's layout here is logical (`layout-mode` 1).**

`layout-mode` 2 (physical) could not be selected on this VM and was not tried.

## Not verified

- **The origin** (global, or relative to the monitor): in the main session the single monitor was at (0,0). In the nested session two `--virtual-monitor` can be set up (03b), but there is no input to move the window to the second monitor (K11 limit). Suggested method: in the nested shell a test helper moves the window to the second monitor with `move_frame` and checks whether `frame_rect.x ≥ 1280`.
- **`layout-mode` 2 (physical layout):** cannot be selected on the VM. In this mode the unit is expected to be physical pixels, but this was **not verified**.
- **Failing to get the pid or to read `/proc/<pid>/exe`** (AC-102c): a process exiting during the call was not tried. In the probe this path falls into the `error` field via `catch`, but it did not happen.
- **`get_monitor_geometry` with several monitors:** not tried.
- **The cause of the 25 px difference between `buffer_rect` and `frame_rect`** (CSD shadow): not examined.
- **Shell restart in the main session:** not tried.

## Changes left on the VM

- `~/spikes/05-protocol-checks/`: `src/` (probe and `caller.js`), `raw/` (logs and `main-*.txt`). `nested/` was deleted by the script, and the two `gjs-console` copies were deleted with it.
- **Main session:**
  - The probe was installed and the user logged out and back in once (20:43).
  - Cleanup (`raw/main-cleanup.txt`): `disable` → `INACTIVE`. gsettings were restored to their old values: `enabled=['background-logo@fedorahosted.org']`, `disabled=@as []`. `~/.local/share/gnome-shell/extensions/preppy-probe@local` was deleted. The parent directory `extensions` did not exist before, so it was deleted too. The interface no longer exists (`UnknownMethod`). `xdg-document-portal` `active`.
  - The running shell keeps the extension in memory until the next login (same as 03b).
- **Display:** the user changed the resolution to 1920×1080 and the scale first to 100%, then to 125%. The user will restore the initial state (around 1799×926, 100%). The change may have been written to `~/.config/monitors.xml`; **not checked**.
- The Text Editor window stayed open in the main session (the user's).
- `~/.cache` (nested session; mesa, ibus etc.): not deleted.
- No sudo, package installation or unsafe mode was used.

## Suggestion for design.md (design.md was not changed)

1. **Could be added to A · Infrastructure:** "`frame_rect` is in logical pixels (Spike 05: 1920×1080@1.25 → a maximized window 1536 wide, `layout-mode` 1). The extension gives the value without conversion; the conversion is done in the daemon with DisplayConfig. The origin (global / relative to the monitor) was not verified."
2. **New items for "To verify on the VM":** the `frame_rect` origin (two monitors); `layout-mode` 2 behaviour.
3. **Note for K11:** the probe pattern (a caller running with its own copy of `gjs-console`) can be used to test caller verification in the nested shell. The same method is recommended for the product tests (AC-102b/d/e/f).
