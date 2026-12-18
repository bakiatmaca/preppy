# Security and privacy audit: preppy-shell-extension

> **Follow-up (2026-12-16):** the status of each finding (fixed, partly fixed, open) is in `preppy/SECURITY_FIXES.md`.
>
> **Second audit (2026-12-18):** regression check and new findings F-15, F-16, K-01, K-02: see "Second audit" at the end of this file.

Date: 2026-12-16. Scope: `metadata.json`, `extension.js`, `callerCheck.js`, `placement.js`,
`placeWindow.js`, `Makefile` (repository state at the time of the audit, HEAD `42938ed`).
The daemon was read only where the boundary needed it. Method: static reading only. Nothing was run,
nothing was tested on the VM, and no code was changed. The gnome-shell 51.1 and mutter 51.2 sources
cited below are the local copies in the spikes scratchpad
(`.../scratchpad/src-shell/gnome-shell-51.1`, `.../scratchpad/src-mutter/mutter-51.2`).

Confidence labels:
- **CONFIRMED**: shown directly by the cited code.
- **PLAUSIBLE**: follows from the code and from documented kernel, D-Bus or mutter behaviour, but was not reproduced.

## Summary

The extension is small and mostly careful. It reads no window titles, no `/proc/<pid>/cmdline`,
`environ` or `cwd`. It owns no bus name, emits no signals, writes no files and uses no GSettings. It
is not active on the lock screen: `session-modes` is absent, so the default is `['user']`.
`disable()` cancels the PlaceWindow waits it tracks.

The main weakness is the boundary. The only access control is a pid to `/proc/<pid>/exe` path
comparison. Two easy techniques can probably bypass it from any unsandboxed process of the same
user: exec after connect (F-01) and a mount-namespace path (F-02). The proposed pidfd fix (spec L-1)
would not close either one. On the daemon side, `org.gnome.Shell` is owned with `ALLOW_REPLACEMENT`
and its owner is not verified, so the daemon can be pointed at an impostor (F-03). The daemon
forwards the PlaceWindow `workspace` value from `recording.json` with no upper bound, and the
extension then appends workspaces in a loop on the compositor thread (F-04). On privacy, every window
is forwarded with its pid and no exclusion of sensitive windows (F-05). The monitor serial number is
also sent for every window (F-07).

Count: Critical 0, High 0, Medium 5, Low 5, Info 4.

| ID | Severity | Category | Title | file:line |
|---|---|---|---|---|
| F-01 | Medium | Vulnerability | Caller check bypass by "connect, then exec the allow-listed binary" | extension.js:92-115 |
| F-02 | Medium | Vulnerability | Caller check bypass because the `/proc/<pid>/exe` path depends on the mount namespace (user namespace, containers) | extension.js:107-113, callerCheck.js:9,20-26 |
| F-03 | Medium | Vulnerability | `org.gnome.Shell` can be taken over (ALLOW_REPLACEMENT) and the daemon does not verify the owner | gnome-shell src/main.c:116; preppy internal/shellclient/client.go:21 |
| F-04 | Medium | Vulnerability | Unbounded `workspace` in PlaceWindow: append loop on the compositor main thread | placeWindow.js:131-135, placement.js:41 |
| F-05 | Medium | Privacy | No exclusion of private-by-nature windows; all windows, including override-redirect ones, are returned with their pid | extension.js:149-178, 183-199 |
| F-06 | Low | Vulnerability | In-flight calls survive `disable()`, which runs on lock: windows can be placed or activated after the screen locks | extension.js:212-274, 288-295 |
| F-07 | Low | Privacy | Monitor serial number (hardware identifier) is sent with every window record | extension.js:165-168 |
| F-08 | Low | Vulnerability / Privacy | Any session-bus client can make the shell write a journal line with no rate limit (log flooding; caller exe, pid) | extension.js:219-221, 247-249 |
| F-09 | Low | Vulnerability | Development allow-list entry `PREPPY_DEV_DAEMON` is active in production code | extension.js:111-113, callerCheck.js:25 |
| F-10 | Low | Vulnerability | PlaceWindow accepts any window (override-redirect, DESKTOP, DOCK) and unbounded `rect` values | placeWindow.js:51-53, 141-156; placement.js:45-47 |
| F-11 | Info | Privacy | Test hook `PREPPY_TEST_LOG_RECTS` in shipped code logs all window ids and geometry | extension.js:192-197 |
| F-12 | Info | Privacy | `wm_class` is "for diagnosis only" but is sent for every window and stored by the daemon | extension.js:160 |
| F-13 | Info | Privacy | `Version` and introspection are readable by any client (presence fingerprint) | extension.js:45, 79, 208-210 |
| F-14 | Info | Privacy | `make dist` archive ships `AGENTS.md` (development notes, VM host alias) | Makefile:41 |

---

## F-01: Caller check bypass by "connect, then exec the allow-listed binary"

**Severity:** Medium · **Category:** Vulnerability · **Confidence:** PLAUSIBLE (not reproduced)

**Description.** FR-102 identifies the caller by the pid that the bus daemon recorded **when the
connection was made**. The check is `GetConnectionUnixProcessID`, then `readlink /proc/<pid>/exe`.
After `execve()` the pid stays the same, but `/proc/<pid>/exe` changes to the new image. A D-Bus
connection socket can also be shared with another process through `fork()` before the exec, or
through `SCM_RIGHTS`.

**Exploit scenario.** An unsandboxed process P of the same user:
1. connects to the session bus and gets unique name `:1.N`, with pid P recorded;
2. forks a helper H, which inherits the connection fd;
3. execs `/usr/bin/preppyd` or `/usr/libexec/preppyd`;
4. once `/proc/P/exe` shows the preppyd path, H sends `SIGSTOP` to P, which freezes it with that exe;
5. sends `GetWindows` and `PlaceWindow` through the inherited socket as `:1.N`.

Every check then passes (`exe == /usr/libexec/preppyd`). The attacker can list every window (app id,
pid, geometry, focus, workspace, monitor). It can also move, minimize, fullscreen, make-above or
**activate** any window. `activate()` uses a real roundtrip timestamp (placeWindow.js:126, 172), so
focus-stealing prevention does not stop it. On Wayland a normal client cannot do any of this. Focus
stealing can send the user's typing to another window.

The spec accepts same-user weakness (L-2). L-2 also says the purpose is "to keep a random
application from reading window data easily", and this technique is easy and needs no logout. The
lasting fix proposed in L-1 (pidfd via `GetConnectionCredentials.ProcessFD`) does **not** help: a
pidfd still points to the same process after `execve()`.

**Evidence.**
```js
// extension.js:97-113
const reply = await Gio.DBus.session.call('org.freedesktop.DBus',
    '/org/freedesktop/DBus', 'org.freedesktop.DBus', 'GetConnectionUnixProcessID', ...
...
exe = trimDeleted(GLib.file_read_link(`/proc/${pid}/exe`));
...
if (!isAllowed(exe, GLib.getenv('PREPPY_DEV_DAEMON')))
```

**Fix suggestion.** No pid or exe check can separate two processes of the same uid. The options
reduce the risk without removing it:
- Also require that the caller's unique name is the current owner of
  `io.github.bakiatmaca.Preppy` (`GetNameOwner`). This forces the attacker to take the daemon's name,
  which breaks the real daemon and is visible.
- Check that `/proc/<pid>/cgroup` is the `preppyd` systemd user unit, if the daemon runs as one.
- Reject a caller whose process is stopped (`State: T` in `/proc/<pid>/status`).
- Update spec L-1 and L-2 so that they name this technique and do not present pidfd as the fix.

Changing FR-102 is a protocol and spec change, so ask the user first (AGENTS.md).

---

## F-02: Caller check bypass because the exe path depends on the mount namespace

**Severity:** Medium · **Category:** Vulnerability · **Confidence:** PLAUSIBLE (not reproduced)

**Description.** `readlink(/proc/<pid>/exe)` returns a path string. For a process in another mount
namespace, the kernel (`d_path`) returns the path **as seen inside that namespace**, without an
"unreachable" marker. The allow list compares only the string (callerCheck.js:20-26: "No
normalisation ... no symlink handling"). It never checks which file the string refers to.

**Exploit scenario.** On Fedora, unprivileged user namespaces are available by default. Any process
of the user can run
`unshare -rm sh -c 'mount --bind ./evil /usr/libexec/preppyd && exec /usr/libexec/preppyd'`.
The fixed path must exist to bind over it; if preppyd is not installed, the attacker can mount a
tmpfs over `/usr/libexec` instead. gnome-shell then reads `/proc/<pid>/exe` as
`/usr/libexec/preppyd` and allows the call. The same applies to toolbox, distrobox and podman
containers, where the user can write `/usr/bin` inside the container and the container shares the
session bus. This does not need logout, `environment.d` or a user-writable preppyd, which are the
only examples in L-2.

Flatpak apps behind `xdg-dbus-proxy` appear as the proxy's pid and are denied (see "Checked, nothing
found"). A Flatpak with `--socket=session-bus` whose runtime contains such a path would also pass.
That case is theoretical.

**Evidence.**
```js
// callerCheck.js:9, 20-26
export const FIXED_PATHS = Object.freeze(['/usr/bin/preppyd', '/usr/libexec/preppyd']);
// True when exe is exactly one of FIXED_PATHS ... No normalisation: no trailing-slash, case, "//" or symlink handling.
export function isAllowed(exe, devPath) { ... if (FIXED_PATHS.includes(exe)) return true; ...
```

**Fix suggestion.** Compare file identity instead of the path string. Stat the file
`/proc/<pid>/exe` points to (`Gio.File.new_for_path('/proc/<pid>/exe').query_info('unix::device,unix::inode', NONE)`,
which follows the magic link to the real inode). Compare it with a stat of `/usr/libexec/preppyd`
done in the shell's own namespace. Optionally also require `unix::uid == 0` (root-owned binary). A
bind-mounted or container binary then has a different device and inode and fails. This does not
fix F-01. The change is in FR-102 / protocol §2.2, so ask the user first.

---

## F-03: `org.gnome.Shell` can be taken over and the daemon does not verify the owner

**Severity:** Medium · **Category:** Vulnerability (boundary; mostly daemon side) · **Confidence:**
ALLOW_REPLACEMENT is CONFIRMED in the source; that the takeover works and its effect are PLAUSIBLE

**Description.** The extension owns no name; the daemon reaches it through `org.gnome.Shell`
(protocol §1). gnome-shell 51.1 requests that name with `G_BUS_NAME_OWNER_FLAGS_ALLOW_REPLACEMENT`.
Under the D-Bus spec, another client can then take it with `RequestName(..., REPLACE_EXISTING)`. No
`NameLost` handler was found in `src/main.c`. The daemon uses the well-known name and does not check
its owner: there is no `GetConnectionUnixProcessID` or exe check anywhere under `internal/` or
`cmd/`. The shell identity `(pid, starttime)` it uses to detect a restart comes **from the reply
itself** (protocol §2.3), so an impostor supplies it too.

**Exploit scenario.** A same-user process takes `org.gnome.Shell` and implements `Preppy1` and the
`org.gnome.Shell.Extensions` methods. The daemon then:
- sends it every `PlaceWindow` placement (monitor connectors, rects, workspaces of the restored apps);
- accepts fake `GetWindows` data, including arbitrary `pid` and `app_id` values. Per design.md:92
  the daemon then reads `/proc/<pid>` context (argv, cwd, allowlisted env) for pids the attacker
  chose and stores it in `recording.json`, and restore later acts on attacker-chosen app ids.

Real gnome-shell keeps running but loses its well-known name, which breaks other
`org.gnome.Shell` clients. The attack is therefore noisy, but it needs no privileges.

**Evidence.**
```c
/* gnome-shell-51.1/src/main.c:116-121 */
request_name_flags = G_BUS_NAME_OWNER_FLAGS_ALLOW_REPLACEMENT;
shell_dbus_acquire_name (bus, request_name_flags, &request_name_result, SHELL_DBUS_SERVICE, TRUE);
```
```go
// preppy internal/shellclient/client.go:21
ShellBusName = "org.gnome.Shell"
```

**Fix suggestion (daemon side, for the daemon auditor).** Before each Start, Stop or Restore step,
resolve the owner with `GetNameOwner("org.gnome.Shell")`. Get its pid with
`GetConnectionUnixProcessID` and check that `/proc/<pid>/exe` is `/usr/bin/gnome-shell`, by inode as
in F-02. Check that the pid equals the `shell.pid` in the `GetWindows` reply. Then send the calls to
the **unique name**, not the well-known one.

---

## F-04: Unbounded `workspace` in PlaceWindow: append loop on the compositor main thread

**Severity:** Medium · **Category:** Vulnerability (DoS) · **Confidence:** missing bound CONFIRMED;
that the shell hangs is PLAUSIBLE

**Description.** `parsePlacement` only requires `workspace >= 0`. `placeWindow` then appends new
workspaces one by one until the index exists. This runs synchronously on gnome-shell's main thread.
mutter 51.2 has no workspace limit: `meta_workspace_new` (workspace.c:211-223) never refuses, and
`meta_workspace_manager_append_new_workspace` (meta-workspace-manager.c:374-399) emits
`workspace-added` and calls `g_list_length` on each append. With fixed workspaces it also writes the
`num-workspaces` preference.

**Exploit scenario.** `workspace = 2147483647` gives about 2^31 appends, O(n²) list walks and a
signal per workspace into gnome-shell JS. The compositor then freezes or runs out of memory, and the
whole Wayland session dies. The source can be:
- a corrupted or edited `~/.config/preppy/recording.json`. The daemon passes `Workspace` (`int32`)
  through with only `>= 0` (preppy internal/daemon/restorer.go:429-431, internal/restore/plan.go:181-182);
- any caller that passes the caller check (F-01, F-02).

Values such as 500 do not hang but still leave hundreds of workspaces.

**Evidence.**
```js
// placement.js:41
if ('workspace' in placement && !(Number.isInteger(placement.workspace) && placement.workspace >= 0))
// placeWindow.js:132-134
while (wm.get_n_workspaces() <= p.workspace)
    wm.append_new_workspace(false, now());
win.change_workspace_by_index(p.workspace, false);
```

**Fix suggestion.** Reject `workspace` above a small cap with `InvalidArgs`. Examples: 36, the
GSettings range of `num-workspaces`, or `get_n_workspaces() + N`. Add the same cap in the daemon when
it reads `recording.json`. Stating the cap in protocol §2.6 is a contract change, so ask the user.

---

## F-05: No exclusion of private-by-nature windows; all windows are returned with their pid

**Severity:** Medium · **Category:** Privacy · **Confidence:** CONFIRMED (no exclusion exists in
the extension or the daemon; effects on specific apps are PLAUSIBLE)

**Description.** `GetWindows` returns every window from `list_all_windows()`. That includes
override-redirect windows such as menus and tooltips (extension.js:21), password-manager windows,
private or incognito browser windows, and polkit or keyring prompts if they are client windows. Each
record carries `pid`, `app_id`, `sandboxed_app_id`, `wm_class`, geometry, workspace, focus and
stacking order. FR-104 requires this ("unfiltered"); the K10 filter runs in the daemon. No
denylist, private-window detection or user opt-out was found in either repository: grep for
keepass, bitwarden, incognito, `--private` and exclude in `internal/` gave no hits. Titles are
correctly excluded (FR-106).

**Leak scenario.** The user records while KeePassXC (`keepassxc ~/vault.kdbx`) and a Firefox private
window (`firefox --private-window https://…`) are open. Both are NORMAL windows, so they pass K10.
The extension provides their pids. The daemon then reads `/proc/<pid>` argv, cwd and env
(design.md:92) and writes them to `recording.json`. Masking (design.md:109) targets secrets. It
probably does not cover the vault path or the fact that a private session with a given URL existed.
The extension is the only component that can tell some of these windows apart, so the extension is
where an exclusion would have to begin.

**Evidence.**
```js
// extension.js:185, 190
const windows = display.list_all_windows();
const records = windows.map(w => windowRecord(w, stacking.get(w), tracker));
// extension.js:156
pid: v('u', win.get_pid()),
```

**Fix suggestion.** Options, in order of how little they change:
1. In the daemon: a user-configurable app-id denylist, with defaults for known password managers.
   Do not record argv for those.
2. In the daemon: drop `--private-window`, `--incognito` and similar argv patterns, or the whole
   entry.
3. In the extension: skip override-redirect windows (`win.is_override_redirect()`), which the
   daemon never records.

Options 1 and 2 need no contract change. Option 3 and any extension-side denylist change FR-104,
so ask the user.

---

## F-06: In-flight calls survive `disable()`, which runs on lock

**Severity:** Low · **Category:** Vulnerability (cleanup / lock-screen) · **Confidence:** the code
path is CONFIRMED; the timing window is PLAUSIBLE

**Description.** `disable()` cancels only the waits already in `this._impl.pending`. The extension
has no `unlock-dialog` mode, so gnome-shell calls `disable()` on every screen lock (design.md:294).
A `GetWindowsAsync` or `PlaceWindowAsync` that is waiting in `await callerDenied(...)` at that moment
is not tracked anywhere. When the await resolves, it keeps running against the detached `Preppy1`
object:
- `GetWindows` reads and returns all windows after the extension has been disabled;
- `PlaceWindow` runs `placeWindow()`. If the window is not shown yet, it adds a new 5 s timer and
  four signal handlers to the old `pending` set. `disable()` has already run, so nothing cancels
  them.
- The window is then moved, its workspace changed or **activated** while the screen is locked.

**Evidence.**
```js
// extension.js:243, 262
reason = await callerDenied(invocation.get_sender());
...
const notApplied = await placeWindow(id, params.get_child_value(2), this.pending);
// extension.js:288-292
disable() {
    for (const cancel of [...(this._impl?.pending ?? [])])
        cancel();
    this._impl = null;
```

**Fix suggestion.** Give `Preppy1` a `_disabled` flag that `disable()` sets. Check it after every
`await`, and before `placeWindow` and `waitShown` add anything; if it is set, return
`org.freedesktop.DBus.Error.Failed` ("extension disabled"). Optionally pass a `Gio.Cancellable` to
the `GetConnectionUnixProcessID` call and cancel it in `disable()`.

---

## F-07: Monitor serial number is sent with every window record

**Severity:** Low · **Category:** Privacy · **Confidence:** CONFIRMED

**Description.** The `monitor` field is `(connector, vendor, product, serial)` for every window.
The EDID serial is a stable hardware identifier. Through the daemon it ends up in `recording.json`
(preppy internal/record/normalize.go:30-35) and works as a device fingerprint if the file is shared,
for example in a bug report. The protocol spec lists "monitor topology and raw EDID" as **out of
scope** for the extension, because the daemon can read them from `org.gnome.Mutter.DisplayConfig`.
The daemon does use the serial to match monitors (internal/restore/plan.go:408).

**Evidence.**
```js
// extension.js:165-168
? v('(ssss)', [mon.get_connector() ?? '', mon.get_vendor() ?? '',
    mon.get_product() ?? '', mon.get_serial() ?? ''])
```

**Fix suggestion.** Send only the connector per window, and let the daemon resolve
vendor/product/serial once from DisplayConfig. Alternatively, store a salted hash of the serial in
`recording.json` instead of the clear value. Removing the field is an incompatible protocol change
(§4), so ask the user.

---

## F-08: Unauthenticated callers can make the shell write journal lines (log flooding)

**Severity:** Low · **Category:** Vulnerability / Privacy · **Confidence:** CONFIRMED (the log line
appears in `logs/nested-*.log`: `[Preppy] caller denied: exe not allowed: /usr/bin/gdbus (pid 20367, :1.41)`)

**Description.** Any session-bus client can call `GetWindows` or `PlaceWindow`. Each denied call
costs gnome-shell an async bus roundtrip and a readlink, and writes one MESSAGE-level journal line
with the caller's exe path, pid and unique name. There is no rate limit or deduplication. A loop of
denied calls fills the user journal. The cost of each call is small, but it runs on the compositor
thread. The exe path can include a home directory or user name, so the log contains information
about other software.

**Evidence.**
```js
// extension.js:219-221 (same at 247-249)
if (reason !== null) {
    this._logger.log(`caller denied: ${reason}`);
    invocation.return_dbus_error(ACCESS_DENIED, 'caller is not allowed');
```

**Fix suggestion.** Log a denial at most once per sender, or once per N seconds. Use
`this._logger.debug` for repeated ones. The D-Bus reply is already generic and leaks no data.

---

## F-09: Development allow-list entry `PREPPY_DEV_DAEMON` is active in production code

**Severity:** Low · **Category:** Vulnerability · **Confidence:** CONFIRMED (accepted in spec L-2)

**Description.** The production extension trusts any binary named by `PREPPY_DEV_DAEMON` in the
shell's environment. Design K14 tells developers to set it through `~/.config/environment.d/` and to
point it at a user-writable binary. Any process of the user can then:
- replace that binary;
- or run `systemctl --user set-environment PREPPY_DEV_DAEMON=/path/evil`, which takes effect at the
  next login.

Packaging T-411 also observed that removing the variable may not take effect while another session
keeps the user manager alive.

**Evidence.**
```js
// extension.js:111-113
// Read on every call from the shell's own environment; no GSettings (FR-102).
if (!isAllowed(exe, GLib.getenv('PREPPY_DEV_DAEMON')))
```

**Fix suggestion.** Ignore `PREPPY_DEV_DAEMON` unless the shell runs nested or in a test
environment, for example when `global.context` reports a nested or headless backend. Or require the
named file to be root-owned and not writable by the user. Log a warning at `enable()` when the
variable is set, so a leftover is visible. Ask the user first, because FR-102 defines this.

---

## F-10: PlaceWindow accepts any window and unbounded `rect` values

**Severity:** Low · **Category:** Vulnerability · **Confidence:** PLAUSIBLE

**Description.** `findWindow` searches all windows, including override-redirect, DESKTOP, DOCK and
other apps' dialogs. Most mutter calls guard against override-redirect windows only with
`g_return_if_fail`, which logs a CRITICAL and does nothing: window.c:2747 (minimize), 4044
(activate), 4624 (move_frame), 4724 (move_resize_frame). `meta_window_move_to_monitor`
(window.c:4793-4799) has no override-redirect guard. With `G_DEBUG=fatal-criticals` these calls
abort the shell. `rect` values are any 32-bit integers. `origin + x` can go beyond int32 before it
reaches `move_frame`, and huge `w`/`h` are passed to the client. How GJS converts an out-of-range
number to `gint` was not verified.

**Evidence.**
```js
// placeWindow.js:51-53
function findWindow(id) {
    return global.display.list_all_windows().find(w => String(w.get_id()) === id) ?? null;
}
// placement.js:45-47: rect only checked to be four integers
```

**Fix suggestion.** In `placeWindow`, treat `win.is_override_redirect()` and non-NORMAL/DIALOG
window types as `WindowNotFound` (or `InvalidArgs`). Clamp or reject `rect` values outside a sane
range, for example ±32768 logical pixels.

---

## F-11: Test hook `PREPPY_TEST_LOG_RECTS` in shipped code

**Severity:** Info · **Category:** Privacy · **Confidence:** CONFIRMED

**Description.** When the shell environment has `PREPPY_TEST_LOG_RECTS` set, every `GetWindows`
writes the id and geometry of every window to the journal. Only the environment variable gates it.
It does not log titles or app ids, but it is test code in the production path.

**Evidence.**
```js
// extension.js:192-197
if (GLib.getenv('PREPPY_TEST_LOG_RECTS')) {
    for (const w of windows) { ... log(`test rect id=${w.get_id()} get_frame_rect=...`);
```

**Fix suggestion.** Keep the test hook out of the installed files, or put it behind the same
nested-only condition as in F-09.

---

## F-12: `wm_class` is "for diagnosis only" but is sent for every window and stored

**Severity:** Info · **Category:** Privacy · **Confidence:** CONFIRMED

**Description.** Protocol §2.3 says `wm_class` is "for diagnosis only; never used as an identity".
The extension still sends it for every window, and the daemon stores it in `recording.json`
(preppy internal/record/normalize.go:80). This is a data-minimization gap rather than a leak.

**Evidence.** `extension.js:160  wm_class: str(win.get_wm_class()),`

**Fix suggestion.** On the daemon side, do not store `wm_class` in `recording.json`, or store it
only in a debug dump. The extension field is part of the contract. Removing it needs a new major
version, so ask the user.

---

## F-13: `Version` and introspection are readable by any client

**Severity:** Info · **Category:** Privacy · **Confidence:** CONFIRMED (by design, FR-103)

**Description.** Any session-bus client, including a Flatpak with `--talk-name=org.gnome.Shell`,
can introspect `/org/gnome/Shell/Extensions/Preppy` and read `Version`. That reveals that Preppy is
installed and which version. GJS gives the property getter no invocation, so this cannot be
restricted there (extension.js:16).

**Evidence.** `extension.js:45  The Version property is readable by anyone.` and `extension.js:208-210 get Version()`.

**Fix suggestion.** None needed; this is accepted by the spec. Mention it in user documentation.

---

## F-14: `make dist` archive ships `AGENTS.md`

**Severity:** Info · **Category:** Privacy · **Confidence:** CONFIRMED

**Description.** `DIST_EXCLUDE` removes `tests/`, `tools/` and `logs/` but not `AGENTS.md`. The
existing `preppy-shell-extension-0.1.0.tar.gz` contains it. The file holds internal development
notes and the test-VM host alias (`ssh preppy-vm`). There is no secret in it, but it does not belong
in a release archive. `make install` installs only the runtime files (Makefile:20), so the
installed extension is not affected.

**Evidence.** `Makefile:41  DIST_EXCLUDE := ^(tests|tools|logs|\.claude)/|^\.gitignore$$`

**Fix suggestion.** Add `^AGENTS\.md$` to `DIST_EXCLUDE`, or keep it if the source archive is meant
for developers.

---

## Checked, nothing found

- **Titles, cmdline, environ, cwd:** the extension reads none of them. There is no `get_title`, no
  `/proc/<pid>/cmdline`, `environ` or `cwd` access. The only `/proc` reads are `/proc/<caller>/exe`
  (extension.js:107) and `/proc/self/stat` (extension.js:134). `/proc` context is read by the daemon
  (out of scope; see F-05). CONFIRMED.
- **Record keys:** exactly the 20 keys of protocol §2.3, with no extra fields (extension.js:153-177).
  CONFIRMED.
- **Lock screen:** `metadata.json` has no `session-modes`. gnome-shell 51.1 defaults it to `['user']`
  (js/ui/extensionSystem.js:396), so the extension is disabled and its object unexported while
  locked. design.md:294 records the observation (T-415). The only exception is F-06. CONFIRMED.
- **D-Bus surface:** only `GetWindows`, `PlaceWindow` and a read-only `Version`. There are no
  signals, and `PropertiesChanged` is never emitted. No bus name is owned (extension.js:281,
  `export` on `Gio.DBus.session` only). The only outgoing call goes to `org.freedesktop.DBus`. The
  denied reply is a generic `AccessDenied` with no data (extension.js:221, 249). CONFIRMED.
- **Unauthenticated error paths:** `ShellChanged`, `InvalidArgs`, `WindowNotFound` and similar
  messages are reached only after the caller check (extension.js:240-273). CONFIRMED.
- **Sandboxed callers:** a Flatpak app behind `xdg-dbus-proxy` reaches the bus through the proxy's
  connection, so the reported pid is the proxy's and the exe check fails. PLAUSIBLE (default Flatpak
  behaviour; not tested).
- **Input typing:** PlaceWindow takes each value's type from the GVariant
  (`invocation.get_parameters()`, placeWindow.js:40-49). Known keys with the wrong type are rejected
  before any change (placement.js:32-38). Unknown keys are only echoed back. There is no `eval`, no
  subprocess and no launching in the extension: launch commands come from the daemon, which launches
  apps itself. CONFIRMED.
- **Monitor input:** a connector that is not connected is rejected (placeWindow.js:98-102, 113-117).
  CONFIRMED.
- **GSettings and files:** the extension has no settings schema, no GSettings use and writes no
  files. The test log hook is the only optional output (F-11). CONFIRMED.
- **Install permissions:** files are installed 0644 into a directory created by `install -d`, root
  owned under `/usr/share` (Makefile:31-32). Runtime files only (Makefile:20). CONFIRMED.
- **`disable()` cleanup for tracked waits:** each `waitShown` removes its GLib timeout and
  disconnects all four handlers on resolve, reject, timeout and cancel (placeWindow.js:61-70).
  `disable()` is synchronous, runs every cancel function and unexports the object
  (extension.js:288-295). No other timers, signal connections or main-loop sources exist.
  CONFIRMED (except F-06).
- **metadata.json:** `shell-version: ["51"]` only. There is no `settings-schema`, `session-modes` or
  `gettext-domain`. GNOME Shell extensions have no "permissions" key, so there is nothing to check
  there. CONFIRMED.
- **Logs:** apart from F-08 and F-11, the extension logs only `enable` and `disable` and
  error messages. The error messages contain no window data. CONFIRMED.

---

# Second audit (2026-12-18)

Scope: the extension at `dc0ccaf` (release 0.4.0) and the RPM packaging (`../preppy/packaging/preppy.spec`, `../preppy/data/*`). The audit was read-only: no ssh, and no files were changed.

Since the security fixes (`103669d`, before the monorepo merge), the only source change in the extension is `c51fb81` (extension v1.2). It adds the `gtk_window_object_path` key (`extension.js:213`) and sets `VERSION = 2`. `callerCheck.js`, `placement.js` and `placeWindow.js` are byte-identical to the audited fix state.

`tools/unit-test.sh` was **not run**: it needs the VM.

## Regression check

| ID | Result | Where |
|---|---|---|
| F-01 | Present. Name-owner check and not-stopped check. **Still bypassable, see F-15** | `callerCheck.js:53-60`, `extension.js:118-124,159-169` |
| F-02 | Present | `callerCheck.js:54-55`, `extension.js:119-120` |
| F-04 | Present (`MAX_WORKSPACE = 35`) | `placement.js:23,53-54` |
| F-05 | Present (override-redirect windows are filtered out) | `extension.js:242` |
| F-06 | Present (`disabled` flag, re-check after each await) | `extension.js:269,287-292,305,335,352-353,387-390`; `placeWindow.js:259-260` |
| F-08 | Present (once per sender, at most 64) | `extension.js:260,273-284` |
| F-09, F-11 | Present (honoured in a headless shell only) | `extension.js:115,137-139,249,376-380` |
| F-10 | Present | `placement.js:27,60-64,135-139`; `placeWindow.js:196-201,261` |
| F-14 | Present. Note: `SECURITY_FIXES.md` of `preppy` is shipped, see K-01 | `Makefile:42` |

The GUI never calls `org.gnome.Shell.Extensions.Preppy1`. It talks only to preppyd, so the extension's allowlist needs no GUI entry. The GUI does use GNOME Shell's public `org.gnome.Shell.Extensions` API: `GetExtensionInfo`, and `EnableExtension` after the user agrees in a dialog. This is the same as the CLI (design K18).

| ID | Severity | Title |
|---|---|---|
| F-15 | Low | The F-01 caller check can still be bypassed: own the daemon's name, then exec preppyd so that it blocks writing to a full pipe |
| F-16 | Info | The interface comment and protocol §2.1 still say `GetWindows` is "unfiltered" |
| K-01 | Info | `SECURITY_FIXES.md` is shipped in the preppy source archive and the SRPM (same as P-12 in the daemon report) |
| K-02 | Info | The shipped docs reveal development details: the `preppy-vm` alias and the VM's home path |

## F-15: Bypass of the F-01 caller check (Low, PLAUSIBLE)

**Description.** The F-01 fix rejects a borrowed connection in only two cases: the caller does not own `io.github.bakiatmaca.Preppy`, or the process is stopped (`T`/`t`). Nothing stops the attacker from owning the name itself while the real daemon is not running:
- preppyd is started on demand by D-Bus activation, so the name is free before the first use in a session;
- any same-user process can free it with `systemctl --user stop preppyd`.

A process that is blocked (state `S`), rather than stopped, passes the state check.

**Scenario.**
1. Process P connects to the session bus as connection C and requests the daemon's name on C.
2. P forks a helper H, which inherits C.
3. P execs `/usr/libexec/preppyd` with stderr on a pipe that is already full. preppyd writes to stderr, at the usage message (`main.go:49-51`) or at the failed `RequestName` (`main.go:54`), and blocks in state `S`.
4. H sends `GetWindows` or `PlaceWindow` on C.
5. Every check passes: the pid is P, the exe is the fixed path, the mount namespace is the same, the state is `S`, and C owns the name.

While the attacker holds the name, the real daemon cannot start. That makes the attack visible, but only when the user tries to use preppy.

**Fix suggestion.**
- Change F-01 in `SECURITY_FIXES.md` from "Fixed" to "Mitigated (partly)".
- Name this technique under "Known limitations" in protocol §2.2. That is a protocol change, so it needs the user's approval.
- Optional hardening: also require that the caller is the `MainPID` of `preppyd.service`, or that `/proc/<pid>/cgroup` ends in `/preppyd.service`. This raises the bar but is still not a boundary against the same user.

## F-16: "Unfiltered" in the interface comment (Info, CONFIRMED)

**Description.** `extension.js:53-54`, `docs/protocol.md:56-57,229` and the FR-104 row (`protocol.md:552`) still say that `GetWindows` is "unfiltered". Since the F-05 fix, override-redirect windows are left out. Any bus client can read the comment, because it is part of the introspection data. This is a documentation inconsistency only.

**Fix suggestion.** Change the wording to "all windows except override-redirect". This is protocol §2.1, so ask the user first.

## K-01: `SECURITY_FIXES.md` in the source archive (Info, CONFIRMED)

**Description.**
- `DIST_EXCLUDE` in `../preppy/Makefile:86` matches only `SECURITY_AUDIT_[A-Z]+\.md`.
- So `preppy-0.4.0.tar.gz`, and the SRPM built from it, contain `SECURITY_FIXES.md`.
- The binary RPM does not: `%doc` is only `README.md`.

**Fix suggestion.** Use `SECURITY_[A-Z_]+\.md` in all three Makefiles.

## K-02: Development details in shipped docs (Info, CONFIRMED)

**Description.** These files are packed into the source archive and contain development details:
- `INSTALL.md`, which describes the build workflow from the development machine to the VM, including `scp … preppy-vm:`;
- `docs/protocol.md`, which uses `ssh preppy-vm` and the VM home path `/home/<vm-user>/…`.

Nothing in them is sensitive.

**Fix suggestion.** Optional: replace the alias and the path with placeholders, or accept it.

## Checked, nothing found (packaging)

- **Modes:** binaries 0755, data files 0644. No setuid files, no `%attr`, no `%config`, nothing outside `/usr`.
- **Scriptlets:** `%post` only prints a notice (`preppy.spec:83-94`). There is no other scriptlet. Nothing runs on user data, and nothing enables the extension (FR-404).
- **D-Bus service and systemd user unit:**
  - `Exec=` and `ExecStart=` are absolute paths.
  - There is no `Environment=` and no `[Install]` section.
  - `SystemdService=` matches the bus name.
- **Test hooks:** in an installed real session, `PREPPY_DEV_DAEMON` and `PREPPY_TEST_LOG_RECTS` are not honoured, because the shell is not headless. The daemon is built without the `devtools` tag.
- **What reaches the RPM:** `tests/` and `tools/` are not shipped. `make install` installs only the listed files, and the archives exclude `tests/`, `tools/`, `logs/` and `AGENTS.md`.
- **`gtk_window_object_path`:**
  - Its type is checked (`s`), and it is sent only after the caller check.
  - The value is the application's own D-Bus object path and holds no user data.
  - The daemon uses it only for matching and does not write it to the recording.
