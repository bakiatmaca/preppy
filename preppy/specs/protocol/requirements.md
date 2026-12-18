# Protocol – Requirements

> Scope: the extension ↔ daemon and CLI ↔ daemon D-Bus contract, v1.
> Sources: `docs/design.md` (A · Infrastructure, B · Recording, K1, K10, K12, Risks);
> `preppy-spikes/spikes/03b-windows/RESULT.md` (field/API table, minimal surface);
> `preppy-spikes/spikes/04-snapshot-model/RESULT.md` (id, `stable_sequence`, shell restart).
> This document contains requirements only. The interface definition (XML, signatures) goes into `docs/protocol.md`.

## Goal

The daemon reads the window data in gnome-shell from the extension in one go. This read happens through a verified and versioned D-Bus contract (K1, K12). The CLI also connects to the daemon through a versioned interface. A version mismatch or a shell restart does not break the restore. The daemon detects the situation and informs the user (Principle 5, A · Infrastructure).

## In scope

- Extension interface v1, read only: `GetWindows`, the `Version` property, the shell instance identity.
- The extension verifying that the caller is preppyd.
- Data minimization: no window title in v1.
- An "absent" value for every field; `frame_rect` given unconverted.
- Version compatibility: the oldest extension version the daemon supports, graceful degradation and a "log out and log back in" notice.
- Name and versioning of the CLI ↔ daemon interface.
- Error cases: extension not installed or disabled, old version, caller could not be verified, shell restarted, shell not running, extension in an error state, extension does not support this GNOME version.

## Out of scope

- Window placement. Not in v1.
- Event subscription and signals (K12; K8 deferred to v2).
- The extension starting the daemon.
- Window title. Not in v1; added later with a minor version bump if needed.
- Monitor topology and raw EDID. The daemon reads them without the extension: `org.gnome.Mutter.DisplayConfig` or sysfs (Spike 03b).
- The content of the CLI methods. Only the name, versioning and error output are in scope.
- Desktop notifications. In v1 notices are given only through CLI output.
- The text of `docs/protocol.md`, code, the task list.
- The logic of the K10 filter and of normalization (C). This spec only states that the filter is applied in the daemon.

## Requirements

### Extension interface

- **FR-101** The extension publishes the `org.gnome.Shell.Extensions.Preppy1` interface at the object path `/org/gnome/Shell/Extensions/Preppy` on gnome-shell's existing session-bus connection. It owns no bus name of its own. The daemon calls this interface through the `org.gnome.Shell` destination.
- **FR-102** The extension verifies the sender on every **method call** of the interface. The steps, in order:
  1. the pid is obtained over the bus from the sender's unique name (`org.freedesktop.DBus.GetConnectionUnixProcessID`);
  2. `/proc/<pid>/exe` is read;
  3. if the path read ends with the ` (deleted)` suffix, it is trimmed. After a package update the running daemon carries this suffix;
  4. the resulting path must be exactly equal to one of the paths in the allow list;
  5. the caller process must be in the shell's mount namespace (`/proc/<pid>/ns/mnt` = `/proc/self/ns/mnt`) and not stopped (state `T`/`t`); for a fixed path the sender must also be the current owner of `io.github.bakiatmaca.Preppy` (`GetNameOwner`). The development path is exempt from the name check only. Details: `docs/protocol.md` §2.2 step 6 (security audit F-01, F-02; changed 2026-12-16 with the user's approval).

  The allow list consists of:
  - `/usr/bin/preppyd`;
  - `/usr/libexec/preppyd`;
  - the development path: read only from **an environment variable of the gnome-shell process** (`PREPPY_DEV_DAEMON`; the name is finalized in `docs/protocol.md`). There is **no** default: if the variable is not set or is empty, no path is added to the allow list. This path is not read from GSettings or from any other user setting.
    - Rationale: the nested test script (K11) gives the variable only to the nested shell; there is no such variable in the main session.
    - The variable is honoured only when the shell is headless (`global.backend.is_headless()`, the nested test shell). In a real session it is ignored with a warning in the log (security audit F-09; changed 2026-12-16 with the user's approval). The test variable `PREPPY_TEST_LOG_RECTS` is limited the same way (F-11).
    - The same user can change a GSettings key at any moment. Changing the environment of the shell in the main session (`systemctl --user set-environment`), on the other hand, requires logging out and back in; a harder and more visible path (remaining weakness: L-2).

  If any step fails or the path is not in the list, the call is rejected with `org.freedesktop.DBus.Error.AccessDenied` and the reply contains no window data. A denied caller is logged once per sender. When `PREPPY_DEV_DAEMON` is set, `enable()` logs a warning (security audit F-08, F-09).
- **FR-103** The interface has a `Version` property (`u`, read only) that gives the minor version. The major version is in the interface name (`…Preppy1`).
  - An incompatible change needs a new interface name (`…Preppy2`).
  - A compatible addition, e.g. a title method later, only increases `Version`.
  - Reading `Version` is **exempt** from the FR-102 verification. So diagnostic tools (`gdbus`) can read the version too.
- **FR-104** `GetWindows()` returns, in a single reply, **all** windows that `global.display.list_all_windows()` returns at the time of the call, **except override-redirect windows** (menus, tooltips, popups; `is_override_redirect()`), which the daemon never records (security audit F-05; changed 2026-12-16 with the user's approval).
  - The extension does not apply the K10 filter; the filter is applied in the daemon. Rationale: the raw data can be used in the golden tests of C · Normalization, changing the filter does not need an extension update and logging out and back in (Spike 03a), and `transient_for` reference consistency can be checked when all windows are seen.
  - Every window record contains only the fields in the **field table** below.
  - There is no `get_startup_id()` field: it returns null on Wayland (Spike 03b).
  - The order of the records is undefined. Sorting is the daemon's job (`list_all_windows()` returns in no particular order; Spike 04).
- **FR-105** The `GetWindows` reply contains the instance identity of the gnome-shell process that made the read, as `(pid, starttime)`, **in the same reply** as the window list. `starttime` is field 22 of `/proc/<pid>/stat`.
  - **Rationale (atomicity):** window `id` and `stable_sequence` values are meaningful only within the shell process they were read from. If the shell restarts, the sequence starts again at 1 and the id base is chosen at random again (Spike 04).
    - Since the identity is produced in the same reply and the same process as the window list, it is certain which shell instance the list belongs to.
    - If the daemon read the identity with a separate call over the bus, the shell could restart between the two reads. The list and the identity would then belong to different instances, and the shell restart (FR-109 d) could be missed.
- **FR-106** Data minimization rules:
  - `GetWindows` returns no field outside the field table.
  - The window title is in **no method** of the v1 interface.
  - If the title is needed later, it is added with a minor version bump (FR-103) and a separate requirement.
- **FR-107** The extension offers no event subscription and no D-Bus signals (K12). The extension does not start the daemon and makes no calls to the daemon. Its only outgoing call on the bus is the call to `org.freedesktop.DBus` for FR-102.
- **FR-112** An **"absent" value** is defined for every field of the field table. This value is written field by field in `docs/protocol.md` and never clashes with a valid value of the field. Since D-Bus has no null, an empty string or `0` may be used only where it cannot be a valid value.
  - The extension fills a field whose source returns null (e.g. `get_transient_for()`, `get_workspace()`, `get_gtk_application_id()`) with this value.
  - It does not omit the field, and the reply does not end with an error.
- **FR-113** The extension gives `frame_rect` as the value mutter returns from `get_frame_rect()`, **unconverted** (the "the extension gives raw data" principle of FR-104).
  - Coordinate conversion (scale, position relative to the monitor) is done in the daemon. The daemon gets the monitor scale and the logical layout from `org.gnome.Mutter.DisplayConfig` (Spike 03b). The conversion itself is not in the scope of this spec.
  - The unit and origin of the mutter value are written in `docs/protocol.md`. The expected value is logical pixels in global coordinates, but this is **not verified** yet. The measurement will be made in the design phase (see To verify). The unit is written into `docs/design.md` after the measurement.

#### Field table (FR-104)

Source: Spike 03b, "Suggested minimal extension surface" (except `get_startup_id`). D-Bus types and "absent" values will be finalized in `docs/protocol.md` (FR-112).

| Field | GJS source | Why it is needed |
|---|---|---|
| `id` | `get_id()`, as a string | Start/Stop difference (K12). A uint64 value cannot be carried losslessly in a JS `Number` |
| `stable_sequence` | `get_stable_sequence()` | Opening order. A single monotonic display-wide counter (Spike 04) |
| `pid` | `get_pid()` | The process context is read from `/proc/<pid>` (B · Recording, Kernel) |
| `app_id` | `Shell.WindowTracker.get_default().get_window_app(win).get_id()` | Field 1 of the AppID (`.desktop` id). The `window:` prefix marks a temporary value (Spike 03b) |
| `gtk_application_id` | `get_gtk_application_id()` | Field 2 of the AppID (B · Recording) |
| `sandboxed_app_id` | `get_sandboxed_app_id()` | Identity of a Flatpak application. Not verified with Flatpak (Spike 03b) |
| `wm_class` | `get_wm_class()` | Not used as an identity alone (it depends on the client type). For diagnosis and as a hint while `app_id` is temporary; for a toolbox window, with the container name, to match the restored window (toolbox-apps FR-707; changed 2026-12-18 with the user's approval) |
| `window_type` | `get_window_type()` | K10 filter (daemon): is it NORMAL? |
| `transient_for` | `get_transient_for()?.get_id()` | K10 filter (daemon) and reference consistency (C) |
| `client_type` | `get_client_type()` | Wayland/X11 differences (`wm_class`, recording moment; Spike 03b) |
| `frame_rect` (x, y, w, h) | `get_frame_rect()` | Position and size. Unit: FR-113 |
| `monitor` (connector, vendor, product, serial) | `main_monitor` → `Meta.Monitor` getters | Monitor matching in the pre-check (K6). This quadruple is the same as the `GetCurrentState` key (Spike 03b) |
| `workspace`, `on_all_workspaces` | `get_workspace()?.index()`, `is_on_all_workspaces()` | Workspace placement |
| `maximize_flags`, `fullscreen`, `minimized`, `above` | `get_maximize_flags()`, `is_fullscreen()`, `minimized`, `is_above()` | Window state |
| `stacking_index` | Position in `global.display.sort_windows_by_stacking(...)` (bottom to top) | Stacking order |
| `has_focus` | `has_focus()` | Focus (design.md Components list). The window to focus last on restore |

### Daemon side

- **FR-108** The daemon knows the oldest extension version it supports (major + minor). It checks compatibility in the **Start** and **Stop** steps of a recording. The extension counts as incompatible in these two cases:
  - the extension's major version differs, i.e. there is no `…Preppy1` interface;
  - the extension's `Version` is below the oldest supported minor version.

  When incompatible, the daemon:
  - uses no data from the extension;
  - does not start the recording at Start, and counts the recording as invalid at Stop;
  - gives the "log out and log back in" message in the CLI output (no desktop notification in v1);
  - keeps running (Principle 5).
- **FR-109** The daemon tells the following cases apart. For each one it produces a separate result code and message in the CLI output, and it crashes in none of them.
  **Criterion:** the results shown to the user are told apart by the action the user has to take; cases that need the same action are merged into one result, cases that need different actions get separate results.
  In cases a, f, g and h there is no `Preppy1` interface (`UnknownObject`, `UnknownInterface` or `UnknownMethod`). The daemon tells them apart by looking at the extension's state in GNOME Shell (method: `docs/protocol.md` §5.3).
  - **a)** The extension is not installed or is disabled. Action: install or enable the extension. A sub-case with its own message: the extension is enabled but not running (GNOME Shell disables it while the screen is locked); action: unlock the screen and try again. Same result code (`docs/protocol.md` §5.3; changed with the user's approval, 2026-12-16).
  - **b)** The extension is an old or incompatible version: FR-108.
  - **c)** The caller could not be verified: `AccessDenied`. The message contains the daemon's own path (`/proc/self/exe`) and mentions the allow list.
  - **d)** The shell restarted: `(pid, starttime)` differs between Start and Stop. The recording counts as invalid (A · Infrastructure).
  - **e)** The shell is not running: the name `org.gnome.Shell` has no owner (`ServiceUnknown` or `NameHasNoOwner`).
  - **f)** The extension is in an error state (its state in GNOME Shell is `ERROR`). The message contains the extension's error text. Action: depends on the error text; e.g. after a package update GNOME Shell's own text says to log out and back in.
  - **g)** The extension does not support this GNOME version (its state in GNOME Shell is `OUT_OF_DATE`). The message says "update the extension".
  - **h)** The extension's state is changing (its state in GNOME Shell is `ACTIVATING`, `DEACTIVATING` or `DOWNLOADING`). The message says "wait and try again".
  - If the extension's state in GNOME Shell is not recognized (an unknown value) or the state cannot be read (the query returns an error other than e), no action can be suggested: the daemon reports this as a general error result outside a–h; the message shows the raw state value, or the error name and text of the query.
- **FR-110** The daemon owns the name `io.github.bakiatmaca.Preppy` on the session bus and publishes the `io.github.bakiatmaca.Preppy1` interface. The minor version is in the `Version` property (`u`) of this interface. On a major version mismatch, i.e. when the interface is missing, the CLI exits with a non-zero exit code and a clear message.
- **FR-111** On the daemon side `github.com/godbus/dbus/v5` is used as the D-Bus library (approved). Adding it to go.mod is a job of the implementation phase.

### Known limitations

- **L-1 · pid reuse race (FR-102).** In v1 verification is done with the pid.
  - The calling process may exit after the extension gets the pid and before it reads `/proc/<pid>/exe`. If the pid is given again to another process of the same user, verification evaluates the wrong process. A call that is not from preppyd may then be accepted, or, more likely, a valid call is rejected.
  - The window is short. The attacker must be the same user and must make the pid land on a preppyd process.
  - A pidfd (`GetConnectionCredentials` → `ProcessFD`) closes this race only. It does **not** help against "connect, then exec the daemon binary": a pidfd follows the process across `execve()` (security audit F-01). That case is covered by FR-102 step 5 (name owner, not stopped).
- **L-2 · Weakness within the same user (FR-102).** Verification is not a security boundary against unsandboxed processes of the same user. This is accepted, because unsandboxed processes of the same user do not form a security boundary anyway. Examples:
  - such a process can add its own binary to the allow list with `systemctl --user set-environment PREPPY_DEV_DAEMON=…`, effective at the next login;
  - it can replace a preppyd at a path the user can write to;
  - it can attach to the preppyd process with ptrace (this depends on the system's ptrace settings);
  - before FR-102 step 5 (2026-12-16) it could also connect, then `exec` the daemon binary and keep using the connection from a forked helper, or bind-mount its own binary over `/usr/libexec/preppyd` in a private mount namespace (`unshare -rm`, toolbox, podman). Step 5 makes both fail.

  The purpose of verification is to keep a random application from reading window data easily. It gives no protection against a determined attacker.

## Acceptance criteria

Test environments:
- Extension side: nested headless shell (K11).
- Daemon side: a fake bus in unit tests, or `dbus-run-session`.
- "preppyd" = the daemon binary at a path in the allow list.

- **AC-101** (FR-101)
  - Given: the extension is enabled.
  - When: `gdbus introspect --session --dest org.gnome.Shell --object-path /org/gnome/Shell/Extensions/Preppy` is run.
  - Then: the output contains `org.gnome.Shell.Extensions.Preppy1`.
  - And: there is no new well-known name between the `busctl --user list` outputs from before and after the extension was enabled.
- **AC-102a** (FR-102)
  - Given: the extension is enabled.
  - When: a process other than preppyd (`gdbus call`) calls `GetWindows`.
  - Then: the reply is `org.freedesktop.DBus.Error.AccessDenied`, with no window data in the reply.
- **AC-102b** (FR-102)
  - Given: the extension is enabled.
  - When: the daemon at `/usr/bin/preppyd` and at `/usr/libexec/preppyd` calls `GetWindows`.
  - Then: the call succeeds.
- **AC-102c** (FR-102)
  - Given: the sender's pid cannot be obtained or `/proc/<pid>/exe` cannot be read (a process that exits during the call).
  - When: the call reaches the extension.
  - Then: the reply is `AccessDenied`.
- **AC-102d** (FR-102)
  - Given: the binary of preppyd was replaced while it runs, i.e. the `exe` link is `/usr/bin/preppyd (deleted)`.
  - When: the daemon calls `GetWindows`.
  - Then: the call succeeds.
- **AC-102e** (FR-102)
  - Given: a copy of preppyd at a path that is not in the allow list, e.g. `/tmp/preppyd`.
  - When: the copy calls `GetWindows`.
  - Then: the reply is `AccessDenied`.
- **AC-102f** (FR-102)
  - Given: the nested shell was started with the environment `PREPPY_DEV_DAEMON=<development path>`.
  - When: the daemon at that path calls `GetWindows`.
  - Then: the call succeeds.
  - And: when the same nested shell is started without the variable (or with an empty value), the same call returns `AccessDenied`.
- **AC-102g** (FR-102)
  - Given: the nested shell was started without the variable, and a development path is set in the extension's GSettings schema or in another user setting.
  - When: the daemon at that path calls `GetWindows`.
  - Then: the reply is `AccessDenied`.
  - And: when the setting is removed, the same call returns `AccessDenied`.
- **AC-103a** (FR-103)
  - Given: the extension is enabled.
  - When: the `Version` property is read with `org.freedesktop.DBus.Properties.Get` from a process other than preppyd.
  - Then: the call succeeds, the value's type is `u`, and the value equals the minor version defined in the extension's source.
- **AC-103b** (FR-103)
  - Given: the extension is enabled.
  - When: the interface is introspected.
  - Then: `Version` is read only (`access="read"`).
- **AC-104** (FR-104)
  - Given: N `NORMAL` windows are open in the nested shell, plus a dialog (e.g. Save) linked to one of them with `transient_for`.
  - When: preppyd calls `GetWindows`.
  - Then: the reply contains N+1 records, the dialog included.
  - And: every record contains all the fields of the field table.
  - And: there are no fields outside the table (`startup_id` included).
- **AC-105** (FR-105)
  - Given: the extension is enabled.
  - When: `GetWindows` is called.
  - Then: the window list and `(pid, starttime)` are in the same return value of the reply.
  - And: `pid` equals `GetConnectionUnixProcessID("org.gnome.Shell")`.
  - And: `starttime` equals field 22 of `/proc/<pid>/stat`.
- **AC-106** (FR-106)
  - Given: a window whose title contains `PREPPY-SECRET-TOKEN` is open.
  - When: `GetWindows` is called and the interface is introspected.
  - Then: this string does not appear in the serialized reply.
  - And: there is no method or property in the introspection that returns a title.
- **AC-107a** (FR-107)
  - Given: the extension is enabled.
  - When: the path `/org/gnome/Shell/Extensions/Preppy` is introspected.
  - Then: the introspection of the `org.gnome.Shell.Extensions.Preppy1` interface has no `<signal>` element.
  - Note: GDBus's standard `org.freedesktop.DBus.Properties` interface and its `PropertiesChanged` signal also show up on the same node (Spike 05, N3). This signal is not part of the criterion; the extension never emits it (`docs/protocol.md` §2.1).
- **AC-107b** (FR-107)
  - Given: preppyd is not running.
  - When: the extension is enabled and some time passes.
  - Then: `pgrep -x preppyd` is empty.
  - And: the `dbus-monitor` log has only calls from the extension to `org.freedesktop.DBus`. These calls also appear only after an incoming method call.
- **AC-108a** (FR-108)
  - Given: the fake extension's `Version` is below the oldest supported version.
  - When: a recording is started with the CLI (Start).
  - Then: the daemon does not call `GetWindows` and the recording does not start.
  - And: the CLI output contains the "log out and log back in" message.
  - And: the daemon process keeps running.
- **AC-108b** (FR-108)
  - Given: Start was done with a compatible extension; before Stop, the extension was replaced with a fake that publishes only the `…Preppy2` interface.
  - When: the recording is stopped with the CLI (Stop).
  - Then: the recording counts as invalid and the CLI output contains the "log out and log back in" message.
- **AC-109a…h** (FR-109)
  - Given: the fake bus produces one of the cases of FR-109 (a, b, c, d, e, f, g, h).
  - When: a recording is started or stopped with the CLI.
  - Then: for each case the CLI output has a distinct result code and message, and the daemon keeps running.
  - Extra condition for (d): when Start and Stop return different `(pid, starttime)`, the recording is marked "invalid" and no recording result is produced.
  - Extra condition for (a): both the "not installed" and the "disabled" state produce the same result code. INACTIVE or INITIALIZED with `enabled` true produces the same result code with a message that contains "screen locked".
  - Extra condition for (f): the fake bus gives the extension state as `ERROR` and the error text as `PREPPY-TEST-ERROR`; this string appears verbatim in the CLI message.
  - Extra condition for (g): the fake bus gives the extension state as `OUT_OF_DATE`; the CLI message contains "update the extension" and the result code differs from that of (a).
  - Extra condition for (h): the fake bus gives the extension state as `ACTIVATING`, `DEACTIVATING` and `DOWNLOADING` in turn; all three have the same result code and the message "wait and try again".
  - Extra condition for (a): when the fake bus gives the extension state as `UNINSTALLED`, the result is (a).
  - For an unknown state: the fake bus gives the extension state as `42`; the result is none of a–h, the CLI message contains `42` and the daemon keeps running.
  - For a state that cannot be read: the fake bus answers the `Preppy1` call with `UnknownMethod` and the state query (`GetExtensionInfo`) with `org.freedesktop.DBus.Error.Failed` and the text `PREPPY-TEST-QUERY-ERROR`; the result is none of a–h and is the same general error result as for an unknown state, the CLI message contains `org.freedesktop.DBus.Error.Failed` and `PREPPY-TEST-QUERY-ERROR`, and the daemon keeps running.
- **AC-110a** (FR-110)
  - Given: the daemon is running.
  - When: `busctl --user status io.github.bakiatmaca.Preppy` and introspection are run.
  - Then: the owner of the name is the preppyd process.
  - And: the `io.github.bakiatmaca.Preppy1` interface has `Version` (`u`).
- **AC-110b** (FR-110)
  - Given: a fake daemon publishes only the `…Preppy2` interface.
  - When: the CLI runs a command.
  - Then: the CLI exits with a non-zero code and the message mentions the version mismatch.
- **AC-111** (FR-111)
  - Given: the daemon's D-Bus code is written.
  - When: `go list -m all` is run.
  - Then: the output contains `github.com/godbus/dbus/v5` and no other D-Bus library.
- **AC-112a** (FR-112)
  - Given: `docs/protocol.md` is written.
  - When: it is compared with the field table.
  - Then: an "absent" value is defined for every field of the table.
  - And: every "absent" value is outside the set of valid values of its field.
- **AC-112b** (FR-112)
  - Given: there is a window in the nested shell whose `transient_for`, `gtk_application_id` or `workspace` is null. Example: on a Nautilus dialog `gtk_application_id` is null (Spike 03b).
  - When: `GetWindows` is called.
  - Then: the call succeeds and those fields carry the "absent" value from `docs/protocol.md`.
- **AC-113** (FR-113)
  - Given: in the nested shell there is a monitor with a scale other than 1 (e.g. with `--virtual-monitor`) and a window on that monitor. The `get_frame_rect()` value of the same window was read in the same shell with a test helper (e.g. a log line).
  - When: `GetWindows` is called.
  - Then: `frame_rect` in the reply is exactly equal to the x, y, w and h components of `get_frame_rect()` (unconverted).

## Open questions

There are no open questions at the moment. The earlier OQ-1 (development path) went into FR-102 and L-2, and OQ-2 (`frame_rect` unit) into FR-113 and To verify.

## To verify

Verified items give their source. Items that could not be verified are marked "to verify: <method>". Checked on 2026-12-14.

### Rule for the extension interface name (FR-101)

- **gjs.guide review guidelines** ([review-guidelines.html](https://gjs.guide/extensions/review-guidelines/review-guidelines.html)): there is **no** rule for the D-Bus interface name, bus name or object path. The only naming rules are: the GSettings schema id must start with `org.gnome.shell.extensions` and the schema path with `/org/gnome/shell/extensions`; `gnome.org` must not be used as a namespace.
- **gjs.guide D-Bus guide** ([guides/gio/dbus.html](https://gjs.guide/guides/gio/dbus.html)): there is **no** prefix rule specific to extensions. There is only the general rule: a reverse-DNS well-known name, with the interface/object path based on that name.
- **EGO review practice:** the rule **exists, but is not written down.**
  - [extensions.gnome.org/review/68533](https://extensions.gnome.org/review/68533): JustPerfection, rejected, 17 February 2026: "D-Bus interface name should start with `org.gnome.Shell.Extensions`." The reviewer links to the D-Bus guide as the reason, but the guide has no such rule.
  - [review/65417](https://extensions.gnome.org/review/65417) shows a similar comment in a search summary; the page was not opened and read directly.
  - Conclusion: `org.gnome.Shell.Extensions.Preppy1` follows this practice. That the name `org.gnome.Shell.Extensions` on its own is GNOME's own service, and so a suffix is needed, comes from the search summary; it was not checked in the source.
- **to verify:** whether the prefix applies to the interface name, the object path, or both. Method: the reviewer's comment on the first EGO submission, or a question in the EGO Matrix/Discourse channel.

### The sender's pid in GJS (FR-102)

- **gnome-shell 51.1's `checkInvocation` does not use the pid.** Source: `js/misc/util.js` L344-L413, `DBusSenderChecker`.
  - It compares the unique name from `invocation.get_sender()` with the owners of the well-known names in the allow list, watched with `Gio.DBus.watch_name`.
  - It skips the check when `global.context.unsafe_mode` is on.
  - On rejection it throws `Gio.DBusError.ACCESS_DENIED`.
  - Introspect uses it: `js/misc/introspect.js` L51 (allow list: only two portals), L141 (`GetWindowsAsync`).
  - Conclusion: the pid → `exe` method of FR-102 **differs** from the pattern in the shell. A name-based check does not suit preppy, because any process of the same user can take the name `io.github.bakiatmaca.Preppy` before the daemon does.
- **Example of getting the pid in gnome-shell 51.1:** `js/dbusServices/notifications/notificationDaemon.js` L149-L163, `_getSenderPid(sender)`. The example does `Gio.DBus.session.call('org.freedesktop.DBus', '/', 'org.freedesktop.DBus', 'GetConnectionUnixProcessID', ...)` → `(u)`. FR-102 step 1 uses this method.
- **Works in GJS outside the shell (VM, gjs 1.90.2, read only):**
  - `GLib.file_read_link("/proc/self/exe")` → `/usr/bin/gjs-console`;
  - `Gio.DBus.session.call_sync(... GetConnectionUnixProcessID ...)` returned the pid for its own unique name;
  - `GLib.file_get_contents("/proc/<pid>/stat")` could be read.
- **The owner of the name `org.gnome.Shell` is the gnome-shell main process.** Observed read only on the VM: `GetConnectionUnixProcessID s org.gnome.Shell` → pid 56658, `/proc/56658/exe` = `/usr/bin/gnome-shell`. `GetConnectionCredentials` also returns `ProcessFD` (L-1).
- **to verify:** that the same GJS calls also work **inside** the gnome-shell process, from an extension and from a D-Bus method handler. A synchronous bus call inside a handler blocks the main loop; so an asynchronous call may be needed. Method: a trial extension in the nested headless shell (K11).
- **to verify:** that the extension can publish with `Gio.DBusExportedObject.export` on the shell connection and that the interface is visible through the `org.gnome.Shell` destination (FR-101). Method: nested shell + `gdbus introspect` (AC-101).
- **to verify:** where in the source the name `org.gnome.Shell` is acquired. `src/main.c` L35 only defines the `SHELL_DBUS_SERVICE` constant. Method: read the `own_name`/`request_name` call in `main.c` where this constant is used.
- **to verify:** the extension reading its own `(pid, starttime)` (FR-105). Possible ways: `/proc/self/stat` or `Gio.Credentials`. Method: a trial extension in the nested shell.

### Unit of `frame_rect` (FR-113)

- **An observation, not a verification:** in Spike 03b, `{0,32,1536,740}` was read for a maximized window on a 1536×772@1.25 logical monitor. The value looks consistent with logical pixels in global coordinates, but it is a single observation on a single monitor (origin 0,0).
- **to verify (in the design phase):** the unit (logical / physical) and origin (global / relative to the monitor) of mutter's `get_frame_rect()` value.
  - Method: in the main session, the same window is maximized at scale 1.25 and at 1.0. In both cases `frame_rect` is compared with the logical monitor rectangle in `DisplayConfig.GetCurrentState`.
  - Changing the scale and using the extension in the main session change the VM state; approval is asked first.
  - To tell whether the origin is global, a monitor other than (0,0) is needed. Two `--virtual-monitor`s in the nested shell can be used for this.
  - The result is written into `docs/design.md` after the measurement (passed to the user as a suggestion).

### Environment variable for the development path (FR-102, L-2)

- **to verify:** does gnome-shell in the main session get its environment from the systemd user manager, and does a variable given with `systemctl --user set-environment` reach only the shell of the next login, not the running shell? This is the "requires logging out and back in" assumption in the rationale of FR-102.
  - Method: on the VM, compare `/proc/<shell pid>/environ` and `systemctl --user show-environment` read only.
  - A trial with `set-environment` changes the VM state; approval is asked first.
- **to verify:** that the extension can read the environment of the gnome-shell process with `GLib.getenv`.
  - Method: the nested shell (K11) is started with the variable and a trial extension logs the value.
