# preppy D-Bus protocol

> Version: extension interface **1.1**, CLI interface **1.9**. Status: extension 1.0, CLI 1.0 and CLI 1.1 (recording, `specs/record`), extension 1.1 (`PlaceWindow`) and CLI 1.2 (`RestorePlan`, `RestoreRun`; `specs/restore`), CLI 1.3 (`documents` in the plan record; `specs/open-documents`), CLI 1.4 (`RecordStopProfile`, `RestorePlanProfile`; `specs/profiles`) are implemented. CLI 1.5 (`ListProfiles`; `specs/gui`, added 2026-12-18 with the user's approval) is implemented and verified on the bus (gui T-804). CLI 1.6 (`RecordCancel`; record FR-220, gui FR-816; added 2026-12-18 with the user's approval) is implemented. CLI 1.7 (`ProfileRemoveWindow`, `RecordStopAppend`, `ProfileDelete`; `specs/profile-edit`, added 2026-12-21 with the user's approval) is implemented and verified on the bus (profile-edit T-906). CLI 1.8 (`ProfileReorder`; `specs/profile-reorder`, added 2026-12-25 with the user's approval) is implemented and verified on the bus (profile-reorder T-1005). CLI 1.9 (`AutostartGet`, `AutostartSet`, `RecordingActive` from `RestorePlan`; `specs/autostart-profile`, added 2026-12-31 with the user's approval) is implemented and verified on the bus (autostart-profile T-1105) and in a real session (autostart-profile T-1110).
> CLI result names (`io.github.bakiatmaca.Preppy1.Error.…`), exit codes and the gist of the messages were finalized with `specs/record` (FR-215). The full text of the messages is kept only in the `internal/extproto` table.
> Binding requirements: `specs/protocol/requirements.md` (FR-101…FR-113, L-1, L-2).
> This document is the contract. The user is asked before it is changed (AGENTS.md), because it affects the extension repository.
> Source of verification: `preppy-spikes/spikes/05-protocol-checks/RESULT.md` (Spike 05), for placement `preppy-spikes/spikes/06-placement/RESULT.md` (Spike 06). Earlier spikes: 03b, 04.
> Items marked **Not verified** were not observed on the VM.

## 1. Overview

| | Extension interface | CLI interface |
|---|---|---|
| Published by | GNOME Shell extension (GJS) | preppyd (Go, `github.com/godbus/dbus/v5`) |
| Called by | preppyd only | preppy CLI |
| Bus | session | session |
| Destination (bus name) | `org.gnome.Shell`. The extension owns no name | `io.github.bakiatmaca.Preppy` (owned by the daemon) |
| Object path | `/org/gnome/Shell/Extensions/Preppy` | `/io/github/bakiatmaca/Preppy` |
| Interface | `org.gnome.Shell.Extensions.Preppy1` | `io.github.bakiatmaca.Preppy1` |
| Minor version | `Version` (`u`) | `Version` (`u`) |
| Signals | none | none |
| Extension uuid | `preppy@bakiatmaca.github.io` (`preppy-shell-extension/metadata.json`). The daemon asks for the extension state with this uuid (§5.3) | — |

**Extension side:**
- The extension interface is published on gnome-shell's own session connection (`Gio.DBus.session`). This connection owns the name `org.gnome.Shell`: gnome-shell 51.1 `src/main.c` L86-L131.
- Spike 05 made two observations:
  - the extension's unique name was the same as the owner of `org.gnome.Shell`;
  - no new name appeared on the bus when the extension was enabled.

**Naming:**
- The `org.gnome.Shell.Extensions` prefix comes from EGO review practice (review/68533). It is not a written rule; see the "To verify" section of the spec.
- The CLI object path follows the "well-known name → path" convention of the gjs.guide D-Bus guide.

## 2. Extension interface: `org.gnome.Shell.Extensions.Preppy1`

### 2.1 Introspection XML

```xml
<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd">
<node>
  <!--
    org.gnome.Shell.Extensions.Preppy1
    Published by the Preppy GNOME Shell extension on gnome-shell's own session
    connection (destination org.gnome.Shell). No signals. GetWindows reads;
    PlaceWindow (v1.1) changes one window. v1.2 (Version 2) adds the
    gtk_window_object_path key to the GetWindows record.
    Callers other than preppyd get org.freedesktop.DBus.Error.AccessDenied on
    every method. The Version property is readable by anyone.
  -->
  <interface name="org.gnome.Shell.Extensions.Preppy1">
    <!--
      GetWindows:
      @shell: (pid, starttime) of the gnome-shell process that produced @windows.
              starttime is field 22 of /proc/<pid>/stat (clock ticks since boot).
      @windows: one a{sv} per window returned by global.display.list_all_windows(),
                unfiltered and in no particular order. Keys: see section 2.3.
    -->
    <method name="GetWindows">
      <arg name="shell" type="(ut)" direction="out"/>
      <arg name="windows" type="aa{sv}" direction="out"/>
    </method>
    <!--
      PlaceWindow (v1.1, Version 1): moves one window to the requested place and state.
      @shell: (pid, starttime) the caller got from GetWindows. If it is not this
              gnome-shell process, the call fails with ShellChanged.
      @id: the window's id from GetWindows (section 2.3).
      @placement: what to change; every key is optional, an absent key means
                  "leave as it is". Keys: see section 2.6.
      @not_applied: keys of @placement that were not applied (unknown key, or the
                    window does not allow it, e.g. can_maximize() is false).
      The reply comes after the window has been shown and the calls were made.
      Size and position changes are asynchronous (client acknowledgement): the
      caller checks the result with GetWindows.
    -->
    <method name="PlaceWindow">
      <arg name="shell" type="(ut)" direction="in"/>
      <arg name="id" type="s" direction="in"/>
      <arg name="placement" type="a{sv}" direction="in"/>
      <arg name="not_applied" type="as" direction="out"/>
    </method>
    <!-- Minor version of this interface. The major version is the "1" in the name. -->
    <property name="Version" type="u" access="read"/>
  </interface>
</node>
```

Full signature: `GetWindows() → ((ut) shell, aa{sv} windows)`, so the return type is `((ut)aa{sv})`.
`PlaceWindow((ut) shell, s id, a{sv} placement) → (as not_applied)`, so the input type is `((ut)sa{sv})` and the return type is `(as)`; keys in §2.6.

GDBus also publishes the standard `org.freedesktop.DBus.Properties` interface on the same node. That interface has a `PropertiesChanged` signal (Spike 05, N3). The extension **never emits** this signal: `Version` does not change during the life of a shell process. The "no signals" requirement of FR-107 applies to the `Preppy1` interface. This is also why AC-107a looks only at the introspection of the `Preppy1` interface.

### 2.2 Caller verification (FR-102)

Before handling `GetWindows` and `PlaceWindow`, the extension applies these steps in order:

1. `sender = invocation.get_sender()`.
2. `pid` = `org.freedesktop.DBus.GetConnectionUnixProcessID(sender)`. The call is made asynchronously: `await Gio.DBus.session.call(…)` (gnome-shell `js/ui/environment.js` L29 makes this call return a promise). Example pattern: `js/dbusServices/notifications/notificationDaemon.js` L149-L163.
3. `exe = GLib.file_read_link('/proc/<pid>/exe')`.
4. If `exe` ends with exactly ` (deleted)`, these 10 characters are trimmed **once**.
5. `exe` must be **byte for byte identical** to an entry of the allow list. The allow list:
   - `/usr/bin/preppyd`
   - `/usr/libexec/preppyd`
   - the value of `PREPPY_DEV_DAEMON` in the gnome-shell process environment, only if it is set and not empty **and the shell is headless** (`global.backend.is_headless()`: the nested test shell, K11). In a real session the variable is ignored and `enable()` logs that (security audit F-09, 2026-12-16). The value is read with `GLib.getenv`. No GSettings key or other setting is read.
6. Identity of the caller process (security audit F-01, F-02; extension `callerCheck.js` `identityProblem`):
   - `/proc/<pid>/ns/mnt` must be the same link target as `/proc/self/ns/mnt`. The exe path names the same file only in the same mount namespace; a bind mount in a private namespace (`unshare -rm`) or a container does not pass.
   - The state in `/proc/<pid>/stat` must not be `T` or `t` (stopped or traced): a process stopped right after `exec` of the daemon path while another process uses its connection does not pass.
   - For a fixed path (`/usr/bin/preppyd`, `/usr/libexec/preppyd`): `sender` must be the current owner of `io.github.bakiatmaca.Preppy` (`org.freedesktop.DBus.GetNameOwner`). preppyd takes the name before it calls the extension (§3.1). A process that connected first and `exec`'d preppyd later does not own the name while the real daemon runs. The `PREPPY_DEV_DAEMON` path is exempt from this one check (development tools and tests call without the name); the extension logs a warning at `enable()` when the variable is set.
7. If any step fails or the path is not in the list, the reply is `org.freedesktop.DBus.Error.AccessDenied` and no window data is returned. The error message may contain the exe path; it never contains window data. A denied caller is logged once per sender (at most 64 senders per `enable()`).
8. A call that was still in these steps when the extension was disabled (screen lock) ends with `org.freedesktop.DBus.Error.Failed` ("extension disabled") and reads or changes no window.

Spike 05 results:
- Steps 2, 3 and 4 worked inside gnome-shell 51.1, from an extension. Observed values: `caller_exe_raw = "…/preppyd-del (deleted)"` → after trimming `"…/preppyd-del"`.
- `PREPPY_DEV_DAEMON` was read from the shell environment.
- The name `AccessDenied` reached the client unchanged.

**Verified (T-035, §7.1):** the case where step 2 or 3 really fails, i.e. a process that exits during the call (AC-102c): `AccessDenied`, in the shell log `[Preppy] caller denied: pid of :1.N unavailable: …NameHasNoOwner…`, no JS exception, the shell kept running.

Reading `Version` is **exempt** from verification (FR-103). In GJS, `wrapJSObject` does not give the property getter the call information (invocation) (gjs 1.90.2 `modules/core/overrides/Gio.js` L421-L430). So the sender cannot be checked on a property read anyway.

Known limitations (spec L-1, L-2):
- verification relies on the pid, so there is a race condition with pid reuse; a pidfd (`GetConnectionCredentials` `ProcessFD`) would not help against step 6's "connect, then exec" case, because a pidfd follows the process across `execve()`;
- it is not a security boundary against unsandboxed processes of the same user (they can, for example, `ptrace` the real daemon). Step 6 makes the easy bypasses (exec after connect, mount namespace) fail; it does not make the check a boundary.

**Daemon side (security audit F-03).** gnome-shell owns `org.gnome.Shell` with `ALLOW_REPLACEMENT`, so another process of the user can take the name over. Before each call to the shell, preppyd resolves the owner (`GetNameOwner`), checks the owner's process like step 6 (exe `/usr/bin/gnome-shell`, also with ` (deleted)`; same mount namespace as preppyd; not stopped) and sends the call to the owner's **unique name**. A failed check is `org.freedesktop.DBus.Error.Failed` (→ `ExtensionFailed`). A verified unique name is kept for the life of the daemon (unique names are never reused). preppyd must therefore run in the session's mount namespace: hardening of `preppyd.service` that creates a private mount namespace (`ProtectSystem=`, `PrivateTmp=` …) breaks this check.

### 2.3 Window record: keys, types and "absent" values (FR-104, FR-112, FR-113)

Rules:
- Every `a{sv}` record contains **all mandatory keys** for the extension's `Version` (table below). The extension never omits a key (FR-112); if the value is null, the "absent" value is written.
- The variant type of each key is fixed.
- There are no keys outside the table. In particular there is no `title` and no `startup_id` (FR-104, FR-106).
- Override-redirect windows (menus, tooltips, popups: `win.is_override_redirect()`) are not returned (security audit F-05). Every other window of `list_all_windows()` is; `stacking_index` counts only the returned windows.

**Mandatory keys per version:**

| Extension `Version` (minor version) | Mandatory keys |
|---|---|
| `0` (v1.0) | `id`, `stable_sequence`, `pid`, `app_id`, `gtk_application_id`, `sandboxed_app_id`, `wm_class`, `window_type`, `transient_for`, `client_type`, `frame_rect`, `monitor`, `workspace`, `on_all_workspaces`, `maximize_flags`, `fullscreen`, `minimized`, `above`, `stacking_index`, `has_focus` (20 keys) |
| `2` (v1.2) | the keys of `0` + `gtk_window_object_path` (21 keys; added 2026-12-18 with the user's approval, record FR-218) |

- If minor version `N` adds a key, that key becomes mandatory for extensions with `Version ≥ N`. It is written as a new row of this table. The keys of earlier rows stay mandatory in every later version (removing a key is an incompatible change; §4).
- The daemon picks the mandatory list by the `Version` it read in the same Start/Stop step. If `Version` is higher than the highest minor version the daemon knows, the daemon uses the highest row it knows.

**How the daemon handles keys and values:**
- **Missing mandatory key** or a variant type other than the table's → **error.** The daemon rejects the whole `GetWindows` reply (it uses no partial data), the result is `ExtensionFailed` (§5.2), and the message names the missing or mistyped key and the record's `id` (if any). The daemon does not crash.
- **Unknown key** → **ignored.** Not an error, no need to log it. This lets a minor version add new keys (§4).
- **Unknown enum value** → the field is treated as **"unknown"**; the record and the reply stay valid, the daemon does not crash. The enum-like fields and what "unknown" means for them:
  - `window_type`: a string outside the table → "unknown"; counted as not NORMAL for the K10 filter.
  - `client_type`: a string other than `"WAYLAND"` and `"X11"` → "unknown"; no client-type-specific behaviour is applied.
  - `maximize_flags`: bits other than `1` and `2` → the unknown bits are ignored, the known bits are used.
  - The `GetExtensionInfo` `state` value, read from outside the extension, is the **exception** to this rule: an unknown `state` is an error (`ExtensionFailed`, raw value in the message), because no action can be suggested to the user (§5.3).

| Key | Type | Source (GJS, mutter 51.2 / gnome-shell 51.1) | Value | "Absent" value |
|---|---|---|---|---|
| `id` | `s` | `String(win.get_id())` | Decimal form of the uint64. Unique within the shell process (Spike 04) | Cannot be absent: the getter always returns a value. An empty string is never sent |
| `stable_sequence` | `u` | `win.get_stable_sequence()` | Monotonic counter starting at 1 (Spike 04) | Cannot be absent. `0` is never valid |
| `pid` | `u` | `win.get_pid()` | Client process | `0`: mutter returns 0 when it does not know the client pid (`window.c` L7228-L7236) |
| `app_id` | `s` | `Shell.WindowTracker.get_default().get_window_app(win)?.get_id()` | `.desktop` id. A value prefixed with `window:<N>` is temporary | `""`: with no tracker entry the app is NULL (`shell-window-tracker.c` L702-L712) |
| `gtk_application_id` | `s` | `win.get_gtk_application_id()` | | `""` (null on a Nautilus dialog; Spike 03b) |
| `gtk_window_object_path` (v1.2) | `s` | `win.get_gtk_window_object_path()` | D-Bus object path of the GTK application window, e.g. `/org/gnome/Nautilus/window/1`. The same string as the key of Nautilus' `OpenWindowsWithLocations` (Spike 07, Nautilus 51.2, Wayland). Used only to match Nautilus windows to their locations (record FR-218); not written to the recording | `""`: not a `GtkApplicationWindow`, or the client did not send it |
| `sandboxed_app_id` | `s` | `win.get_sandboxed_app_id()` | | `""` |
| `wm_class` | `s` | `win.get_wm_class()` | For diagnosis, and, for a window whose process runs in a toolbox container, together with the container name to match the restored window (specs/toolbox-apps FR-707; changed 2026-12-18 with the user's approval). Never the identity alone | `""` |
| `window_type` | `s` | `win.get_window_type()` → `MetaWindowType` name without the `META_WINDOW_` prefix | `"NORMAL"`, `"DESKTOP"`, `"DOCK"`, `"DIALOG"`, `"MODAL_DIALOG"`, `"TOOLBAR"`, `"MENU"`, `"UTILITY"`, `"SPLASHSCREEN"`, `"DROPDOWN_MENU"`, `"POPUP_MENU"`, `"TOOLTIP"`, `"NOTIFICATION"`, `"COMBO"`, `"DND"`, `"OVERRIDE_OTHER"` (`window.h` L47-L67) | Cannot be absent. The daemon counts an unknown value as not NORMAL |
| `transient_for` | `s` | `win.get_transient_for()?.get_id()` | `id` of the parent window | `""`: no valid `id` is empty |
| `client_type` | `s` | `win.get_client_type()` | `"WAYLAND"` or `"X11"` (`window.h` L74-L78) | Cannot be absent |
| `frame_rect` | `(iiii)` | `win.get_frame_rect()`, **unconverted** (FR-113) | x, y, width, height; **logical pixels** (Spike 05). Origin: the **global** coordinate space spanning all monitors (Spike 06; see §2.4) | Cannot be absent. On Wayland it can be `w = 0` or `h = 0` before the first buffer arrives (Spike 03b). The daemon reads `w ≤ 0` or `h ≤ 0` as "size unknown"; the record is not rejected |
| `monitor` | `(ssss)` | `win.main_monitor` is a `Meta.LogicalMonitor` (mutter `window.c` L709-L712); the **first** `Meta.Monitor` of its `get_monitors()` list (`meta-logical-monitor.h` L34; the list is in insertion order, `meta-logical-monitor.c` L133-L145): `get_connector()`, `get_vendor()`, `get_product()`, `get_serial()` | Connector, vendor, product, serial. Each one that is null is sent as `""`. A mirrored logical monitor has more than one monitor in the list; only the first is sent | **Only `connector == ""`** means "no monitor": when `main_monitor` is null (`win.get_monitor()` returns -1; `window.c` L4119-L4125) or `get_monitors()` is empty; the extension then sends `("", "", "", "")`. `vendor`, `product` and `serial` can be empty on a real monitor too (mutter `meta-monitor.c` L299-L307 handles a NULL vendor; serial: Risks). These three being empty does **not** mean "absent"; the daemon decides whether there is a monitor from `connector` alone. The connector comes from `output_info->name` (`meta-monitor.c` L575-L583); that it is never empty on a real monitor matches observation (`Virtual-1`), no guarantee was looked for in the source |
| `workspace` | `i` | `win.get_workspace()?.index()` | ≥ 0 | `-1` |
| `on_all_workspaces` | `b` | `win.is_on_all_workspaces()` | | Cannot be absent (boolean getter) |
| `maximize_flags` | `u` | `win.get_maximize_flags()` | Bit field: `1` = horizontal, `2` = vertical, `3` = both (`meta-enums.h` L357-L360) | Cannot be absent. `0` = not maximized |
| `fullscreen` | `b` | `win.is_fullscreen()` | | Cannot be absent |
| `minimized` | `b` | `win.minimized` | | Cannot be absent |
| `above` | `b` | `win.is_above()` | | Cannot be absent |
| `stacking_index` | `u` | Position in `global.display.sort_windows_by_stacking(list)` | `0` = bottom. Unique among the records of the same reply | Cannot be absent: the sort includes every window |
| `has_focus` | `b` | `win.has_focus()` | `true` on at most one record of a reply | Cannot be absent |

**What "cannot be absent" means:** for these fields the mutter getter cannot return null; the value is always defined. Most of them are `b`, `u` or struct types, and no value is left outside the valid set. For these fields FR-112 counts as met by this explicit statement: "This field is always filled; the getter does not return null."

**Shell identity** (`shell`, `(ut)`):
- `pid` is field 1 of the extension's `/proc/self/stat`;
- `starttime` is field 22 of the same file.

Spike 05 made two observations:
- this pid was the same as `GetConnectionUnixProcessID("org.gnome.Shell")`;
- starttime was the same as in `/proc/<pid>/stat`.

The identity comes in the same reply as the window list, so the read is atomic (FR-105).

### 2.4 Unit of `frame_rect` (FR-113)

- **Logical pixels: verified** (Spike 05, main session, `layout-mode` 1):

  | Physical mode | Scale | Logical monitor | `frame_rect` of a maximized window |
  |---|---|---|---|
  | 1920×1080 | 1.0 | (0, 0, 1920, 1080) | (0, 32, 1920, 1048) |
  | 1920×1080 | 1.25 | (0, 0, 1536, 864) | (0, 32, 1536, 832) |

- **Origin: global logical coordinates, verified** (Spike 06, nested shell, two virtual monitors 1280×800, default `layout-mode`): monitor 1 = (1280, 0, 1280, 800); after `move_frame(1330, 60)`, `frame_rect` = (1330, 60, …) and `monitor` = 1. A window on monitor 1 has `x` ≥ 1280.
- **`layout-mode` 2 (physical layout):** **not verified**. It cannot be selected on this VM.
- The conversion is done in the daemon. The daemon gets the scale and the logical layout from `org.gnome.Mutter.DisplayConfig.GetCurrentState`. This is outside this contract.

### 2.5 Example reply

The values below are **examples**: compiled from the values of Spikes 03b and 04, not the output of a real `GetWindows` call. In `gdbus call` form:

```
((uint32 64052, uint64 1452566),
 [{'id': <'3312616035'>, 'stable_sequence': <uint32 3>, 'pid': <uint32 46725>,
   'app_id': <'org.gnome.TextEditor.desktop'>, 'gtk_application_id': <'org.gnome.TextEditor'>,
   'sandboxed_app_id': <''>, 'wm_class': <'org.gnome.TextEditor'>,
   'window_type': <'NORMAL'>, 'transient_for': <''>, 'client_type': <'WAYLAND'>,
   'frame_rect': <(0, 32, 1536, 832)>,
   'monitor': <('Virtual-1', 'RHT', 'QEMU Monitor', '0x00000000')>,
   'workspace': <0>, 'on_all_workspaces': <false>,
   'maximize_flags': <uint32 3>, 'fullscreen': <false>, 'minimized': <false>, 'above': <false>,
   'stacking_index': <uint32 0>, 'has_focus': <false>},
  {'id': <'3312616036'>, 'stable_sequence': <uint32 4>, 'pid': <uint32 47753>,
   'app_id': <'org.gnome.TextEditor.desktop'>, 'gtk_application_id': <''>,
   'sandboxed_app_id': <''>, 'wm_class': <'org.gnome.Nautilus'>,
   'window_type': <'MODAL_DIALOG'>, 'transient_for': <'3312616035'>, 'client_type': <'WAYLAND'>,
   'frame_rect': <(428, 190, 890, 550)>,
   'monitor': <('Virtual-1', 'RHT', 'QEMU Monitor', '0x00000000')>,
   'workspace': <0>, 'on_all_workspaces': <false>,
   'maximize_flags': <uint32 0>, 'fullscreen': <false>, 'minimized': <false>, 'above': <false>,
   'stacking_index': <uint32 1>, 'has_focus': <true>}],)
```

The second record is an example of unfiltered raw data: a Save dialog coming from another process (Nautilus). The K10 filter drops this record in the daemon (FR-104).

### 2.6 `PlaceWindow` keys (v1.1; restore FR-306, FR-308)

Every key in `placement` is optional; a missing key means "do not change".

| Key | Type | Meaning | In the extension (mutter 51) |
|---|---|---|---|
| `monitor` | `s` | Connector of the target monitor (e.g. `"HDMI-1"`). Not connected → `InvalidArgs` | `global.backend.get_monitor_manager().get_monitor_for_connector(c)` → index; `move_to_monitor(i)` |
| `rect` | `(iiii)` | x, y, width, height; logical pixels; **relative to the top-left corner of `monitor`**. Without `monitor`, relative to the window's current monitor. `w = 0` or `h = 0` → size unchanged. x and y between −32768 and 32768, w and h between 0 and 32768; otherwise `InvalidArgs` | The `x, y` of the monitor geometry (`get_monitor_geometry(i)`) is added; `move_resize_frame(true, …)` or `move_frame(true, …)` |
| `workspace` | `i` | 0 … 35 (GNOME allows at most 36 workspaces); otherwise `InvalidArgs`. If there are not enough workspaces, the missing ones are appended. The daemon does not send an index above 35 from a recording (it warns and leaves the workspace out) | `workspace_manager.append_new_workspace(false, t)`, `change_workspace_by_index(i, false)` |
| `on_all_workspaces` | `b` | | `stick()` / `unstick()` |
| `maximized` | `b` | Maximized in both directions | `maximize()` / `unmaximize()` (GNOME 51: no arguments; Spike 06) |
| `fullscreen` | `b` | | `make_fullscreen()` / `unmake_fullscreen()` |
| `minimized` | `b` | | `minimize()` / `unminimize()` |
| `above` | `b` | | `make_above()` / `unmake_above()` |
| `activate` | `b` | `true` → raises and focuses the window. `false` is ignored | `activate(global.get_current_time())` |

Rules:
- **Timing:** if the window has not been shown yet, the extension waits at most 5 s for the `shown` signal. mutter ignores a position given at creation (`window-created`) (Spike 06).
- **Order of application** (Spike 06): unminimize if `minimized = false` → workspace → if `maximized`/`fullscreen` is `false`, remove those first → monitor → `rect` → `maximized`/`fullscreen` `true` → `above` → `minimized = true` → `activate`.
- **Asynchrony:** `move_frame`, `move_to_monitor`, workspace, `minimized`, `above`, `activate` are applied in the same loop iteration; `move_resize_frame` waits for the client's acknowledgement (within 0.7 s in Spike 06). The reply means "the calls were made", not "the result has settled"; the daemon checks the result with `GetWindows`.
- **Windows:** only windows that are not override-redirect and whose type is `NORMAL`, `DIALOG`, `MODAL_DIALOG` or `UTILITY` can be placed; any other id → `WindowNotFound` (security audit F-10).
- **Types:** if a known key has the wrong type, nothing is applied → `InvalidArgs`. An unknown key is not applied and is returned in `not_applied`; this allows new keys later (§4). A change the window does not allow (e.g. `can_maximize()` false) is also returned in `not_applied`.
- **Not verified:** the effect of `maximized` and `fullscreen` (in the headless nested shell the client's own request had no effect either; to be tried in a real session); the calls `get_monitor_for_connector`, `append_new_workspace`, `stick` (present in the typelib, not run in the spike).

## 3. CLI interface: `io.github.bakiatmaca.Preppy1`

### 3.1 Introspection XML

```xml
<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd">
<node>
  <!--
    io.github.bakiatmaca.Preppy1
    Published by preppyd on the session bus under io.github.bakiatmaca.Preppy,
    object /io/github/bakiatmaca/Preppy. No signals.
    Methods are defined by their own specs and added with a minor version
    bump. v1.0: version handshake only. v1.1 (Version 1): recording
    (specs/record). v1.2 (Version 2): restore (specs/restore).
    v1.3 (Version 3): plan record key "documents" (specs/open-documents).
    v1.4 (Version 4): profiles (specs/profiles); the methods without a
    profile argument mean the profile "default".
    v1.5 (Version 5): ListProfiles (specs/gui).
    v1.6 (Version 6): RecordCancel (specs/record FR-220).
    v1.7 (Version 7): ProfileRemoveWindow, RecordStopAppend, ProfileDelete
    (specs/profile-edit).
    v1.8 (Version 8): ProfileReorder (specs/profile-reorder).
    v1.9 (Version 9): AutostartGet, AutostartSet (specs/autostart-profile).
  -->
  <interface name="io.github.bakiatmaca.Preppy1">
    <property name="Version" type="u" access="read"/>
    <!-- Start (specs/record FR-201, FR-202). Empty reply; errors: §5.2 -->
    <method name="RecordStart"/>
    <!-- Stop (FR-203…FR-206, FR-214a). path: the written recording.json;
         windows: number of recorded windows; warnings: FR-208, FR-218 -->
    <method name="RecordStop">
      <arg name="path" type="s" direction="out"/>
      <arg name="windows" type="u" direction="out"/>
      <arg name="warnings" type="as" direction="out"/>
    </method>
    <!-- Stop into a profile (specs/profiles FR-603, v1.4). profile: its name
         (FR-601); the reply is the one of RecordStop -->
    <!-- Cancel (specs/record FR-220, v1.6): closes the open recording; reads
         no window, writes and removes no file. Empty reply; no open
         recording: NoRecording -->
    <method name="RecordCancel"/>
    <method name="RecordStopProfile">
      <arg name="profile" type="s" direction="in"/>
      <arg name="path" type="s" direction="out"/>
      <arg name="windows" type="u" direction="out"/>
      <arg name="warnings" type="as" direction="out"/>
    </method>
    <!-- Profiles (specs/gui FR-804, v1.5). One (name, modified, windows, error)
         per profile, in the order of `preppy profiles` (profiles FR-606):
         "default" first, then newest first. modified: mtime of the file in unix
         seconds; windows: number of recorded windows (0 if error is set);
         error: why the file is not a readable recording, "" if it is.
         Profile directory not readable: org.freedesktop.DBus.Error.Failed -->
    <method name="ListProfiles">
      <arg name="profiles" type="a(stus)" direction="out"/>
    </method>
    <!-- Plan (specs/restore FR-301…FR-304, FR-310). Starts nothing.
         plan_id: pass to RestoreRun; plan: one a{sv} per recorded window,
         in launch order (section 3.2); warnings: pre-check report (FR-303, FR-308) -->
    <method name="RestorePlan">
      <arg name="plan_id" type="s" direction="out"/>
      <arg name="plan" type="aa{sv}" direction="out"/>
      <arg name="warnings" type="as" direction="out"/>
    </method>
    <!-- Plan of a profile (specs/profiles FR-604, v1.4). profile: its name
         (FR-601); the reply is the one of RestorePlan -->
    <method name="RestorePlanProfile">
      <arg name="profile" type="s" direction="in"/>
      <arg name="plan_id" type="s" direction="out"/>
      <arg name="plan" type="aa{sv}" direction="out"/>
      <arg name="warnings" type="as" direction="out"/>
    </method>
    <!-- Run the plan the user confirmed (FR-305…FR-311).
         results: one a{sv} per plan entry, same order (section 3.2) -->
    <method name="RestoreRun">
      <arg name="plan_id" type="s" direction="in"/>
      <arg name="results" type="aa{sv}" direction="out"/>
      <arg name="warnings" type="as" direction="out"/>
    </method>
    <!-- Editing profiles (specs/profile-edit, v1.7; section 3.4).
         Remove one window (FR-902…FR-904). plan_id: the plan shown; order:
         of the plan record; remaining: windows left, 0: the profile was
         deleted -->
    <method name="ProfileRemoveWindow">
      <arg name="plan_id" type="s" direction="in"/>
      <arg name="order" type="u" direction="in"/>
      <arg name="remaining" type="u" direction="out"/>
    </method>
    <!-- Stop and add to an existing profile (FR-907, FR-908). path: the
         written file; windows: number of added windows; warnings: as
         RecordStop -->
    <method name="RecordStopAppend">
      <arg name="profile" type="s" direction="in"/>
      <arg name="path" type="s" direction="out"/>
      <arg name="windows" type="u" direction="out"/>
      <arg name="warnings" type="as" direction="out"/>
    </method>
    <!-- Delete a profile (FR-911). Empty reply, also if it does not exist -->
    <method name="ProfileDelete">
      <arg name="profile" type="s" direction="in"/>
    </method>
    <!-- Change the launch order (specs/profile-reorder FR-1005, FR-1007,
         FR-1009, v1.8; section 3.4). plan_id: the plan shown; orders: the
         "order" of every plan record, each exactly once, in the new launch
         order. Empty reply -->
    <method name="ProfileReorder">
      <arg name="plan_id" type="s" direction="in"/>
      <arg name="orders" type="au" direction="in"/>
    </method>
    <!-- Autostart (specs/autostart-profile FR-1101…FR-1105, v1.9; section 3.5).
         profile: the profile offered at session start, "" = off; cleared: the
         profile whose setting this call cleared because its file does not
         exist (FR-1105), else ""; warnings: an unreadable setting file -->
    <method name="AutostartGet">
      <arg name="profile" type="s" direction="out"/>
      <arg name="cleared" type="s" direction="out"/>
      <arg name="warnings" type="as" direction="out"/>
    </method>
    <!-- Set the autostart profile (FR-1101…FR-1103). profile: "" turns
         autostart off. Empty reply -->
    <method name="AutostartSet">
      <arg name="profile" type="s" direction="in"/>
    </method>
  </interface>
</node>
```

`RecordStart` and `RecordStop` manage a single open recording in the daemon's memory (`specs/record` FR-202, FR-214). On error the D-Bus error `io.github.bakiatmaca.Preppy1.Error.<Result>` is returned (§5.2); the error message carries the `%s` detail of the CLI message.

`RecordStopProfile` and `RestorePlanProfile` (CLI 1.4) take a profile name (`specs/profiles` FR-601); the daemon checks it itself and refuses an invalid one with `ProfileInvalid`. `RecordStop` and `RestorePlan` are the same calls for the profile `default` (`recording.json`). Below, what is said about them holds for both forms.

### 3.2 Restore: `RestorePlan`, `RestoreRun` (CLI 1.2; `specs/restore`; `documents` CLI 1.3, `specs/open-documents`; `RestorePlanProfile` CLI 1.4, `specs/profiles`)

Flow:

```
pprestore                     preppyd                               extension
   │  RestorePlanProfile(profile)
   │                 ───────▶  read the profile's file, Layer 0, pre-check,
   │                           GetWindows (FR-310 already open)  ───▶  GetWindows
   │  ◀─── plan_id, plan, warnings
   │  show the plan, "Continue? [y/N]"   (--dry-run: exit here; --yes: do not ask)
   │  RestoreRun(plan_id) ───▶  launch in order, match (GetWindows),
   │                            place (PlaceWindow), check after 1 s ─▶ GetWindows/PlaceWindow
   │  ◀─── result per window, warnings
```

- Confirmation is asked in the CLI (in the terminal); the daemon starts nothing without seeing a confirmation (Principle 6): `RestoreRun` runs only with a `plan_id` that `RestorePlan` gave earlier. If the user cancels, the CLI does not call `RestoreRun`.
- The plan shown is the plan that runs: the daemon keeps only the last plan in memory; a plan is valid for **10 minutes**. If `plan_id` is unknown, expired, or the content digest of the planned profile's file differs from the one at plan time → `PlanStale`, nothing is started.
- The interface stays without signals: `RestoreRun` returns a single reply when the work is done. The daemon bounds the duration itself (per window at most 20 s waiting + 5 s placement + 1 s check). CLI call timeout: number of `launch` records in the plan × 30 s + 30 s.
- One restore at a time: `RestorePlan` or `RestoreRun` arriving while one runs → `RestoreActive`.
- Only the connection that called `RestorePlan` can run that plan: `RestoreRun` with the `plan_id` from another connection → `PlanStale`, nothing is started (security audit V-01). The CLI makes both calls on one connection.

### 3.3 Who may call `io.github.bakiatmaca.Preppy1` (security audit V-01, P-03)

`RecordStart`, `RecordStop`, `RecordStopProfile`, `RestorePlan`, `RestorePlanProfile`, `RestoreRun`, `ListProfiles`, `RecordCancel`, `ProfileRemoveWindow`, `RecordStopAppend`, `ProfileDelete`, `ProfileReorder`, `AutostartGet` and `AutostartSet` check the caller first:
1. `GetConnectionUnixUser(sender)` must be preppyd's own uid.
2. `GetConnectionUnixProcessID(sender)` → `pid`; `/proc/<pid>/root/.flatpak-info` must **not** exist (a Flatpak app and the `xdg-dbus-proxy` carrying its traffic have it; the same check as `xdg-desktop-portal`). If it cannot be checked (e.g. permission denied), the caller is refused too.

A refused caller gets `org.freedesktop.DBus.Error.AccessDenied` with the body "caller is not allowed"; nothing is read, started or written, and no session data is returned. Reading `Version` stays open (the CLI handshake, §4). Like §2.2 this is not a boundary against unsandboxed code of the same user; it keeps sandboxed apps that were given session-bus access from restoring or reading the session without the user's confirmation.

For the plan the daemon also reads the parent chain (pid, parent pid) of the caller's `pid` from `/proc`, only to find the terminal window in which the restore was asked for; that window does not count as already open (`specs/profiles` FR-609). Nothing of the chain is written or returned.

The CLI prints every string it gets from the daemon (paths, commands, documents, reasons, warnings, error bodies) with control characters, bidi formatting characters and invalid UTF-8 escaped as `\xNN` / `\uNNNN` (security audit V-03).

Record rules are as in §2.3: all keys are mandatory, types are fixed, the "absent" value is in the table. The CLI ignores unknown keys and prints unknown enum values raw. Enum values are ASCII; the human-readable text is produced by the CLI.

**Plan record** (`RestorePlan`, in launch order):

| Key | Type | Value | "Absent" |
|---|---|---|---|
| `order` | `u` | `order` in the recording (from 1) | — |
| `app_id` | `s` | AppID in the recording; for a window on the toolbox path (a recorded `container`), the id of the `.desktop` shortcut chosen for it (toolbox-apps FR-705; changed 2026-12-18 with the user's approval) | `""` |
| `action` | `s` | `launch`, `skip` (FR-302), `already_open` (FR-310) | — |
| `method` | `s` | `dbus`, `exec`, `terminal`, `nautilus` | `""` (`action` ≠ `launch`) |
| `command` | `s` | For display: the `Exec=` line with field codes expanded (documents included), secrets masked; for D-Bus activation the application name (documents included for `Open`); for a terminal the cwd; for Nautilus the location | `""` |
| `reason` | `s` | Reason for `skip` (e.g. "no .desktop file") | `""` |
| `monitor` | `s` | Target connector (after FR-303) | `""` = no monitor, will not be placed |
| `rect` | `(iiii)` | Target; relative to the monitor; after FR-303 scaling | `w = 0` = size unknown |
| `workspace` | `i` | | `-1` |
| `state` | `as` | Subset of `maximized`, `fullscreen`, `minimized`, `above` | `[]` |
| `documents` | `as` | Documents to pass to the application, in readable form: full path for a local file, otherwise the URI (open-documents FR-504). The form given to the application is in `command`. CLI 1.3 | `[]` (no documents, or `action` ≠ `launch`) |

**Result record** (`RestoreRun`, in plan order): `order`, `app_id` (as above) and

| Key | Type | Value | "Absent" |
|---|---|---|---|
| `status` | `s` | `placed`, `partial` (partly; fields that did not hold are in `detail`), `not_placed` (opened, not placed: extension missing/old, `WindowNotFound`, `NotShown`), `not_opened` (no window within 20 s), `launch_failed` (could not be launched), `skipped`, `already_open` | — |
| `detail` | `s` | Human-readable detail (error text, fields that did not hold) | `""` |

### 3.4 Editing profiles: `ProfileRemoveWindow`, `RecordStopAppend`, `ProfileDelete` (CLI 1.7; `specs/profile-edit`), `ProfileReorder` (CLI 1.8; `specs/profile-reorder`)

- `ProfileRemoveWindow` refers to the last plan, like `RestoreRun`: a `plan_id` that is unknown, expired or from another connection, or a file that changed after the plan → `PlanStale`, nothing is written. After a successful removal that plan is stale too; the caller asks for a new one. An `order` that is not in the plan → `org.freedesktop.DBus.Error.InvalidArgs`.
- `RecordStopAppend` closes the open recording like `RecordStopProfile`, but adds its windows to the profile. `RecordingMissing` and `RecordingInvalid` (the profile does not exist or cannot be read) leave the recording open.
- `ProfileDelete` of `default` also removes the recording at the old place (record FR-213). If the file cannot be removed: `org.freedesktop.DBus.Error.Failed` with the operating system error; the same for `ProfileRemoveWindow` of the last window.
- `ProfileReorder` refers to the last plan in the same way as `ProfileRemoveWindow`, with the same `PlanStale` cases; after a successful call that plan is stale too. `orders` that do not contain every `order` of the plan exactly once → `org.freedesktop.DBus.Error.InvalidArgs`, nothing is written. If the file cannot be written: `RecordWriteFailed`.
- While a restore or a plan runs, all four return `RestoreActive` and change nothing; the recording stays open.

### 3.5 Autostart: `AutostartGet`, `AutostartSet` (CLI 1.9; `specs/autostart-profile`)

- The setting is the file `$XDG_CONFIG_HOME/preppy/autostart.json` (FR-1101): it exists while autostart is on and names one profile. While it is on, the daemon keeps the entry `$XDG_CONFIG_HOME/autostart/io.github.bakiatmaca.Preppy.Autostart.desktop`, which starts `preppy-gui --autostart` (FR-1103). Off: neither file exists.
- `AutostartSet` checks the name (`ProfileInvalid`) and that the profile file exists (`RecordingMissing`); then it writes the setting and the entry. `""` removes both. A write or remove error: `org.freedesktop.DBus.Error.Failed` with the operating system error.
- `AutostartGet` returns `""` for a missing setting and for an unreadable one; for an unreadable one it adds a warning and leaves the file unchanged (FR-1101). If the profile of the setting has no file, it removes the setting and the entry and returns the name in `cleared` (FR-1105).
- `ProfileDelete` of the autostart profile turns autostart off in the same call (FR-1104).
- While a restore or a plan runs, `AutostartSet` returns `RestoreActive` and changes nothing; `AutostartGet` does not wait for it.
- While a recording is open, `RestorePlan` and `RestorePlanProfile` return `RecordingActive` and start nothing (FR-1113).

## 4. Versioning rules (FR-103, FR-108, FR-110)

- The **major version** is in the interface name (`…Preppy1`). The **minor version** is in the `Version` property. Extension interface v1.0 has `Version` = `0`, v1.1 has `1` (`PlaceWindow` added), v1.2 has `2` (`gtk_window_object_path` added to the window record). CLI interface v1.0 has `0`, v1.1 has `1` (`RecordStart`, `RecordStop` added), v1.2 has `2` (`RestorePlan`, `RestoreRun` added), v1.3 has `3` (`documents` added to the plan record), v1.4 has `4` (`RecordStopProfile`, `RestorePlanProfile` added), v1.5 has `5` (`ListProfiles` added), v1.6 has `6` (`RecordCancel` added), v1.7 has `7` (`ProfileRemoveWindow`, `RecordStopAppend`, `ProfileDelete` added), v1.8 has `8` (`ProfileReorder` added), v1.9 has `9` (`AutostartGet`, `AutostartSet` added).
- A **compatible change** bumps `Version` by one:
  - adding a new method or property;
  - adding a new key to the window record. An old daemon ignores keys it does not know.

  The window title may be added this way later (FR-106).
- An **incompatible change** needs a new interface name (`…Preppy2`):
  - removing or renaming a key or a method;
  - changing the type, unit (e.g. `frame_rect`), meaning or "absent" value of a key;
  - changing the `GetWindows` signature.
- **Transition period:** during a transition the extension may publish the previous major version as a second interface on the same path. How long this lasts is to be decided in the extension repository.
- **Daemon side:** the daemon knows the constant `MinExtensionMinor` (`0` in v1.0). In the **Start** and **Stop** steps it reads the extension's `Version` with `Properties.Get`. The extension counts as incompatible when:
  - `Version` cannot be read, the error is `UnknownMethod`, `UnknownObject` or `UnknownInterface` (i.e. there is no `Preppy1`) **and** `GetExtensionInfo` says the extension is `ACTIVE` (e.g. the extension publishes only `Preppy2`; §5.3), or
  - `Version < MinExtensionMinor`.

  `MinExtensionMinor` stays `0` for recording. Restore needs `Version ≥ 1` for placement; if it is lower, it still opens the applications and says "not placed" in the report (restore FR-308), without producing an error result.

  When incompatible, the daemon produces the `ExtensionIncompatible` result and the CLI shows the "log out and log back in" message. A missing `Preppy1` is also seen when the extension is not installed or is disabled; these cases are told apart with `GetExtensionInfo` (§5.3).
- **CLI side:** if the CLI cannot find the daemon's `io.github.bakiatmaca.Preppy1` interface (major version mismatch), it exits with exit code `7` and a version message (FR-110). If the daemon's `Version` is lower than the minor version the CLI needs (e.g. `preppy save` against a 1.0 daemon, `preppy save stop` or `preppy restore` against a 1.3 daemon: they need 1.4, also for the default profile), the exit code is also `7`; the GUI needs 1.9 and shows the same message (`specs/gui` FR-802); `ppsave cancel` needs 1.6; the message is "Daemon and CLI versions are incompatible".

## 5. Error names and result codes (FR-102, FR-109, FR-110)

### 5.1 Errors returned by the extension

| Case | D-Bus error name |
|---|---|
| Caller could not be verified (§2.2) | `org.freedesktop.DBus.Error.AccessDenied` (Spike 05, N6) |
| Unexpected error inside the extension (e.g. a getter threw an exception) | `org.freedesktop.DBus.Error.Failed`. No partial data is returned |
| `PlaceWindow`: `shell` is not this shell process | `org.gnome.Shell.Extensions.Preppy1.Error.ShellChanged`. The daemon stops placing: `ShellRestarted` (5) |
| `PlaceWindow`: no window with `id` (it closed) | `org.gnome.Shell.Extensions.Preppy1.Error.WindowNotFound`. Daemon: that window is "not placed", the others go on (restore FR-307) |
| `PlaceWindow`: the window was not shown within 5 s | `org.gnome.Shell.Extensions.Preppy1.Error.NotShown`. Daemon: same |
| `PlaceWindow`: wrong key type, connector not connected, `workspace` outside 0 … 35, `rect` out of range | `org.freedesktop.DBus.Error.InvalidArgs`. Daemon: same; logged as a daemon bug |
| A call still in the caller check when the extension was disabled | `org.freedesktop.DBus.Error.Failed` ("extension disabled") |

### 5.2 Errors seen by the daemon and CLI results

> The result names, `io.github.bakiatmaca.Preppy1.Error.…` error names and exit codes in this section were finalized with `specs/record` (FR-215). The cases a–h of FR-109 produce distinct results; the criterion is the action the user has to take (FR-109). The message column gives only the gist.

The daemon maps each case to the result name below. The CLI gives the exit code and message for that result. On error, the CLI methods (§3.1) return `io.github.bakiatmaca.Preppy1.Error.<Result>`.

| FR-109 | What the daemon sees on the extension call | Result (`io.github.bakiatmaca.Preppy1.Error.…`) | CLI exit code | CLI message (gist) |
|---|---|---|---|---|
| — | success | — | `0` | — |
| a | `org.freedesktop.DBus.Error.UnknownMethod` on a `Preppy1` call (**observed**, Spike 05 N1/N11: both with no object and with no interface); `UnknownObject`, `UnknownInterface` (**not observed**, handled the same way anyway) **and** `GetExtensionInfo` says not installed or disabled (§5.3) | `ExtensionMissing` | `2` | "GNOME extension is not installed or is disabled"; which one, from the sub-cause in §5.3 |
| b | `Version < MinExtensionMinor` (§4); or no `Preppy1` **and** `GetExtensionInfo` says `ACTIVE` (§5.3) | `ExtensionIncompatible` | `3` | "Extension version is incompatible; log out and log back in" |
| c | `org.freedesktop.DBus.Error.AccessDenied` | `CallerRejected` | `4` | The daemon's `/proc/self/exe` path and a hint about the allow list |
| d | Different `shell` `(pid, starttime)` at Start and Stop | `ShellRestarted` | `5` | "GNOME Shell restarted; recording is invalid" |
| e | `org.freedesktop.DBus.Error.ServiceUnknown` (**observed**, T-002: `dbus-run-session` without a shell); `NameHasNoOwner` (**not observed**, handled the same way anyway) | `ShellNotRunning` | `6` | "GNOME Shell is not running" |
| f | No `Preppy1` **and** `GetExtensionInfo` says `ERROR` (§5.3) | `ExtensionError` | `10` | "GNOME extension is in an error state:" + the extension's `error` text verbatim |
| g | No `Preppy1` **and** `GetExtensionInfo` says `OUT_OF_DATE` (§5.3) | `ExtensionOutOfDate` | `11` | "Extension does not support this GNOME version; update the extension" |
| h | No `Preppy1` **and** `GetExtensionInfo` says `ACTIVATING`, `DEACTIVATING` or `DOWNLOADING` (§5.3) | `ExtensionBusy` | `12` | "GNOME extension state is changing; wait and try again" |
| — | `org.freedesktop.DBus.Error.Failed` or other errors; a mandatory key missing or mistyped in the `GetWindows` reply (§2.3); an unknown `GetExtensionInfo` `state` value, or the `GetExtensionInfo` call returned an error other than (e) (§5.3) | `ExtensionFailed` | `8` | Error name and message; the key name for a missing key; the raw value for an unknown `state` |
| FR-110 | (CLI → daemon) no `io.github.bakiatmaca.Preppy1` interface | — | `7` | "Daemon and CLI versions are incompatible" |
| — | (CLI → daemon) daemon not on the bus | — | `9` | "preppyd is not running" |
| — | (CLI → daemon) other communication errors | `DaemonFailed` | `1` | "communication with preppyd failed:" + error |
| record FR-202, autostart-profile FR-1113 | `RecordStart` while a recording is open; `RestorePlan`, `RestorePlanProfile` while a recording is open (CLI 1.9) | `RecordingActive` | `13` | "A recording is already open; run `ppsave stop` first" |
| record FR-203, FR-214, FR-220 | `RecordStop`, `RecordStopAppend` or `RecordCancel` with no open recording | `NoRecording` | `14` | "No open recording; run `ppsave start` first" |
| record FR-214a | No new NORMAL window at Stop | `NothingRecorded` | `15` | "No new windows; the previous recording was kept" |
| record FR-213b | The recording file could not be written | `RecordWriteFailed` | `16` | "Could not write the recording:" + error; "the previous recording was kept" |
| restore FR-301, autostart-profile FR-1102 | No recording file of the profile (also `AutostartSet` of a profile without a file) | `RecordingMissing` | `17` | "No recording; run `ppsave start`, then `ppsave stop`"; for a named profile also its name |
| restore FR-301 | Malformed JSON or unsupported `schema_version` | `RecordingInvalid` | `18` | "Could not read the recording:" + detail |
| restore FR-304, profile-edit FR-904, profile-reorder FR-1007 | `RestoreRun`, `ProfileRemoveWindow`, `ProfileReorder`: `plan_id` unknown, expired, or the recording file changed (§3.2) | `PlanStale` | `19` | "Plan is out of date; run `pprestore` again" |
| restore, profile-edit FR-912, profile-reorder FR-1009 | Another restore is running | `RestoreActive` | `20` | "A restore is already running" |
| profiles FR-601 | Invalid profile name (also found by the CLI itself; also `AutostartSet`) | `ProfileInvalid` | `21` | "Invalid profile name:" + name, rule and, if there is one, a valid suggestion |
| restore FR-304 | (CLI) the user did not confirm | — | `0` | "Cancelled" |

Notes:
- **Warnings** (`specs/record` FR-208, FR-218) are not results: exit code `0`, the CLI writes the warning to stderr.
- **Per-window errors in restore** (`launch_failed`, `not_opened`, `not_placed`, `partial`; §3.2) are not results; exit code `0` (restore FR-307).
- **Extension problems in restore:** if the extension is missing, old (`Version < 1`) or broken (a, b, f, g, h, `ExtensionFailed`), `RestorePlan` and `RestoreRun` do **not** return an error: the result name is written to `warnings` (e.g. `ExtensionMissing: …`), the applications are still opened, and the results are `not_placed` (restore FR-308). In that case the "already open" check (FR-310) cannot be made, and the warning says so.
- **`ShellRestarted` (5) in restore:** if `PlaceWindow` returns `ShellChanged`, the daemon does not launch the remaining applications and `RestoreRun` returns this error. `ShellNotRunning` (6) and `CallerRejected` (4) are errors in restore too.
- **Telling a from b:** a missing `Preppy1` alone does not say whether it is a or b: a `Preppy2` extension also looks to an old daemon as if `Preppy1` were missing. In that case the daemon asks for the extension's state with `GetExtensionInfo` (§5.3). This replaced the earlier draft's method of "introspect the path and look for `Preppy<N>`".
- **Error name for (e):** when a name that does not exist is targeted, the bus returns `ServiceUnknown` (D-Bus specification). Observed in T-002: inside `dbus-run-session` without gnome-shell, both the `Preppy1.GetWindows` and the `GetExtensionInfo` call returned `org.freedesktop.DBus.Error.ServiceUnknown` ("The name org.gnome.Shell was not provided by any .service files"). Test: `internal/bus/bus_vmbus_test.go`, `tools/vm-bus-test.sh ./internal/bus`.

### 5.3 Classifying the extension state: `org.gnome.Shell.Extensions.GetExtensionInfo`

**Decision:** the daemon makes the distinction "not installed or disabled (a) / incompatible version (b) / in an error state (f) / does not support this GNOME version (g)" (FR-109; criterion: the action the user has to take) with `GetExtensionInfo(uuid)`. This method **replaces** the introspection method of the earlier draft. Version compatibility, however, is **not read** from `GetExtensionInfo`; `Preppy1.Version` (§4) stays the only source.

**Call:**
- Destination `org.gnome.Shell`, path `/org/gnome/Shell`, interface `org.gnome.Shell.Extensions`, signature `GetExtensionInfo(s uuid) → (a{sv} info)`. `uuid` = `preppy@bakiatmaca.github.io`.
- When: only when a `Preppy1` call (`Properties.Get Version` or `GetWindows`) returned `UnknownMethod`, `UnknownObject` or `UnknownInterface`. There is no extra call on the happy path.
- If the `GetExtensionInfo` call itself returns `ServiceUnknown`/`NameHasNoOwner`, the result is (e); if it returns another error, the result is `ExtensionFailed`: no action can be suggested; the message contains the name and text of the `GetExtensionInfo` error and the name of the first `Preppy1` error.

**Classification** (the `state` key in `info`, type `d`; values from gnome-shell 51.1 `js/misc/extensionUtils.js` L15-L28):

| `info` | Sub-cause | Result (§5.2) |
|---|---|---|
| No `state` key (unknown uuid → empty `a{sv}`) | not installed | a · `ExtensionMissing` |
| `state` = `1` ACTIVE | the extension runs but there is no `Preppy1` → major version mismatch (e.g. only `Preppy2`) | b · `ExtensionIncompatible` |
| `state` = `2` INACTIVE, `6` INITIALIZED, `enabled` not `true` | disabled (disabled by the user or never enabled; also when `disable-user-extensions` is on); detail `disabled` | a · `ExtensionMissing` |
| `state` = `2` INACTIVE, `6` INITIALIZED, `enabled` = `true` | enabled but not running: GNOME Shell disables an extension without `unlock-dialog` in `session-modes` while the screen is locked and enables it again on unlock (observed, packaging T-415); detail `enabled, not running`; message "enabled but not running now (is the screen locked?); unlock the screen and try again" | a · `ExtensionMissing` |
| `state` = `4` OUT_OF_DATE | `metadata.json` `shell-version` does not cover the running GNOME Shell; message "update the extension" | g · `ExtensionOutOfDate` |
| `state` = `3` ERROR | in an error state; `info.error` is shown verbatim in the message. If the extension is reloaded after a package update, gnome-shell reports this state with the text "A different version was loaded previously. You need to log out for changes to take effect." (`js/ui/extensionSystem.js` L424-L426); the daemon does not parse the text, it only shows it | f · `ExtensionError` |
| `state` = `8` ACTIVATING, `7` DEACTIVATING, `5` DOWNLOADING | transitional state: the extension's state is changing; action "wait and try again" | h · `ExtensionBusy` |
| `state` = `99` UNINSTALLED | removed; action: install | a · `ExtensionMissing` |
| `state` is another number or its type is not `d` | **unknown**: no action can be suggested; the raw `state` value (and its type, if any) in the message | `ExtensionFailed` |

Rules:
- `state` decides the result. The `enabled` key (type `b`) is read only for INACTIVE and INITIALIZED, to tell "disabled" from "enabled but not running"; both are (a) with the same exit code, only the detail and the message differ. An `enabled` of another type counts as not `true`. (Earlier note: on the VM, `background-logo@fedorahosted.org` showed `enabled: true` but `state: 2.0`; a locked screen gives exactly this, packaging T-415.)
- `state` arrives as `d` (double): gnome-shell's `serializeExtension` always packs a JS `number` as `d` (`extensionUtils.js` L49-L90). `state` is compared with the known values by exact equality; non-integer, NaN or unknown values become `ExtensionFailed` (raw value in the message).
- The other keys in `info` (e.g. `path`, `error`) are used only for the message; the daemon ignores keys it does not know.

**Why it is not used for the version:**
- The `version` key is not guaranteed: the documentation calls it "by convention", it is not in `preppy-shell-extension/metadata.json`, and it is not in the reply for `background-logo` on the VM either.
- Even if present, `version` in `metadata.json` is the EGO upload counter, not a protocol version.
- `info` reflects the entry in the running shell's memory, not the disk: on the VM, `preppy-probe@local`, deleted from disk, was still returned with its entry. After a package update the disk and the running code differ (Spike 03a); only the `Version` the extension publishes itself gives the version of the running code correctly.

**Source (gnome-shell 51.1):**
- Interface: `data/dbus-interfaces/org.gnome.Shell.Extensions.xml` L26-L134. The documentation calls the keys `uuid`, `name`, `description`, `shell-version`, `type`, `state`, `path`, `error`, `hasPrefs` "guaranteed"; but an empty dictionary is returned for an unknown uuid (below), and `shell-version` comes as `av`, not `as`.
- Implementation: `js/ui/shellDBus.js` L417-L448. `GetExtensionInfo` serializes the result of `Main.extensionManager.lookup(uuid) || {}`; an unknown uuid is **not** an error, it returns an empty `a{sv}`.
- Serialization: `js/misc/extensionUtils.js` L30-L90. The `metadata.json` fields + `type`, `state`, `enabled`, `path`, `error`, `hasPrefs`, `hasUpdate`, `canChange`, `sessionModes`.
- There is **no** sender check: `GnomeShellExtensions` does not use `checkInvocation` (the `DBusSenderChecker` of the `GnomeShell` interface in the same file is for that interface only). The same method is also proxied by the separate service named `org.gnome.Shell.Extensions` (`/org/gnome/Shell/Extensions`) (`js/dbusServices/extensions/extensionsService.js` L70-L77); the daemon uses `org.gnome.Shell` directly.

**Verification on the VM** (2026-12-14, `ssh preppy-vm`, read-only `gdbus call`/`busctl introspect` only; no change to the main session):

```
$ gnome-shell --version
GNOME Shell 51.1
$ gdbus call --session --dest org.gnome.Shell --object-path /org/gnome/Shell \
    --method org.gnome.Shell.Extensions.GetExtensionInfo preppy@does-not-exist
(@a{sv} {},)
$ … GetExtensionInfo background-logo@fedorahosted.org
({'name': <'Background Logo'>, …, 'uuid': <'background-logo@fedorahosted.org'>, …,
  'shell-version': <[<'51'>]>, 'version-name': <'51.alpha'>, …, 'type': <1.0>, 'state': <2.0>,
  'enabled': <true>, 'path': <'/usr/share/gnome-shell/extensions/background-logo@fedorahosted.org'>,
  'error': <''>, 'hasPrefs': <true>, 'hasUpdate': <false>, 'canChange': <true>, 'sessionModes': <[<'user'>]>},)
$ … GetExtensionInfo preppy-probe@local        # its directory was deleted at the end of Spike 05
({'uuid': <'preppy-probe@local'>, …, 'type': <2.0>, 'state': <2.0>, 'enabled': <false>,
  'path': <'/home/preppy-onw/.local/share/gnome-shell/extensions/preppy-probe@local'>, 'error': <''>, …},)
$ … Properties.Get org.gnome.Shell.Extensions UserExtensionsEnabled   → (<true>,)
$ gdbus call … --dest org.gnome.Shell.Extensions --object-path /org/gnome/Shell/Extensions \
    --method org.gnome.Shell.Extensions.GetExtensionInfo preppy@does-not-exist
(@a{sv} {},)
$ busctl --user introspect org.gnome.Shell /org/gnome/Shell org.gnome.Shell.Extensions
.GetExtensionInfo       method   s         a{sv}        -
```

Access over SSH works; the unknown uuid (not installed) and `INACTIVE` (disabled) cases were observed.

**Verified (T-041, nested shell, §7.1):** `ERROR` (a copy that throws in `enable()` → `state` `3` of type `d`, `error` = `Error: PREPPY-TEST-ERROR` → `ExtensionError`) and `OUT_OF_DATE` (a copy with `shell-version` `["50"]` → `state` `4` of type `d` → `ExtensionOutOfDate`).

**Not verified:** the `state` value of the reply in the `ACTIVE` state (a reply was received in T-041 and `path` was read, but `state` was not recorded) and the "`ACTIVE` but no `Preppy1`" case (b). Method: a copy in the nested shell that does not publish `Preppy1` (e.g. only `Preppy2`).

**Known limitation:** the extension's state may change between `GetExtensionInfo` and the preceding `Preppy1` call (e.g. the user enables it right at that moment). The result may be reported with the wrong sub-cause; the recording still does not start / counts as invalid, so no data error results.

## 6. FR → section table

| FR | Where it is met | Verification status |
|---|---|---|
| FR-101 Interface name, path, shell connection, no name ownership | §1, §2.1 | Spike 05: publishing, path and no name ownership observed |
| FR-102 Caller verification, allow list, ` (deleted)`, `PREPPY_DEV_DAEMON` | §2.2, §5.1 | Spike 05: pid, exe, ` (deleted)`, env and AccessDenied observed. Error path (AC-102c) **not verified** |
| FR-103 `Version`, major/minor version, exemption from verification | §2.1, §2.2, §4 | Spike 05: `Version` was read; that the getter gets no invocation was seen in the source and in the log |
| FR-104 `GetWindows` raw and unfiltered, field table, no `startup_id` | §2.1, §2.3, §2.5 | Getters verified in 03b. `GetWindows` itself not written yet |
| FR-105 Shell identity in the same reply | §2.1 (`shell`), §2.3 | Spike 05: shell pid and starttime read from the extension, consistent with the bus |
| FR-106 No title | §2.3 (key list), §4 | Not in the contract |
| FR-107 No signals, does not start the daemon | §1, §2.1 (`PropertiesChanged` note) | The signal of the standard `Properties` interface shows up in introspection (N3); `Preppy1` has no signals. AC-107a was rewritten to look only at the `Preppy1` interface |
| FR-108 Oldest version, check at Start/Stop, CLI message | §4, §5.2 (b), §5.3 | Design. With no `Preppy1`, a/b are told apart with `GetExtensionInfo` (§5.3); the reply in the ACTIVE state is **not verified** |
| FR-109 Error cases a–h | §5.2, §5.3 | (a) observed (`UnknownMethod`; `GetExtensionInfo`: unknown uuid → `{}`, INACTIVE → `state` 2.0), (c) observed, (e) observed (`ServiceUnknown`, T-002), (f) and (g) observed (T-041: `ExtensionError`, `ExtensionOutOfDate`), (b) and (h) from the source only (**not verified**). Result names and exit codes finalized (`specs/record` FR-215) |
| FR-110 CLI name, interface, `Version`, exit on version mismatch | §1, §3, §4, §5.2 | Design. Exit code `7` finalized (`specs/record` FR-215) |
| record FR-201…FR-216 (CLI 1.1: `RecordStart`, `RecordStop`, results 13–16) | §3.1, §4, §5.2 | Verified on the bus (T-209, T-211) |
| restore FR-301…FR-311 (CLI 1.2: `RestorePlan`, `RestoreRun`, results 17–20) | §3.1, §3.2, §4, §5.2 | Implemented; verified on the bus (restore T-310) and in the nested shell (restore T-312) |
| open-documents FR-502, FR-504 (CLI 1.3: `documents` in the plan record) | §3.2, §4 | Implemented; verified on the bus (open-documents T-507) and in the nested shell (open-documents T-508) |
| profiles FR-601…FR-609 (CLI 1.4: `RecordStopProfile`, `RestorePlanProfile`, result 21) | §3.1, §3.2, §3.3, §4, §5.2 | Implemented; verified on the bus (profiles T-608) and in a real session (profiles T-609) |
| record FR-220, gui FR-816 (CLI 1.6: `RecordCancel`) | §3.1, §3.3, §4, §5.2 | Implemented 2026-12-18 (gui T-811) |
| profile-edit FR-902…FR-904, FR-907, FR-908, FR-911…FR-914 (CLI 1.7: `ProfileRemoveWindow`, `RecordStopAppend`, `ProfileDelete`) | §3.1, §3.3, §3.4, §4, §5.2 | Implemented; verified on the bus (profile-edit T-906) |
| profile-reorder FR-1005, FR-1007, FR-1009, FR-1010 (CLI 1.8: `ProfileReorder`) | §3.1, §3.3, §3.4, §4, §5.2 | Implemented; verified on the bus (profile-reorder T-1005) |
| autostart-profile FR-1101…FR-1105, FR-1113 (CLI 1.9: `AutostartGet`, `AutostartSet`, `RecordingActive` from `RestorePlan`) | §3.1, §3.3, §3.5, §4, §5.2 | Implemented; verified on the bus (autostart-profile T-1105) and in a nested headless shell (autostart-profile T-1108) |
| gui FR-804 (CLI 1.5: `ListProfiles`) | §3.1, §3.3, §4 | Implemented (gui T-802); verified on the bus (gui T-804: introspection, `Version` 5, `ListProfiles` reply) |
| restore FR-306, FR-308 (extension 1.1: `PlaceWindow`) | §2.1, §2.6, §4, §5.1 | Implemented (restore T-302); verified in the nested shell (restore T-312), maximize and fullscreen in a real session (restore T-313) |
| record FR-218 (extension 1.2: `gtk_window_object_path`) | §2.3, §4 | Getter and match verified in Spike 07 (nested shell, Nautilus 51.2); implementation: record T-215 |
| FR-111 godbus/dbus/v5 | §1 | Implementation phase |
| FR-112 An "absent" value for every field; mandatory keys | §2.3 ("Absent" value column, "cannot be absent" statement, mandatory keys per version) | That getters can return null was seen in the source (Spike 05 RESULT → Sources 6) |
| FR-113 `frame_rect` unconverted, unit | §2.3, §2.4 | Logical pixels **verified**; sent unconverted at scale 1.25 **verified** (T-037, nested shell, `layout-mode` 1); origin in global coordinates **verified** (Spike 06); `layout-mode` 2 **not verified** |
| L-1, L-2 | end of §2.2 | — |

## 7. Not verified (summary)

- **Effect of `maximized` / `fullscreen` in `PlaceWindow`** (§2.6): did not work in the headless nested shell (Spike 06); method: in a real session.
- **Unit of `frame_rect` in `layout-mode` 2.** Method: an environment where this mode can be selected (a physical machine). The nested shell of T-037 was in `layout-mode` 1 too.
- **`UnknownObject` / `UnknownInterface`:** GDBus did not return these. Whether another implementation would return them is unknown; the daemon accepts all three.
- **`NameHasNoOwner`** (§5.2 e): in T-002, on a bus without gnome-shell, the `org.gnome.Shell` call returned `ServiceUnknown` (`The name org.gnome.Shell was not provided by any .service files`); `NameHasNoOwner` was never observed. The daemon counts both as (e).
- **`GetExtensionInfo` `ACTIVE` reply** (§5.3): in T-041 a reply was received while `ACTIVE` and `path` was read, but the `state` value was not recorded. The "extension `ACTIVE` but no `Preppy1`" case (b) was not observed. Method: a copy in the nested shell that does not publish `Preppy1` (e.g. only `Preppy2`).
- **The connector never being empty on a real monitor** (§2.3 `monitor`): consistent with observation, no guarantee was looked for in the source.

- ~~`RecordStart` / `RecordStop` on the bus~~ → run: `specs/record` T-209 (`tools/vm-bus-test.sh`: introspection identical to §3.1, `RecordStart` → `ShellNotRunning` 6, `RecordStop` → `NoRecording` 14) and T-211 (`tools/vm-record-test.sh`, nested shell: Start/Stop end to end, `NothingRecorded` 15).

### 7.1 Verified at the close of this spec (2026-12-14, nested headless shell, VM)

- **Error name for (e)** (T-002): `ServiceUnknown` on a bus without gnome-shell.
- **Error path of caller verification** (AC-102c, T-035): a caller that sends the call and exits at once got `AccessDenied`; the shell log has the line `[Preppy] caller denied: pid of :1.N unavailable: …NameHasNoOwner…`, no JS exception, the shell kept running and answering.
- **End-to-end reply of `GetWindows`** (T-036, T-041): type `((ut)aa{sv})`; 4 records for 3 windows + 1 dialog, each record with the keys and types of §2.3; `shell` = `GetConnectionUnixProcessID("org.gnome.Shell")` and field 22 of `/proc/<pid>/stat`. The real preppyd (`--check-extension`) accepted the same reply with `ParseWindows` and read the same shell identity (AC-104, AC-105).
- **`GetExtensionInfo` `ERROR` and `OUT_OF_DATE` replies** (T-041): a copy that throws in `enable()` → preppyd `ExtensionError`, message `Error: PREPPY-TEST-ERROR` (i.e. `state` `3` of type `d` and the `error` field filled); a copy with `shell-version: ["50"]` → `ExtensionOutOfDate` (`state` `4` of type `d`). The real extension disabled → `ExtensionMissing` (`INACTIVE`).
- **`frame_rect` unconverted at scale ≠ 1** (T-037): in the nested shell the scale was set 1 → 1.25 with `DisplayConfig` (`layout-mode` 1); for every window, `frame_rect` in `GetWindows` = `get_frame_rect()`.
