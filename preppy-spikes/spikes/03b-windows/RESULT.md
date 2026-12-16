# Spike 03b · Window data on GNOME 51: APIs, events and the minimal extension surface

Related: `docs/whiteboard.md` → B · Recording (compositor list), K5, K10, K11, Risks (Monitor/EDID). Earlier spikes: `spikes/02-launch-paths/RESULT.md` (launch paths), `spikes/03a-ext-loop/RESULT.md` (nested loop).
Date: 2026-12-14. Times are VM time. Before Stage 1 the user took a VM snapshot.

Stage 1 was done in the nested shell (K11). Stage 2 was done in the main session: a single installation and the user logging out and back in once (18:05:09 → 18:05:18).

## Question

1. With which APIs and events are the compositor data of B · Recording obtained on GNOME 51? List: window open/close, frame rect, monitor, workspace, state, title, focus, stacking order, monitor topology, pid, AppID.
2. Can two windows of the same process be told apart (K5)? Does the transient filter (K10) work?
3. Should the monitor information (connector, identifiers, EDID) come from the extension or from `org.gnome.Mutter.DisplayConfig`?
4. Do the AppID and startup id values match the unit name and `XDG_ACTIVATION_TOKEN` from Spike 2?
5. What is the suggested minimal extension surface?

## Result (summary)

| | |
|---|---|
| **Every item in the list can be obtained from the extension, except EDID** | The getters are in the mutter 51.2 `src/meta/window.h` and gnome-shell 51.1 `shell-window-tracker.h` headers. The events are in `window.c`, `display.c` and `meta-monitor-manager.c`. Every event was observed in the main session with real input. Two exceptions: `fullscreen` (not tried) and moving between monitors (single monitor). Details in the table below. |
| **maximize (51.2)** | `is_maximized()`, `get_maximize_flags()` (`HORIZONTAL\|VERTICAL` = 3) and `notify::maximized-vertically` + `notify::maximized-horizontally`. These notifications come **before** `position-changed` and `size-changed`. Verified in the main session with a double click. `get_maximized()` was removed in GNOME 49. |
| **Recording moment: `shown` on Wayland, `window-created` on X11** | **Wayland:** at `window-created` the title, `wm_class`, `gtk_app_id` are null, the rect is `0×0`, `type=NORMAL`, `transient_for=null`; WindowTracker gives a temporary `window:<seq>`. The fields are filled at `shown`. **X11 (Xwayland):** at `window-created` every field is filled, but **no `shown` came** during creation. **`shown` comes more than once:** it is also triggered on return from minimize and when switching to the window's workspace. The recording must deduplicate with `get_id()`. |
| **K5: windows of the same process are told apart** | Ctrl+N and a second call: a different `get_id()` and `stable_sequence` on the same pid (nested: `…567/…568`; main: `3352265278/…280`, pid 46725). There is a distinction at window level. "Reopening N windows in the same process" (the real topic of K5) stays on the application side. |
| **The K10 transient filter works; a dialog can come from another process** | Ctrl+S in Text Editor, main session: the Save dialog comes **from Nautilus**. Nautilus is activated through D-Bus (pid 47753, `dbus-:1.2-org.gnome.Nautilus@0.service`, started at 18:10:07). The dialog is `type=MODAL_DIALOG`, `transient_for=<the Text Editor window>`, `wm_class=org.gnome.Nautilus`. In the nested session the same dialog came from `xdg-desktop-portal-gtk`. Without the filter, Nautilus would wrongly count as "opened by hand". `transient_for` has no notification. In the nested session the value came just before `shown`, in the main session with the first `notify:title`. At `unmanaging` it is null. libadwaita's in-application dialogs ("Discard?") do not create a window in the compositor. |
| **Monitor info: identifiers from the extension, raw EDID from DisplayConfig** | Extension: `Meta.Monitor` → `Virtual-1`, `RHT`, `QEMU Monitor`, `0x00000000`, `display_name "Red Hat, Inc. 14\""`. **Over SSH, without the extension**, `GetCurrentState` and `GetResources` worked **without access denied**. `GetResources` contains the **raw EDID** (256 bytes); the same data can also be read from the file `/sys/class/drm/card1-Virtual-1/edid`. The extension API has no EDID getter. |
| **AppID ↔ unit match; no startup id on Wayland** | WindowTracker: Text Editor `org.gnome.TextEditor.desktop` ↔ `dbus-:1.2-org.gnome.TextEditor@0.service`; Calculator `org.gnome.Calculator.desktop` ↔ `app-gnome-org.gnome.Calculator-47238.scope` (same pid). **`get_startup_id()`** is **null** on the two Wayland windows opened from the grid, although Calculator's `environ` has `XDG_ACTIVATION_TOKEN=gnome-shell/Calculator/45052-1-fedora_TIME5215107`. According to the source, on Wayland the token is consumed during activation and not stored on the window. The token ↔ window link can only be made on the spawn path with `environ` + pid. |
| **Xwayland client** | `GDK_BACKEND=x11 gnome-text-editor` (main session, `DISPLAY=:0`): `client=X11`, pid correct, `gtk_app_id=org.gnome.TextEditor`, WindowTracker correct. **`wm_class=gnome-text-editor`**, while the same application on Wayland has `org.gnome.TextEditor`. `startup_id=null` (no token from SSH). In the nested session, when X11 is enabled the shell hangs at startup (Stage 1). |
| **The nested session (K11) is enough for window data, not enough for user interaction** | Opening applications, AppID, pid, K5 and transient were verified in the nested session. Text Editor is a separate instance on the nested bus. `--virtual-monitor` can be given more than once. But mouse input and shell shortcuts from the `mutter-devkit` viewer did not get through; only application shortcuts worked. The Super key is captured by the host (Proxmox/SPICE client) in the main session too. |

### B · Recording compositor list: a table per item

Source abbreviations:
- **W** = mutter 51.2 [`src/meta/window.h`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/meta/window.h)
- **Wc** = [`src/core/window.c`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c)
- **D** = [`src/meta/display.h`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/meta/display.h)
- **Dc** = [`src/core/display.c`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/display.c)
- **MM** = [`src/backends/meta-monitor-manager.c`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/backends/meta-monitor-manager.c)
- **WT** = gnome-shell 51.1 [`src/shell-window-tracker.c`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-window-tracker.c)

Columns:
- **Nested:** observed in the Stage 1 sensor log.
- **Main:** observed in the Stage 2 sensor log (`raw/p2-sensor.jsonl`).
- **source:** only in the source.
- **—:** not tried.

| B · Recording item | Field | Obtainable | API (GJS) | Event | Nested | Main | Source |
|---|---|---|---|---|---|---|---|
| Window open | identity | Yes | `win.get_id()` (uint64 → string), `get_stable_sequence()` | `display::window-created`; on Wayland the data at `win::shown` | ✔ | ✔ (Wayland + X11) | W#L407, W#L310; Dc#L355, Dc#L1478-L1483; Wc#L800, Wc#L2640 |
| Window close | — | Yes | — | `win::unmanaging` (data is read here) → `win::unmanaged` | ✔ | ✔ (Ctrl+Q, Esc, X11) | Wc#L759, Wc#L767 |
| pid | pid | Yes (Wayland and X11) | `get_pid()` | (constant) | ✔ | ✔ | W#L316 |
| AppID | .desktop id (shell) | Yes | `Shell.WindowTracker.get_default().get_window_app(win).get_id()` | settled after `notify::wm-class` / `notify::gtk-application-id` | ✔ | ✔ (transient dialog → the parent's application) | WT#L387-L474, WT#L703; `shell-app.c#L907-L913` (`window:%d`) |
| | `gtk_application_id` | Yes (GTK applications; on X11 too) | `get_gtk_application_id()` | `notify::gtk-application-id` | ✔ | ✔ (null on the Nautilus dialog) | W#L174, Wc#L653 |
| | wm_class | Yes | `get_wm_class()`, `get_wm_class_instance()` | `notify::wm-class` | ✔ | ✔ (`gnome-text-editor` on X11) | W#L162-L165, Wc#L649 |
| | sandboxed app id | Yes (API) | `get_sandboxed_app_id()` | — | null | null | W#L171 |
| | startup id | **No on Wayland** | `get_startup_id()` | — | null | null (from the grid too) | W#L207; Wc#L5011-L5026; Dc#L2655-L2690; `x11/window-props.c#L1044`; `wayland/meta-wayland-activation.c#L326-L376` |
| (K10) | window type | Yes | `get_window_type()` | definite at the recording moment | ✔ | ✔ (`NORMAL`, `MODAL_DIALOG`) | W#L132, W#L49-L53 |
| | transient_for | Yes | `get_transient_for()` | **no notification** | ✔ (portal) | ✔ (Nautilus) | W#L303 |
| | client type | Yes | `get_client_type()` | (constant) | ✔ `WAYLAND` | ✔ `WAYLAND`, `X11` | W#L410, W#L76-L77 |
| Title | title | Yes | `get_title()` | `notify::title` | ✔ | ✔ | W#L300, Wc#L585, Wc#L7650 |
| Frame rect | x,y,w,h | Yes | `get_frame_rect()` | `position-changed`, `size-changed` (dragging and maximize; also when the screen resolution changes) | ✔ | ✔ | W#L111, Wc#L786, Wc#L819 |
| Monitor | index | Yes | `get_monitor()` | `notify::main-monitor`, `display::window-entered/left-monitor` | ✔ (two monitors, but no moving between monitors) | ✔ (single monitor) | W#L138; Wc#L709, Wc#L1095-L1102; Dc#L447-L456 |
| | connector, vendor, product, serial | Yes | `win.main_monitor.get_monitors()[i].get_connector()/get_vendor()/get_product()/get_serial()/get_display_name()` | same | ✔ | ✔ | `src/meta/meta-monitor.h#L29-L62`, `meta-logical-monitor.h#L34-L37` |
| Workspace | index, on all | Yes | `get_workspace()?.index()`, `is_on_all_workspaces()` | `workspace-changed` (along with `notify::on-all-workspaces`, without the value changing) | at close | ✔ (0 → 1, from the window menu) | W#L135, W#L141; Wc#L735, Wc#L676; Wc#L6950 (if "on all", the active workspace) |
| State | maximize | Yes | `is_maximized()`, `get_maximize_flags()` | `notify::maximized-vertically` + `-horizontally` | read | ✔ (twice, flags 3 ↔ 0) | W#L251, W#L439; Wc#L3027-L3057, Wc#L2891-L2894; `meta-enums.h#L358` |
| | minimize | Yes | `win.minimized` | `notify::minimized` (followed by `shown` on return) | read | ✔ | Wc#L605, Wc#L2779, Wc#L2798 |
| | above | Yes | `is_above()` | `notify::above` | read | ✔ (true) | W#L398; Wc#L644, Wc#L3746 |
| | fullscreen | Yes (source) | `is_fullscreen()` | `notify::fullscreen` | read | — | W#L254; Wc#L593, Wc#L3772 |
| Focus | focus | Yes | `has_focus()`; `global.display.get_focus_window()` | `display::notify::focus-window` | ✔ | ✔ (dialog → parent, null at close) | W#L95; D#L97; Dc#L523 |
| Stacking order | order | Yes | `global.display.sort_windows_by_stacking(global.display.list_all_windows())` (bottom to top) | `display::restacked` (frequent: 70 of the 288 lines in the main session) | ✔ | ✔ | D#L167, Dc#L2127; Dc#L480 |
| Monitor topology | monitors, logical layout, scale | Yes | `global.backend.get_monitor_manager().get_monitors()/get_logical_monitors()`; `global.display.get_monitor_geometry(i)`, `get_monitor_scale(i)` | `monitor_manager::monitors-changed` | ✔ (2 virtual monitors) | ✔ (when the VM window was resized: 1536×772@1.25 → 1717×858@1 → 1747×898 → 1799×926) | `meta-backend.h#L78`; `meta-monitor-manager.h#L75-L78`; MM#L1588; D#L220-L225 |
| EDID | raw bytes | **Not from the extension**; yes from DisplayConfig and sysfs | `org.gnome.Mutter.DisplayConfig.GetResources` → output property `edid` (`ay`); `/sys/class/drm/<card>-<conn>/edid` | DisplayConfig `MonitorsChanged` (not tried) | — | ✔ (256 bytes, over SSH) | MM#L1812, MM#L1981-L1989; `native/meta-output-kms.c#L125-L137` |

### Event sequences for K10 and K5 (main session, `raw/p2-sensor.jsonl`)

Ctrl+N (same process):
```
window-created  3352265280 pid 46725 (title null, rect 0×0)
notify:title → notify:wm-class → notify:gtk-application-id → restacked
position-changed / size-changed {422,171,903,588} → focus-window 3352265280 → shown → restacked
```
Ctrl+S (Save dialog, Nautilus):
```
window-created  3352265281 pid 47753 type NORMAL transient_for null
notify:title     transient_for 3352265280  title "Save a File"
notify:wm-class  wm_class org.gnome.Nautilus
notify:skip-taskbar  type MODAL_DIALOG
position-changed {428,190,890,550} → focus-window 3352265281 → shown (tracker_app org.gnome.TextEditor.desktop)
… Esc → unmanaging (transient_for null) → focus-window 3352265280 → unmanaged
```
Minimize and return:
```
notify:minimized true → focus-window 3352265279 → restacked
notify:minimized false → shown (2nd time) → focus-window 3352265278
```
X11 Text Editor (pid 48111):
```
window-created 3352265282 client X11 (title, gtk_app_id, wm_class, rect filled) → position-changed → focus-window → restacked
(no shown)
… window menu → workspace-changed (0→1) … switch to workspace 1 → shown … Ctrl+Q → unmanaging → unmanaged
```

### Monitor: extension and DisplayConfig (`raw/p2-enable.txt`, `raw/p2-displayconfig.txt`)

| Information | Extension (`Meta.Monitor`) | `GetCurrentState` (SSH) | `GetResources` (SSH) | sysfs |
|---|---|---|---|---|
| connector | `Virtual-1` | `Virtual-1` | `Virtual-1` | `card1-Virtual-1` |
| vendor / product / serial | `RHT` / `QEMU Monitor` / `0x00000000` | the same quadruple `(connector, vendor, product, serial)` | the `vendor`, `product`, `serial` properties | — |
| display name | `Red Hat, Inc. 14"` | `display-name: 'Red Hat, Inc. 14"'` | `display-name: 'Virtual-1'` (**the connector name**) | — |
| modes, scales, logical layout | geometry + scale | ✔ (mode list, supported scales, `(0, 0, 1.25, …, primary)`) | CRTC/output | — |
| physical size, connector type | — | — | `width-mm 310`, `height-mm 150`, `connector-type 'Virtual'` | — |
| **raw EDID** | **absent** | absent | **`edid` 256 bytes** | `edid` (256 bytes, readable) |
| access | inside the extension | **not denied** (rc=0) | **not denied** (rc=0) | file permission |

EDID decoding (locally with `python3 -I`): manufacturer `RHT`, product code `0x1234`, serial 0, 2014/week 42, name descriptor `QEMU Monitor`. No serial descriptor (`0xff`).

### AppID / startup id ↔ Spike 2 (`raw/p2-launch.txt`)

| | Text Editor (grid, DBusActivatable) | Calculator (grid, spawn) |
|---|---|---|
| Sensor pid | 46725 | 47238 |
| `tracker_app` / `gtk_app_id` / `wm_class` | `org.gnome.TextEditor.desktop` / `org.gnome.TextEditor` / `org.gnome.TextEditor` | `org.gnome.Calculator.desktop` / `org.gnome.Calculator` / `org.gnome.Calculator` |
| Unit (cgroup) | `app.slice/dbus-:1.2-org.gnome.TextEditor@0.service` | `app.slice/app-gnome-org.gnome.Calculator-47238.scope` |
| journal | `18:06:35.903 Started dbus-:1.2-org.gnome.TextEditor@0.service` | `18:06:46.137 Started app-gnome-org.gnome.Calculator-47238.scope - Application launched by gnome-shell` |
| `environ` | no token (same as Spike 2) | `XDG_ACTIVATION_TOKEN` = `DESKTOP_STARTUP_ID` = `gnome-shell/Calculator/45052-1-fedora_TIME5215107`, `GIO_LAUNCHED_DESKTOP_FILE=/usr/share/applications/org.gnome.Calculator.desktop` |
| Sensor `startup_id` | **null** | **null** |

The match of the AppID with the unit name and the `.desktop` name is consistent: the AppID in the unit is the same as `tracker_app` without the `.desktop` suffix. The token cannot be read from the window. A match with `XDG_ACTIVATION_TOKEN` can only be made **through the pid** (spawn path).

## Environment

- gnome-shell 51.1, mutter 51.2, gjs 1.90.2, `mutter-devkit-51.2` (installed in 03a), `xorg-x11-server-Xwayland-24.1.15`. No X11 application (xterm/xeyes). `GDK_BACKEND=x11` as the Xwayland client (with the user's approval).
- Main session, initial state (`raw/p2-preinstall.txt`): `enabled-extensions=['background-logo@fedorahosted.org']`, `disabled-extensions=[]`, no `~/.local/share/gnome-shell/extensions`, `/run/user/1000/doc` not mounted.
- Display: a single virtual monitor (virtio-gpu, `Virtual-1`). The Proxmox/SPICE client captures the Super key.

## Program

- `preppy-sensor@local/`: the sensor extension (ESM).
  - One line per event: `[Preppy Sensor] {"t":…,"ev":…,"win":{…}}`.
  - Per window: `#track()` on `display::window-created` and, at `enable()` time, for the existing windows. 11 `notify::` properties + 5 signals + `unmanaged` (disconnect).
  - Display: `notify::focus-window`, `restacked`, `window-entered/left-monitor`. Monitor manager: `monitors-changed`. WindowTracker: `tracked-windows-changed`.
  - `disable()` disconnects everything (synchronous).
- `session.sh <headless|devkit> <max_s> [WxH…]`: a long-running nested session (the isolation from 03a).
  - Stops on a `run/stop` file or a time limit. On exit it kills the applications and the shell (SIGKILL if needed).
  - Default `--no-x11`. `DEVKIT_ARGS` → `--devkit-args`.
- `app.sh [--x11] <command>`: `setsid -f` with the nested bus + `WAYLAND_DISPLAY` (or the Xwayland `DISPLAY`). The pid is written to the `run/pids` file.

The nested sessions were opened inside an `ssh` command running in the background locally (time-limited). After each session `pgrep` was used to check that no processes were left.

## Runs and raw outputs

### Stage 1 · nested shell

**A1 · headless with X11 enabled** (`raw/session-headless-172600.log`):
```
17:26:00.663 start gnome-shell --wayland --headless --virtual-monitor 1280x800
libmutter-Message: 17:26:00.839: Using public X11 display :2, (using unix:/tmp/.X11-unix/X3 for managed services)
libmutter-Message: 17:26:00.839: Using Wayland display name 'wayland-1'
GNOME Shell-Message: 17:26:01.990: Error looking up permission: … No entry for geolocation
   (then no "GNOME Shell started"; ~2 min)
(org.gnome.Shell.Extensions:18861): Gdk-WARNING **: 17:26:25.975: Cannot get portal org.freedesktop.portal.Settings version: Timeout was reached
```
`ps`: `gnome-shell` `Sl`, main thread `poll_schedule_timeout` (the main loop is running). No response to SIGTERM → SIGKILL. `/tmp/.X2-lock`, `.X3-lock`, `/tmp/.X11-unix/X2`, `X3` were left, deleted. Then the `session.sh` default was made `--no-x11` and a timeout was added to the `gnome-extensions` calls.

**A2 · Headless, single monitor** (`raw/session-headless-172909.log`, 49 lines):
- `enable` → `Meta-0`, `MetaVendor`, `MetaVirtualMonitor`, `0x00`.
- Text Editor (pid 23226): `window:1` → `org.gnome.TextEditor.desktop`.
- Calculator (pid 23541): the same pattern.
- `gnome-text-editor --new-window`: the launcher process (23746) forwarded to the nested instance and exited. New window `3201360460`, seq 3, pid 23226.

**A3 · Headless, two monitors** (`raw/session-headless-173031.log`):
```
17:30:31.488 start gnome-shell --wayland --no-x11 --headless --virtual-monitor 1280x800 --virtual-monitor 1024x768
libmutter-Message: 17:30:31.607: Added virtual monitor Meta-0
libmutter-Message: 17:30:31.607: Added virtual monitor Meta-1
[Preppy Sensor] {"ev":"enable","monitors":[{"connector":"Meta-0",…,"serial":"0x00","primary":true,…},{"connector":"Meta-1",…,"serial":"0x01","primary":false,…}],
 "logical":[{"number":0,"rect":{"x":0,"y":0,"w":1280,"h":800},…},{"number":1,"rect":{"x":1280,"y":0,"w":1024,"h":768},…}]}
```

**A4 · Devkit, `--devkit-args=--add-monitor`, user steps** (`raw/session-devkit-173118.log`, 192 lines):

| Step | User | Result |
|---|---|---|
| — | (agent) opened Text Editor | `shown …567 pid 25890 focus:true` |
| Ctrl+N | done | `window-created …568 pid 25890` → `focus-window` → `shown`; `restacked [567,568]` |
| move/resize with the mouse | "no response" | no event |
| Alt+F7/F8 | "no response" | only `monitors-changed`: the main session moved/resized the viewer window |
| "Inhibit system shortcuts" + Alt+F7/F8 | "did not help" | no event |
| double click | "no response" | no event |
| click on the first window | focus did not move | no event → **mouse input does not get through** |
| Ctrl+S, Esc (×2) | the dialog opened | `…569`, `…570`: `xdg-desktop-portal-gtk` pid 25090, `MODAL_DIALOG`, `transient_for …568` |
| Ctrl+W → "Discard" | the document closed | no event (in-window dialog; the title did not change) |
| Ctrl+Shift+W | "nothing happened" | no event |
| Ctrl+Q | two windows closed | `unmanaging/unmanaged` ×2, `focus-window null`, `restacked []` |
| Text Editor in the main session | opened | main pid 41821 (name owner on the main bus); nested pid 42109 (name owner on the nested bus) → **a separate instance** |

Monitor: `monitors:[]` at `enable` → `Meta-0` ("Virtual remote monitor", `0x000001`) → `Meta-1` (`0x000002`) → `monitors-changed` as the viewer was resized.

### Stage 2 · main session

| Step | Who | Result (raw) |
|---|---|---|
| 4 installation | agent | `cp` → `gnome-extensions info` "doesn't exist" (`raw/p2-preinstall.txt`) |
| 4 logging out and back in | user | `18:05:09.060 Stopping` → `18:05:18.718 Started` → `18:05:19.355 GNOME Shell started` |
| 4 enabling | agent (SSH) | `INITIALIZED` → `ACTIVE`; the `enable` line (`raw/p2-enable.txt`) |
| 5 monitor | agent | the table above |
| 6 Text Editor + Calculator from the grid | user | the table above (`raw/p2-launch.txt`) |
| 8 move / resize | user | `position-changed` `{418,142}` → `{397,139}`; `size-changed` → `{89,78,702,520}` |
| 8 double click ×2 | user | `notify:maximized-vertically` → `-horizontally` (flags 3) → rect `{0,32,1536,740}`; back: flags 0, `{89,78,903,588}` |
| 8 Super+H, Super+Shift+PgDn | user | **captured by the host**, not done |
| 8 Ctrl+N | user | `window-created 3352265280 pid 46725` → `shown` |
| 8 Ctrl+S, 9 Esc | user | the Nautilus dialog (above) |
| 9 menu → Always on Top | user | `notify:above true` (`…280`); the window was closed without unsetting it from the menu |
| 9 menu → Minimize, back from Activities | user | `notify:minimized true` → `false` → `shown` |
| 9 Ctrl+Q | user | `unmanaging/unmanaged` `…280`, `…278` |
| Xwayland | agent (approved) | `GDK_BACKEND=x11 DISPLAY=:0 XAUTHORITY=/run/user/1000/.mutter-Xwaylandauth.HW3I03 setsid -f gnome-text-editor` → pid 48111, `client X11` (`raw/p2-x11.txt`) |
| 10 menu → workspace, Ctrl+Q | user | `workspace-changed` 0 → 1; `shown` when switching to workspace 1; `unmanaging/unmanaged` |
| (the VM window was resized) | user | `monitors-changed` ×3, `position-changed` on the windows |

Main session event counts (288 lines):
- `restacked` 70, `position-changed` 55, `size-changed` 33, `tracked-windows-changed` 27, `focus-window` 15;
- `window-entered-monitor` 11, `window-left-monitor` 10, `notify:main-monitor` 10;
- `shown` 6, `window-created` 5, `workspace-changed` 5, `notify:on-all-workspaces` 5;
- `notify:maximized-*` 4+4, `unmanaging`/`unmanaged` 4+4, `monitors-changed` 3, `notify:minimized` 2, `notify:above` 1.

## Sources

Source code from the upstream tags matching the versions on the VM (downloaded in 03a, 2026-12-14): gnome-shell `51.1`, mutter `51.2`. Fedora patches were not examined. The line references in the table belong to these tags.

1. **maximize (51.2):** `meta_window_get_maximize_flags` and `meta_window_is_maximized` ([Wc#L3027-L3057](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L3027)). `set_maximize_flags` / `set_unmaximize_flags` ([W#L442-L447](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/meta/window.h#L442)). The notifications come together inside freeze/thaw ([Wc#L2891-L2894](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L2891)). gjs.guide [GNOME 49](https://gjs.guide/extensions/upgrading/gnome-shell-49.html): "`get_maximized()` is removed and you can use `is_maximized()`".
2. **`shown`:** only inside `meta_window_show()`, if `did_show` ([Wc#L2435](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L2435), [#L2640](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L2640)). `implement_showing` → show/hide ([#L2379-L2420](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L2379)). The repeats on return from minimize and on workspace switch are consistent with this. For `window-created`, `meta_display_notify_window_created` ([Dc#L1478](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/display.c#L1478)) is called from these two places:
   - Wayland: [`wayland/meta-wayland-shell-surface.c#L165`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/wayland/meta-wayland-shell-surface.c#L165)
   - X11: [`x11/window-x11.c#L4005`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/x11/window-x11.c#L4005)
3. **startup id:** `meta_window_get_startup_id` ([Wc#L5011-L5026](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L5011)) returns `window->startup_id` (on X11 there is a group fallback). This field is set in these places:
   - the X11 `_NET_STARTUP_ID` property ([`x11/window-props.c#L1044`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/x11/window-props.c#L1044));
   - the old wm_class matching ([Dc#L2655-L2690](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/display.c#L2655)).

   The Wayland `xdg_activation` token finds the sequence in `maybe_activate`, activates the window and calls `meta_startup_sequence_complete`; `window->startup_id` is not set ([`wayland/meta-wayland-activation.c#L326-L376`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/wayland/meta-wayland-activation.c#L326)). `gtk_shell.set_startup_id` also only completes the sequence ([`wayland/meta-wayland-gtk-shell.c#L516-L529`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/wayland/meta-wayland-gtk-shell.c#L516)).
4. **WindowTracker resolution order:** [WT#L387](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-window-tracker.c#L387):
   - if transient, the parent's application (Nautilus dialog → Text Editor);
   - if `NORMAL`, the pid mapping;
   - `wm_class`;
   - `sandboxed_app_id`;
   - `gtk_application_id`;
   - pid;
   - startup sequence;
   - window group.

   If there is no match, `window:%d` ([`src/shell-app.c#L907-L913`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-app.c#L907)). There is a separate API for startup sequences: `get_startup_sequences`, `startup-sequence-changed` ([WT#L112](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-window-tracker.c#L112), [#L780-L796](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-window-tracker.c#L780)). Not used in this spike.
5. **Monitor API:** [`src/meta/meta-monitor.h#L29-L62`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/meta/meta-monitor.h#L29) (no EDID getter), [`meta-logical-monitor.h#L34-L37`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/meta/meta-logical-monitor.h#L34), [`meta-monitor-manager.h#L75-L78`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/meta/meta-monitor-manager.h#L75). gjs.guide GNOME 49: "`Meta.LogicalMonitor` and `Meta.Monitor` have been added … monitor related functions on `Meta.Display` will get phased out".
6. **DisplayConfig and EDID:** `handle_get_resources` ([MM#L1812](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/backends/meta-monitor-manager.c#L1812)). `vendor`, `product`, `serial`, `display-name`, `connector-type` and, if `read_edid` is available, `edid` ([#L1981-L1989](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/backends/meta-monitor-manager.c#L1981)). KMS: [`native/meta-output-kms.c#L125-L137`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/backends/native/meta-output-kms.c#L125). `ACCESS_DENIED` exists only in these methods: `ApplyMonitorsConfig` (L2980), `ChangeBacklight` (L3166), `Get/SetCrtcGamma` (L3293, L3350), `SetOutputCTM` (L3407). The `GetResources` and `GetCurrentState` (L2169) methods have no sender-dependent check. Access over SSH was **observed**.
7. **Repeating `--virtual-monitor`:** [`src/core/meta-context-main.c#L298-L325`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/meta-context-main.c#L298) (each call `g_list_append`, serial `0x%.2x`), [#L145-L180](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/meta-context-main.c#L145).
8. **Devkit monitors:** [`mdk/mdk-main.c#L131-L146`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/mdk/mdk-main.c#L131) (one `MdkWindow` per monitor), `--add-monitor`/`-M` ([#L376-L380](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/mdk/mdk-main.c#L376)), menu ([`mdk/mdk-main-window.ui#L13-L27`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/mdk/mdk-main-window.ui#L13)).
9. **X11 startup (candidate for the nested hang):** gnome-shell [`js/ui/windowManager.js#L891-L896`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/windowManager.js#L891), [#L943-L955](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/windowManager.js#L943) (`Shell.util_start_systemd_unit('gnome-session-x11-services-ready.target', …)`).
10. **Global objects:** [`src/shell-global.c#L539`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-global.c#L539) (`backend`), [#L548](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-global.c#L548) (`display`), [#L559](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-global.c#L559) (`workspace-manager`).

## Suggested minimal extension surface

**Fields read** (at the recording moment, per window):
- `get_id()` (string), `get_stable_sequence()`, `get_pid()`;
- WindowTracker `get_window_app().get_id()`, `get_gtk_application_id()`, `get_wm_class()`, `get_sandboxed_app_id()`;
- `get_window_type()`, `get_transient_for()?.get_id()`, `get_client_type()`, `get_title()`, `get_frame_rect()`;
- `main_monitor` → connector, vendor, product, serial;
- `get_workspace()?.index()`, `is_on_all_workspaces()`;
- `get_maximize_flags()`, `is_fullscreen()`, `minimized`, `is_above()`;
- stacking index.

`get_startup_id()` should not be part of the surface, since it is empty on Wayland; it is only meaningful on X11.

**Events:**
| Source | Event | Reason |
|---|---|---|
| display | `window-created` | to start tracking. **The recording moment on X11** |
| window | `shown` | **The recording moment on Wayland**. Repeats are deduplicated with `get_id()` |
| window | `unmanaging` | close (no data at `unmanaged`) |
| window | `position-changed`, `size-changed` | frame rect. Frequent (every step while dragging); coalescing in the extension or the last value in the daemon is recommended |
| window | `workspace-changed` | workspace |
| window | `notify::{title, minimized, maximized-horizontally, maximized-vertically, fullscreen, above, on-all-workspaces, main-monitor, wm-class, gtk-application-id}` | state, title, monitor, the AppID settling |
| display | `notify::focus-window` | focus |
| display | `restacked` | stacking order (frequent; reading it only at the end of the recording may be enough) |
| monitor manager | `monitors-changed` | topology |

**Not needed:** `window-entered-monitor` / `window-left-monitor` (`notify::main-monitor` is enough; when the monitor size changes, left/entered come with the same index), `tracked-windows-changed` (carries no data), `notify::skip-taskbar`.

**Rules:**
- At `window-created`, no field of a Wayland window is recorded.
- If `tracker_app` starts with `window:`, it is temporary.
- The K10 filter is applied at `shown` and at the end of the recording (`type == NORMAL && transient_for == null`). Since `transient_for` has no notification, it is read at the time of the event.
- A dialog can be opened by another process (portal, Nautilus). Without the filter that process would wrongly count as "opened by hand".

**Monitor identity:**
- **From the extension** connector + vendor + product + serial. These are the values mutter derives from the EDID and the same quadruple as the monitor key in `GetCurrentState`.
- If the **raw EDID** is needed, the daemon can read it with `GetResources` (D-Bus, without the extension, access allowed) or from sysfs. No need to add EDID to the extension surface.
- For the preflight monitor comparison the quadruple looks sufficient. That the serial field is filled on real monitors **cannot be verified on the VM** (Risks).

## Not verified

- The **fullscreen** event: not tried (source only).
- **Moving between monitors** (`notify::main-monitor` with a different index): two monitors were set up in the nested session, but no input got through. The main session has a single monitor. **Not verified.**
- Minimize/workspace with **Super shortcuts**: captured by the host. The same events were verified through the window menu.
- The reason mouse input does not get through in devkit (VM/SPICE pointer, `mutter-devkit`, EIS): not examined.
- The reason the nested shell with X11 enabled hangs (`gnome-session-x11-services-ready.target` guess): **not verified**.
- The reason no `shown` comes during creation for an X11 window (is the signal emitted before `window-created`?): the order was not settled in the source, **not verified**. Observation: `shown` came on the workspace switch.
- `startup_id` (`_NET_STARTUP_ID`) being filled for an **Xwayland** application opened from the grid: the X11 test was done over SSH without a token, **not verified**.
- Token ↔ application ↔ window mapping with WindowTracker `startup-sequence-changed`: not tried.
- `sandboxed_app_id` on Flatpak: no Flatpak application.
- The DisplayConfig `MonitorsChanged` signal: not listened to.
- EDID, serial and `display-name` being filled on a real monitor: cannot be proven on the VM (physical machine).
- Whether the nested `xdg-document-portal` mounting on the `/run/user/1000/doc` path shared with the main session affects the main session: in Stage 1 the nested portal mounted the path (`fusermount3 … /run/user/1000/doc`). At the start of Stage 2 the path was not mounted. After logging out and back in, the main session's `xdg-document-portal.service` started at 18:05:18 and mounted the path. The conflict was **not verified**.
- The cost of the `restacked`, `position-changed` and `size-changed` events (log volume, CPU): not measured.
- Why the Text Editor title did not change after the document was closed (application behaviour): not examined.

## Changes left on the VM

- `~/spikes/03b-windows/`: `preppy-sensor@local/`, `session.sh`, `app.sh`, `raw/` (logs, `p2-sensor.jsonl`). `nested-data/` and `run/` were deleted.
- **The extension was removed:** the user disabled it (the `disable` line at 18:17:19) and deleted the `~/.local/share/gnome-shell/extensions` directory. The agent verified: `INACTIVE`, the directory is gone. The running shell keeps the extension in memory and `gnome-extensions info` shows it until the next login.
- **gsettings were restored** (with the user's approval): `disabled-extensions` `['preppy-sensor@local']` → `[]`. `enabled-extensions` = `['background-logo@fedorahosted.org']` (`raw/p2-cleanup.txt`).
- `~/.local/share/gnome-shell/application_state` was updated by the shell at 18:17 (the applications opened). The content was not examined.
- Deleted: `/tmp/.X2-lock`, `/tmp/.X3-lock`, `/tmp/.X11-unix/X2`, `X3` left over from A1 and the nested sessions' `~/.config/ibus/bus/…-unix-wayland-1` file.
- `~/.cache` (mesa, ibus, gstreamer, tracker): not deleted.
- The user logged out and back in once (18:05). The Text Editor and Nautilus opened in the main session were closed. The user's Calculator (pid 47238) is open.
- The user resized the VM window. The resolution and scale of the main session changed (1536×772@1.25 → 1799×926@1). This may have been written to the mutter configuration (`~/.config/monitors.xml`); **not checked**.
- Unsafe mode was not used. The agent did not use sudo and did not install packages.
- No leftover processes: the last `pgrep` output contains none of the nested shell, `mutter-devkit`, `dbus-run-session`, `session.sh` or the applications the agent started. The `ssh` command opened locally for A4 stayed open even after the VM side had finished. Probable cause: the nested session's `evolution-calendar-factory` process (pid 25175) kept stdout open. This process is no longer on the VM. The local `ssh` task was stopped after the report was written.

## Suggestion for the whiteboard (the whiteboard was not changed)

1. **B · Recording → From the compositor:**
   - The recording moment is **`shown` on Wayland, `window-created` on X11**. `shown` repeats; it must be deduplicated with `get_id()`.
   - The AppID should be kept in two fields: the WindowTracker `.desktop` id and `gtk_application_id`. `window:N` is temporary. `wm_class` changes with the client type (Wayland `org.gnome.TextEditor`, X11 `gnome-text-editor`).
2. **Note for K10:**
   - The filter must be applied at `shown` and at the end of the recording (at creation time the window looks `NORMAL` and unattached).
   - A dialog can come from another process (Save → Nautilus `--gapplication-service`, `xdg-desktop-portal-gtk` in the nested session). Without K10, Nautilus would count as "opened by hand". This is new evidence supporting K10.
   - In-application (libadwaita) dialogs do not appear in the compositor.
3. **K5:** there is a distinction at window level (same pid, different `get_id()`). A note can be added to the K5 item: "the recording sees N windows; opening N windows in the same process on restore depends on the application".
4. **B · Recording → the `XDG_ACTIVATION_TOKEN` item:** the token cannot be read from the window (`get_startup_id()` is null on Wayland). A match can only be made on the spawn path through the pid and `environ`. This lowers the value of keeping it in the allowlist.
5. **Risks → Monitor identity:**
   - "Reading the identity from the API must be verified" → **verified**: connector + vendor + product + serial in the extension.
   - The raw EDID is not in the extension, but it can be read with `DisplayConfig.GetResources` without the extension and without access denied; it is also in sysfs.
   - The phrase "connector + EDID" in the pre-check table can be clarified as "connector + vendor/product/serial (from the EDID)".
6. **"To verify on the VM":**
   - "Can the monitor connector + EDID be read from the extension API" → connector and identifiers yes, raw EDID no (yes from DisplayConfig).
   - The Spike 03b item can be checked off.
   - New items: moving between monitors and fullscreen events; `startup_id` for an Xwayland application opened from the grid; WindowTracker `startup-sequence-changed`; the doc-portal conflict in the nested session.
7. **Note for K11:** the nested session is enough for window data and event tests; not enough for user interaction. On this VM devkit mouse input does not get through, and the nested shell hangs when X11 is enabled. Window operations must be verified in the main session. The Super key is captured by the host; the window menu can be used.
8. **K8 (proc connector):** the window side gives the pid for every client type. The process context can be read from `/proc/<pid>` at `shown` time. This is an input for re-evaluating K8.
