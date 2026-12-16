# Spike 03a · GNOME 51 Shell extension development loop

Related: `docs/whiteboard.md` → Components (Thin extension), K1, "To verify on the VM" (`gnome-shell --devkit`, `mutter-devel`). Earlier spike: `spikes/02-launch-paths/RESULT.md` (`Introspect.GetWindows` → `AccessDenied`, so the extension is required).
Date: 2026-12-14. Times are VM time. Before the spike the user took a VM snapshot.

## Question

1. How is an edit → load → read output → remove loop set up for a disposable Shell extension on GNOME 51 / Wayland?
2. How do two loops compare: (a) a nested session, (b) installation in the main session + logging out and back in? Comparison criteria: prerequisites, steps, duration, log source, which step the agent does over SSH and which the user does.
3. Are extensions disabled globally (gsettings)?

The window-side details (events, pid/AppID, monitor) are out of scope for this spike (→ 03b). The extension only writes the current window count to the log as a single line in the `enable()` and `disable()` calls.

## Result (summary)

| | |
|---|---|
| **Recommended loop** | **(a) nested, `--headless`, entirely over SSH** (`nested.sh headless`). A round takes 6-7 s and has no user step. It does not touch the main session: dconf, `~/.local/share` and open windows are not affected. When a visual check is needed, the same script runs in `devkit` mode. **(b) only for the final verification**: trying it once in a real session, with real windows. |
| **In (b) every edit requires logging out and back in** | The shell scans the user extension directory only at startup. The extension module is also imported only once. **Observed:** the code changed (`v2`), then disable/enable was done, but the log wrote the old text (`raw/b-edit-noreload.txt`). For a newly installed extension `gnome-extensions enable` → "does not exist" (`raw/b-prelogout.txt`). |
| **`--devkit` = headless shell + viewer** | In mutter 51.2 `--devkit` selects the headless backend. `mutter-devkit` is a separate viewer child process (with remote desktop + screencast). Without the viewer (`--headless`) the same shell runs without needing a package. |
| **`mutter-devel` is not needed** | The required package is **`mutter-devkit`** (`/usr/libexec/mutter-devkit`). The user installed it during the spike: `mutter-devkit-51.2-1.fc45`. |
| **Extensions are enabled globally** | `disable-user-extensions=false`, `allow-extension-installation=true`, `disable-extension-version-validation=false` (i.e. the `shell-version` field must have `"51"`). No setting needed to change. |
| **Isolation trap** | `dbus-run-session` separates only the session bus; dconf stays shared. An `enable` in the nested shell would write to the main session's `enabled-extensions` key. `GSETTINGS_BACKEND=memory` prevents this: after the spike the main keys had not changed. With `XDG_DATA_HOME` the extension and shell state files are redirected to the spike directory. |
| **Log** | `console.log` → GLib `MESSAGE` level, domain `GNOME Shell`. `getLogger()` adds `[<metadata.name>]` at the start of the line. In (a) the log is on the shell's stderr (the script writes it to a file). In (b) `journalctl --user -u org.gnome.Shell@user.service GLIB_DOMAIN="GNOME Shell"`. |

### Loop comparison

| | (a1) nested `--headless` | (a2) nested `--devkit` | (b) main session + logging out and back in |
|---|---|---|---|
| **Prerequisites** | None (gnome-shell 51.1, `dbus-run-session`, `gdbus` installed) | The `mutter-devkit` package (sudo, installed by the user). For the viewer to open on screen, the main session's `wayland-0` socket | None. The user logging out and back in and accepting that **open applications are closed** |
| **Steps** | 1. Copy the source with `scp`. 2. `bash nested.sh headless N`: the shell starts → `gnome-extensions enable` → wait N s → `disable` → the shell exits | Same as (a1), `nested.sh devkit N`. The viewer stays open as a window on the user's screen for N s | 1. Copy the directory under `~/.local/share/gnome-shell/extensions/<uuid>`. 2. **The user** logs out and back in. 3. `gnome-extensions enable`. 4. `journalctl`. 5. `disable`. Repeat 1-5 on every edit |
| **Duration (measured)** | 6.6 s end to end. 2.1 s until the shell is ready, first run. `enable` → log line 0.1 s | 7.4 s end to end. 1.0 s until the shell is ready | Logout 17:06:11.0 → shell started 17:06:45.97 (**35 s**, including the user entering the password) + SSH steps ~5 s. Repeated on every edit |
| **Log source** | `~/spikes/03a-ext-loop/raw/nested-<mode>-<time>.log` (the shell's stdout/stderr) | same | `journalctl --user -u org.gnome.Shell@user.service` (`GLIB_DOMAIN=GNOME Shell`) |
| **Agent (SSH)** | Everything | Everything (the viewer included, with `WAYLAND_DISPLAY=wayland-0`) | Copying, enable/disable, reading logs, cleanup |
| **User** | Nothing | Installing the package (once). Watching, if they want to see the window (the user verified that the window opened) | Logging out and back in on every round |
| **Effect on the main session** | No dconf, no `~/.local/share/gnome-shell`. Side effects below ("Changes left on the VM") | Same as (a1) + a window on the user's screen for a few seconds | `enabled-extensions` and `disabled-extensions` change. The extension object stays in the shell's memory until the end of the session |
| **What it cannot test** | There are no real windows (`windows=0`). Opening an application needs a client started on the nested shell's Wayland socket (`wayland-1`), not tried | Manual interaction with the viewer is possible. On the agent side the same as (a1) | Fast iteration |

### Highlights from the raw outputs

(a1) `raw/nested-headless-170210.log` (complete, except the `dbus-daemon` activation lines):
```
17:02:10.164 start gnome-shell nested --headless --virtual-monitor 1280x800
libmutter-Message: 17:02:10.211: Running GNOME Shell (using mutter 51.2) as a Wayland display server
libmutter-Message: 17:02:10.267: Added device '/dev/dri/renderD128' (virtio_gpu) using no mode setting.
libmutter-Message: 17:02:10.268: Failed to initialize accelerated iGPU/dGPU framebuffer sharing: Not hardware accelerated
libmutter-Message: 17:02:10.268: Created gbm renderer for '/dev/dri/renderD128'
libmutter-Message: 17:02:10.268: Boot VGA GPU /dev/dri/renderD128 selected as primary
libmutter-Message: 17:02:10.289: Added virtual monitor Meta-0
(gnome-shell:8664): atspi-WARNING **: 17:02:10.295: AT-SPI: Error retrieving accessibility bus address: org.freedesktop.DBus.Error.Spawn.ExecFailed: Failed to execute program org.a11y.Bus: Permission denied
(gnome-shell:8664): libmutter-WARNING **: 17:02:10.295: WL: unable to lock lockfile /run/user/1000/wayland-0.lock, maybe another compositor is running
libmutter-Message: 17:02:10.295: Using Wayland display name 'wayland-1'
GNOME Shell-Message: 17:02:10.607: Will monitor session 20
GNOME Shell-Message: 17:02:10.731: Registering session with GDM
GNOME Shell-Message: 17:02:10.751: Error registering session with GDM: GDBus.Error:org.freedesktop.DBus.Error.AccessDenied: No display available
GNOME Shell-Message: 17:02:11.592: Error looking up permission: GDBus.Error:org.freedesktop.portal.Error.NotFound: No entry for geolocation
GNOME Shell-Message: 17:02:11.922: GNOME Shell started at Mon Dec 14 2026 17:02:10 GMT+0300 (Türkiye Standard Time)
GNOME Shell-Message: 17:02:11.929: Registering display with GDM
GNOME Shell-Message: 17:02:11.931: Error registering display with GDM: GDBus.Error:org.freedesktop.DBus.Error.AccessDenied: No display available
17:02:12.253 shell ready (pid 8664)
17:02:12.260 gnome-extensions info:
preppy-spike@local
  Name: Preppy Spike
  Description: Disposable spike (03a): logs window count on enable/disable.
  Path: /home/preppy-onw/spikes/03a-ext-loop/nested-data/gnome-shell/extensions/preppy-spike@local
  Enabled: No
  State: INITIALIZED
17:02:12.339 enable
GNOME Shell-Message: 17:02:12.445: [Preppy Spike] enable windows=0
17:02:15.429 state after enable:
  Enabled: Yes
  State: ACTIVE
17:02:15.569 disable
GNOME Shell-Message: 17:02:15.578: [Preppy Spike] disable windows=0
17:02:16.586 kill shell
** Message: 17:02:16.587: Shutting down GNOME Shell
libmutter-Message: 17:02:16.720: Removed virtual monitor Meta-0
17:02:16.733 shell exit=0
```
The terminal output had `elapsed=6.6s`. The line `fusermount3: failed to access mountpoint /run/user/1000/gvfs: Permission denied` in the same output was written because the nested bus's gvfs could not take the main session's FUSE mount point.

(a2) `raw/nested-devkit-170734.log`: `start gnome-shell nested --devkit` 17:07:34.755 → `shell ready` 17:07:35.746. The line `(mutter-devkit:13813): Gtk-WARNING … accessibility bus …` shows that the viewer process started. Then `Added virtual monitor Meta-0` (17:07:35.915). Extension lines: `17:07:35.776: [Preppy Spike] enable windows=0` and `17:07:40.929: [Preppy Spike] disable windows=0`. Total `elapsed=7.4s`. At the end `pgrep mutter-devkit|gnome-shell` showed only the main shell (11953) and calendar-server. **The user verified that the viewer window opened in the main session** (between 17:07:35 and 17:07:42). So a viewer started over SSH with `WAYLAND_DISPLAY=wayland-0` appears on the user's screen.

(b) `raw/b-prelogout.txt`, `raw/b-postlogin.txt`, `raw/b-edit-noreload.txt`:
```
# after copying, before logging out (17:02:39)
$ gnome-extensions info preppy-spike@local      → Extension “preppy-spike@local” doesn't exist   rc=2
$ gnome-extensions enable preppy-spike@local    → Extension “preppy-spike@local” does not exist  rc=2
# user: 17:06 logout, 17:06 login
Dec 14 17:06:11.015959 systemd[5993]: Stopping org.gnome.Shell@user.service - GNOME Shell...
Dec 14 17:06:45.966049 systemd[11796]: Started org.gnome.Shell@user.service - GNOME Shell.
Dec 14 17:06:46.721192 gnome-shell[11953]: GNOME Shell started at Mon Dec 14 2026 17:06:45 ...
17:07:13.926 enable  rc=0 → State: ACTIVE
Dec 14 17:07:14.060405 gnome-shell[11953]: [Preppy Spike] enable windows=0
17:07:17.207 disable rc=0 → State: INACTIVE
Dec 14 17:07:17.217417 gnome-shell[11953]: [Preppy Spike] disable windows=0
gsettings: enabled-extensions=['background-logo@fedorahosted.org']  disabled-extensions=['preppy-spike@local']
# edit the code ("v2"), enable → disable without logging out
9:        this.getLogger().log(`${phase} v2 windows=${n}`);
Dec 14 17:07:25.390078 gnome-shell[11953]: [Preppy Spike] enable windows=0      ← no "v2": old module
Dec 14 17:07:27.405610 gnome-shell[11953]: [Preppy Spike] disable windows=0
```
`windows=0` in the main session: the user had just logged in and there were no open windows (observation). Whether the count is correct is the topic of 03b.

## Environment

`raw/baseline.txt` (before the spike):
```
gnome-shell-51.1-1.fc45.x86_64 · mutter-51.2-1.fc45.x86_64 · gjs-1.90.2-1.fc45.x86_64
package mutter-devkit is not installed · package mutter-devel is not installed
disable-user-extensions=false
enabled-extensions=['background-logo@fedorahosted.org']
disabled-extensions=@as []
allow-extension-installation=true
disable-extension-version-validation=false
development-tools=true
~/.local/share/gnome-shell/extensions: absent
/usr/libexec/mutter-devkit: absent
6145 /usr/bin/gnome-shell --mode=user   (cgroup: session.slice/org.gnome.Shell@user.service)
```
The `gnome-shell --help` output has `--devkit`, `--devkit-args`, `--headless` and `--virtual-monitor`, and no `--nested`. `dnf repoquery -l mutter-devkit-51.2` → `/usr/libexec/mutter-devkit`, `org.gnome.Mutter.Mdk.desktop` and `org.gnome.mutter.devkit.gschema.xml`. The user installed the `mutter-devkit-51.2-1.fc45` package during the spike.

## Extension

`preppy-spike@local/metadata.json` (`uuid`, `name`, `description`, `shell-version: ["51"]`). No `url`, because it is not required for loading (see Source 3).
`preppy-spike@local/extension.js`:
```js
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
export default class PreppySpikeExtension extends Extension {
    #log(phase) {
        const n = global.display.list_all_windows().length;
        this.getLogger().log(`${phase} windows=${n}`);
    }
    enable()  { this.#log('enable'); }
    disable() { this.#log('disable'); }   // synchronous (GNOME 51 rule)
}
```
Old patterns not used: `imports.*`/`init()` (before GNOME 45), `ExtensionUtils.getCurrentExtension()`, `Meta.Rectangle`, `--nested`, `Alt+F2 restart` on X11.

## Script (`nested.sh`)

`bash nested.sh <headless|devkit> [wait_s]` (on the VM, over SSH, runs in the foreground):
- Environment: `XDG_DATA_HOME=~/spikes/03a-ext-loop/nested-data`, `GSETTINGS_BACKEND=memory`, `XDG_RUNTIME_DIR=/run/user/1000`. In `devkit` mode also `WAYLAND_DISPLAY=wayland-0` (so that the viewer opens in the main session).
- It copies the extension under `$XDG_DATA_HOME/gnome-shell/extensions/`. Then it starts `dbus-run-session -- gnome-shell --wayland --no-x11 {--headless --virtual-monitor 1280x800 | --devkit} &` and waits with `gdbus wait org.gnome.Shell`. Then it waits for the uuid in the `gnome-extensions list` output.
- `info` → `enable` → wait → `info` → `disable` → `kill` shell → `wait`. After the shell exits, `dbus-run-session` closes the bus. After both runs `ps` was checked: among the user's processes there was nothing left over from the nested session.
- Running again: edit → `scp` → `ssh preppy-vm 'bash ~/spikes/03a-ext-loop/nested.sh headless 3'`.

## Sources

The source code was downloaded from the upstream tags matching the package versions on the VM (`curl`, 2026-12-14): gnome-shell `51.1`, mutter `51.2`, gjs `1.90.2`. Fedora patches were not examined.

**gjs.guide** (read on 2026-12-14):
- [Anatomy](https://gjs.guide/extensions/overview/anatomy.html): ESM `extension.js`, an `Extension` subclass, `enable()`/`disable()`, the user directory `~/.local/share/gnome-shell/extensions/<uuid>/`. Also `shell-version` and `disable-extension-version-validation`.
- [Getting Started](https://gjs.guide/extensions/development/creating.html): "You may need to install `mutter-devkit` on GNOME 49 and later" (Fedora: `mutter-devkit`). `dbus-run-session gnome-shell --devkit --wayland`, then `gnome-extensions enable` in the nested session.
- [Debugging](https://gjs.guide/extensions/development/debugging.html): "a new GNOME Shell process must be started to load changes"; on Wayland "you must log out and log back in". `console.*` levels, `SHELL_DEBUG`, Looking Glass.
- Porting guides [45](https://gjs.guide/extensions/upgrading/gnome-shell-45.html)–[51](https://gjs.guide/extensions/upgrading/gnome-shell-51.html):
  - 49: `--nested` removed, `--devkit` added. `Meta.Rectangle` removed.
  - 50: X11 removed, no `restart`. `gnome-shell-test-tool --extension`.
  - 51: "`disable()` … will now throw an error if you make it [async]". No other change for `metadata.json` and `extension.js`.

**gnome-shell 51.1** (`https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/<path>`):
1. [`js/extensions/extension.js#L7-L21`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/extensions/extension.js#L7): `export class Extension extends ExtensionBase` with `enable()` and `disable()`. The import path is `resource:///org/gnome/shell/extensions/extension.js`.
2. [`js/extensions/sharedInternals.js#L117-L120`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/extensions/sharedInternals.js#L117): `getLogger()`. [#L285-L298](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/extensions/sharedInternals.js#L285): `Console.log` → `globalThis.console.log` with the ``[${metadata.name}] …`` prefix. [#L51-L58](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/extensions/sharedInternals.js#L51): `metadata` is required.
3. [`js/misc/extensionUtils.js#L120-L156`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/misc/extensionUtils.js#L120): the directory name must be the same as the uuid. Required fields `uuid`, `name`, `description`, `shell-version`.
4. `js/ui/extensionSystem.js`:
   - [#L705-L763](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/extensionSystem.js#L705): `_loadExtensions` scans the directories **once**. The user directory is included only if `allow-extension-installation` is true.
   - [#L277-L279](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/extensionSystem.js#L277): `enableExtension` returns `false` for an unknown uuid (the "does not exist" output comes from here).
   - [#L504-L509](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/extensionSystem.js#L504): `await import(extensionJs.get_uri())` and "Extensions can only be imported once" (the reason the edit did not show).
   - [#L185-L193](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/extensionSystem.js#L185): `disable() must not be async`.
   - [#L411-L414](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/extensionSystem.js#L411): major version check.
   - [#L403-L426](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/extensionSystem.js#L403): if `metadata.version` changes, "You need to log out".
   - [#L277-L310](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/extensionSystem.js#L277): enable/disable write to the `enabled-extensions` and `disabled-extensions` keys.
5. [`js/ui/shellDBus.js#L469-L490`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/shellDBus.js#L469): `EnableExtension`/`DisableExtension`. `ReloadExtension` → "is deprecated and does not work".
6. [`js/misc/fileUtils.js#L19-L22`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/misc/fileUtils.js#L19) (`GLib.get_user_data_dir()` + system directories) and [`src/shell-global.c#L380`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-global.c#L380) (`userdatadir = g_get_user_data_dir()/gnome-shell`): the `XDG_DATA_HOME` redirection relies on this code.
7. [`src/shell-global.c#L548-L551`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-global.c#L548): the `global.display` (`MetaDisplay`) property.
8. [`js/ui/environment.js#L24`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/environment.js#L24): `setConsoleLogDomain('GNOME Shell')` (the `GLIB_DOMAIN` in the journal).
9. [`data/org.gnome.shell.gschema.xml.in#L14-L58`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/data/org.gnome.shell.gschema.xml.in#L14): `enabled-extensions`, `disabled-extensions`, `disable-user-extensions`, `allow-extension-installation` (default `true`) and `disable-extension-version-validation`.

**mutter 51.2** (`https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/<path>`):
10. [`src/core/meta-context-main.c#L376-L386`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/meta-context-main.c#L376): `--devkit` and `--devkit-args`, under `#ifdef HAVE_DEVKIT` (enabled in the Fedora build, shown in `--help`). [#L221-L229](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/meta-context-main.c#L221): `initialize_mdk`. [#L261-L271](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/meta-context-main.c#L261): `headless || devkit` → `create_headless_backend`.
11. [`src/core/meta-mdk.c#L36-L37`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/meta-mdk.c#L36): `MUTTER_LIBEXECDIR "/mutter-devkit"`.
    - [#L107-L185](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/meta-mdk.c#L107): the viewer is started only if remote desktop and screencast are enabled. `WAYLAND_DISPLAY` and `DISPLAY` are taken from the outside values ([#L262](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/meta-mdk.c#L262)).
    - A start error only produces a `g_warning`.
    - [#L88-L104](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/meta-mdk.c#L88): if the viewer closes, the shell terminates too (`meta_context_terminate`).
12. [`src/core/display.c#L1812-L1822`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/display.c#L1812) and `src/meta/display.h#L114`: `meta_display_list_all_windows`, "List all windows, including override-redirect ones". In the public header, usable through GI.

**gjs 1.90.2**:
13. [`modules/esm/console.js#L507-L540`](https://gitlab.gnome.org/GNOME/gjs/-/blob/1.90.2/modules/esm/console.js#L507): `log` → `LEVEL_MESSAGE`, `debug` → `LEVEL_DEBUG` (not visible without `G_MESSAGES_DEBUG`). [#L600](https://gitlab.gnome.org/GNOME/gjs/-/blob/1.90.2/modules/esm/console.js#L600): `GLib.log_structured`. That is why the extension uses the `log` level.

## Not verified

- Opening an application in the nested shell and seeing `windows>0` (starting a client with `WAYLAND_DISPLAY=wayland-1`): not tried, **not verified**. Needed if the nested loop is used in 03b.
- Whether `GSETTINGS_BACKEND=memory` affects other shell behaviour (e.g. running with default settings): not observed, not examined. The only effect observed: nothing was written to the main dconf.
- The nested shell wrote `Will monitor session 20` (headless) and `31` (devkit) (`js/misc/loginManager.js#L158`). These may be the logind sessions of the SSH session. Whether it reacts to logind lock signals was **not verified**.
- The nested shell tried to register with GDM on the system bus and got `AccessDenied: No display available`. Whether it has side effects on other system services was not examined.
- Whether the `~/.cache/tracker3/files/meta.db*` files were changed by the nested session or by the main session's tracker: **not verified**. The `mesa_shader_cache`, `ibus` and `gstreamer-1.0` caches were updated during the spike. Their sources are probably the nested shell and the services it activated, but this was **not verified**.
- "Permission denied" for `org.a11y.Bus` (AT-SPI could not be started on the nested bus): the cause (SELinux?) was not examined.
- That the Fedora packages do not patch these files: **not verified**. The behaviour is consistent with the upstream code.
- An automated test loop with `gnome-shell-test-tool --extension` (GNOME 50+): not tried.

## Changes left on the VM

- **Package:** `mutter-devkit-51.2-1.fc45`, installed by the user. Not removed.
- `~/spikes/03a-ext-loop/`: `nested.sh`, `preppy-spike@local/` (a copy of the source), `raw/nested-*.log`. `nested-data/` was deleted.
- **The extension was removed:** `gnome-extensions disable` → `INACTIVE`. Then `~/.local/share/gnome-shell/extensions/preppy-spike@local` and the empty `extensions/` directory were deleted. This directory did not exist before the spike.
- **gsettings were restored** (with the user's approval): `disabled-extensions` `['preppy-spike@local']` → `[]`. `enabled-extensions` = `['background-logo@fedorahosted.org']` (unchanged). See `raw/cleanup.txt`.
- The running main shell (pid 11953) keeps the extension in memory as `INACTIVE`. `gnome-extensions list` still shows the uuid (count 1). It will disappear at the next login.
- `~/.config/ibus/bus/…-unix-wayland-1`: created by the nested session's ibus, deleted.
- Caches updated under `~/.cache/` (mesa, ibus, gstreamer, tracker): not deleted.
- The user logged out and back in once for (b) (17:06). The applications open until then were closed.
- Unsafe mode was not used. Sudo was not used by the agent. No background processes were left: last `pgrep -a "mutter-devkit|gnome-shell"` → only 11953 and calendar-server 12064.

## Suggestion for the whiteboard (the whiteboard was not changed)

1. **"To verify on the VM":**
   - The item `nested session with gnome-shell --devkit (→ Spike 03a)` can be checked off. Extra note: "`--devkit` = headless shell + the `mutter-devkit` viewer. `--headless` works without a package and over SSH".
   - In the Fedora packages item, **`mutter-devkit`** should be written instead of `mutter-devel` (installed, 51.2). `mutter-devel` is not needed.
   - In the Spike 03 item, 03a can be checked off.
2. **New decision proposal (K11):** use the nested headless shell as the extension development loop: `nested.sh`, `GSETTINGS_BACKEND=memory` and `XDG_DATA_HOME` for isolation, the agent runs it entirely over SSH. Only the final verification is done in a real session (by logging out and back in).
3. **Components / Extension note:** "A code change is loaded only in a new shell process (the ESM is imported once). `ReloadExtension` does not work." This means that later, when the extension version changes, the user will need to log out and back in. This constraint relates to the daemon ↔ extension protocol version topic (Components line 79): the daemon must be ready to talk to an old extension.
4. **Risks / Test pyramid:** the nested shell is not fully isolated. dconf, `~/.cache` and the system bus are shared (a GDM registration attempt was observed). This isolation is enough for integration tests, but it leaves traces. The principle "a clean start from a Proxmox snapshot" still holds.
5. **Input for 03b:** there are no windows in the nested shell. In 03b either an application will need to be started on the nested shell's `wayland-1` socket (not verified), or loop (b) will be used.

## Files

- `preppy-spike@local/metadata.json`, `preppy-spike@local/extension.js`: the extension
- `nested.sh`: the nested loop script (on the VM under `~/spikes/03a-ext-loop/`)
- `raw/baseline.txt`: the initial state
- `raw/nested-headless-170210.log`, `raw/nested-devkit-170734.log`: (a) logs
- `raw/b-prelogout.txt`, `raw/b-postlogin.txt`, `raw/b-edit-noreload.txt`: (b) outputs
- `raw/cleanup.txt`: cleanup
