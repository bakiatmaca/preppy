# Spike 04 · Two-snapshot model: the `stable_sequence` and `get_id()` assumptions

Related: `docs/whiteboard.md` → B · Recording → "💡 Suggestion: Two-snapshot model" (verification method 1-3), To verify on the VM, Open questions "Recording model". Earlier spikes: `spikes/03a-ext-loop/` (K11), `spikes/03b-windows/` (sensor, nested session scripts).
Date: 2026-12-14. Times are VM time. The user restored the VM to its baseline snapshot.

## Question

1. Is `get_stable_sequence()` a single display-wide, monotonically increasing counter, and does it give the opening order of the windows?
2. Is `get_id()` reused within a session? (The Start/Stop difference relies on this value.)
3. Does the Start/Stop difference give only the windows "opened during the recording and still open"?

## Result (summary)

| Assumption | Result | Evidence |
|---|---|---|
| **(1) `stable_sequence` is a single display-wide monotonic counter and gives the opening order** | **Verified**, with this definition: "opening" = the moment mutter creates the `MetaWindow` object. | Source: a single `guint32` counter in `MetaDisplay`, the only place that writes it is `++` (`window.c#L1279`), no reset. Empirical: in two runs, with three applications and two processes, seq 1→5 exactly matches the real opening order. |
| **(2) `get_id()` is not reused within a session** | **Verified**, valid within the same shell process. | Source: a `static` base (random) + a `static` counter `last++` (`display.c#L3187-L3197`), the only caller is `window.c#L1292`. Empirical: the closed ids (`…823`, `…824` / `…094`, `…095`) did not appear on later windows. For every window `id = base + seq − 1`. |
| **Start/Stop difference** | **The same** as the expected set (in both runs). | Stop − Start = {te2, calc2, te3}. te1, opened and closed during the recording, is not in the result. calc1, open before the recording, is not in the difference; since it was closed during the recording, it shows up in Start − Stop. |

**Two constraints (from the source; not verified empirically):**

- **a) Hide/show counts as a new window.** If a Wayland client hides a window and shows it again (unmap with a null buffer, then map again), mutter creates **a new `MetaWindow`**: a new id and a new seq (`xdg-shell.c#L976-L981` → `#L1143-L1163`). On X11 too the `MetaWindow` is created at map time. Result: a window that was open before Start and is hidden and shown again during the recording appears as a "new window" at Stop. Its seq also reflects the moment it was shown again.
- **b) If the shell restarts, the values are reset.** Seq starts again from 1, the id base becomes a new `g_random_int()`. This is the same as the "if the shell restarts, the recording is invalid" risk in the whiteboard. To detect it, a shell instance marker must be kept at Start (see the suggestions).

**Extra finding: the nested session affected the main session.** 230 ms after the first nested shell started, `xdg-document-portal.service` in the main session exited with exit code 21 and the `/run/user/1000/doc` mount was lost. With the user's approval the service was restarted and the mount came back. This showed that the doc-portal conflict left as "not verified" in 03b is real. The mechanism was not verified.

## Source references (mutter 51.2)

Upstream tag `51.2` (the local copy was downloaded in 03a; Fedora patches were not examined). On the VM `mutter-51.2-1.fc45`.

1. **Counter:** [`src/core/display-private.h#L102-L109`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/display-private.h#L102). The `MetaDisplay` field `guint32 window_sequence_counter`. Comment: *"incremented for each #MetaWindow created. This is exposed by meta_window_get_stable_sequence() but is otherwise not used inside mutter."*
2. **Assignment:** [`src/core/window.c#L1276-L1279`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L1276). In `meta_window_constructed()`, `window->stable_sequence = ++display->window_sequence_counter;`. Nothing else writes the counter (`grep window_sequence_counter src` → only this line and the definition). The counter starts zeroed through `g_object_new (META_TYPE_DISPLAY)` ([`display.c#L790`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/display.c#L790)). So the first window's seq is 1; the same empirically. No reset. A `guint32` overflow happens after 2³² windows, negligible in practice.
3. **Documented contract:** [`window.c#L6761-L6778`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L6761): *"The stable sequence number is a monotonicially increasing unique integer assigned to each #MetaWindow upon creation."* gnome-shell 51.1 also sorts the windows in the overview by it ([`js/ui/workspace.js#L816`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/workspace.js#L816), [`#L864`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/ui/workspace.js#L864)).
4. **Window id:** [`window.c#L1292`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L1292) `window->id = meta_display_generate_window_id (display);`. This is 13 lines after the seq assignment, in the same function. The generator [`display.c#L3186-L3197`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/display.c#L3186):
   ```c
   static uint64_t base_window_id;
   static uint64_t last_window_id;
   if (!base_window_id)
     base_window_id = g_random_int () + 1;
   /* We can overflow here, that's fine */
   return (base_window_id + last_window_id++);
   ```
   The only caller is `window.c#L1292`. The base is at most 2³², the value is `uint64`, so an overflow needs ~2⁶⁴ windows. When a window closes, its id is not released. The base being `static` means that the values are valid for the life of the process: if the shell restarts, a new random base is chosen. `get_id()`: [`window.c#L8133-L8144`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/window.c#L8133).
5. **When is the `MetaWindow` created? (the "opening" moment)**
   - **Wayland:** with the `xdg_surface.get_toplevel` request ([`wayland/meta-wayland-xdg-shell.c#L2291-L2329`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/wayland/meta-wayland-xdg-shell.c#L2291)). This request runs the chain `meta_wayland_xdg_surface_reset` → `meta_wayland_xdg_toplevel_reset` → `meta_window_wayland_new` ([`#L1143-L1163`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/wayland/meta-wayland-xdg-shell.c#L1143), [`meta-window-wayland.c#L1332-L1345`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/wayland/meta-window-wayland.c#L1332)). This moment is **before** the first buffer and before `shown`.
   - **Wayland remap:** [`xdg-shell.c#L976-L981`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/wayland/meta-wayland-xdg-shell.c#L976). When `!surface->buffer && first_buffer_attached`, the same reset runs: the old window is destroyed and **a new `MetaWindow`** (new seq and id) is created. `xdg_popup` also creates a `MetaWindow` ([`#L1388-L1391`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/wayland/meta-wayland-xdg-shell.c#L1388)) and increments the counter. This leaves gaps in the seq sequence but does not break the ordering.
   - **X11:** `meta_window_x11_new` at `MapRequest` / `MapNotify` time ([`x11/events.c#L1415`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/x11/events.c#L1415), [`#L1473`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/x11/events.c#L1473); [`x11/window-x11.c#L3836`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/x11/window-x11.c#L3836)).
6. **Closing a window (test helper):** `meta_window_delete (window, timestamp)` ([`src/meta/window.h#L306-L307`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/meta/window.h#L306), [`src/core/delete.c#L116-L124`](https://gitlab.gnome.org/GNOME/mutter/-/blob/51.2/src/core/delete.c#L116)). It calls the `delete` method of the window class; on Wayland this means `xdg_toplevel.close`, i.e. the same path as the close button.

## Environment

- VM: Fedora 45, gnome-shell 51.1, mutter 51.2, gnome-text-editor 51.0, gnome-calculator 51.1.
- Before installation (baseline): `enabled-extensions=['background-logo@fedorahosted.org']`, `disabled-extensions=[]`, no `~/.local/share/gnome-shell/extensions`.
- No extension was installed in the main session. In the main session there was a Calculator (pid 47238) the user had opened earlier; it was not touched.

## Program

- `preppy-snap@local/`: the model's extension.
  - **No event subscription.** At `enable()` time it writes **a single line** of JSON for `global.display.list_all_windows()`: `{t, ev:"snapshot", windows:[{id, seq, pid, tracker_app, gtk_app_id, type, transient_for, title}]}`.
  - `disable()` is empty.
  - Snapshot = `gnome-extensions disable` + `enable`. The command took ~140-250 ms.
- `preppy-closer@local/`: **a test helper only**, not part of the model (with the user's approval). At `enable()` time it picks the Text Editor `NORMAL` window with the lowest `stable_sequence`, writes a `{ev:"close", target}` line and calls `Meta.Window.delete(global.get_current_time())`.
  - Reason: there is no input in the nested headless shell. Text Editor's window actions are empty on D-Bus (`org.gtk.Actions.List /org/gnome/TextEditor/window/N` → `@as []`). The only suitable application-level action is `quit`, and that closes all windows (`raw/discover-184055.steps.log`). Unsafe mode could not be used because of the constraints.
- `run.sh <discover|main>`: a one-shot scenario running in the foreground.
  - Isolation the same as 03a/03b: `dbus-run-session`, `GSETTINGS_BACKEND=memory`, `XDG_DATA_HOME=~/spikes/04-snapshot-model/nested-data`, `gnome-shell --wayland --no-x11 --headless --virtual-monitor 1280x800`.
  - Each step is written to `raw/<scenario>-<time>.steps.log` with a millisecond timestamp. The shell output (snapshot lines included) is in `raw/<scenario>-<time>.shell.log`.
  - Applications are started with `setsid <cmd> &`, the pid is taken from `$!`. After each step it waits 3 s.
  - At the end the application pids and the shell are killed, `nested-data` is deleted.
- Calculator was closed with SIGTERM (the user approved: "SIGTERM is enough").

## Commands run

```bash
# local → VM
ssh preppy-vm 'mkdir -p ~/spikes/04-snapshot-model'
scp -qr run.sh preppy-snap@local preppy-closer@local preppy-vm:~/spikes/04-snapshot-model/
# discovery (the way to close a window)
ssh preppy-vm 'bash ~/spikes/04-snapshot-model/run.sh discover </dev/null'
# main scenario, twice
ssh preppy-vm 'bash ~/spikes/04-snapshot-model/run.sh main </dev/null'
# leftover process check (after each run)
ssh preppy-vm 'pgrep -af "gnome-shell --wayland|dbus-run-session|gnome-text-editor|run.sh" | grep -v pgrep || echo NO-LEFTOVER'
scp -q 'preppy-vm:~/spikes/04-snapshot-model/raw/*' raw/
```

**Errors and fixes:**
- **Discovery run 1 (`discover-184019`):** the pid was taken with `pgrep -n -f "gnome-text-editor --new-window"`. This pattern matched the command line of the script's own `bash -c` process (pid 49290). The cleanup stage killed the script's own shell and the `shell exit` line was not written. Checked right after: the nested shell, the wayland-1 socket and the applications were gone. The way to get the pid was changed to `$!`.
- **`main-184251`:** `STAMP` had not been passed to the inner shell, so the time was missing from the names of the `.app-*.out` files. The files were renamed by hand (locally and on the VM), the script was fixed.

## Raw output

### Main scenario, run 1 (`raw/main-184251.steps.log`, `raw/main-184251.shell.log`)

```
18:42:53.714 ACTION calc1: gnome-calculator                 pid=51967
18:42:56.724 SNAPSHOT START
18:42:56.974 ACTION te1: gnome-text-editor                  pid=52064
18:42:59.987 SNAPSHOT after-te1
18:43:00.125 ACTION close calc1: kill -TERM 51967
18:43:03.132 SNAPSHOT after-close-calc1
18:43:03.280 ACTION te2: gnome-text-editor --new-window     pid=52206 (launcher; forwarded to 52064 and exited)
18:43:06.290 SNAPSHOT after-te2
18:43:06.438 ACTION calc2: gnome-calculator                 pid=52260
18:43:09.448 SNAPSHOT after-calc2
18:43:09.595 ACTION close te window: preppy-closer@local
18:43:12.737 SNAPSHOT after-close-te
18:43:12.761 ACTION te3: gnome-text-editor --new-window     pid=52411 (launcher)
18:43:15.771 SNAPSHOT STOP
18:43:15.934 app pids alive before kill: 52064 52260
```
Snapshot lines (`[Preppy Snap]`; in the order `list_all_windows()` returned, shortened: `seq id pid tracker_app`; all `type NORMAL`, `transient_for null`):
```
START             1 1415286823 51967 Calculator
after-te1         2 1415286824 52064 TextEditor | 1 1415286823 51967 Calculator
after-close-calc1 2 1415286824 52064 TextEditor
after-te2         2 1415286824 52064 TextEditor | 3 1415286825 52064 TextEditor
after-calc2       2 …824 | 3 …825 | 4 1415286826 52260 Calculator
[Preppy Closer]   {"ev":"close","target":{"id":"1415286824","seq":2,"pid":52064}}
after-close-te    3 …825 | 4 …826
STOP              5 1415286827 52064 TextEditor | 3 1415286825 52064 TextEditor | 4 1415286826 52260 Calculator
```
Full line example (STOP):
```
GNOME Shell-Message: 18:43:15.918: [Preppy Snap] {"t":1797262995918,"ev":"snapshot","windows":[{"id":"1415286827","seq":5,"pid":52064,"tracker_app":"org.gnome.TextEditor.desktop","gtk_app_id":"org.gnome.TextEditor","type":"NORMAL","transient_for":null,"title":"New Document (Draft) - Text Editor"},{"id":"1415286825","seq":3,…},{"id":"1415286826","seq":4,"pid":52260,"tracker_app":"org.gnome.Calculator.desktop","gtk_app_id":"org.gnome.Calculator",…,"title":"Calculator"}]}
```
`list_all_windows()` **does not return in seq order** (STOP: 5, 3, 4). Sorting is the consumer's job.

### Main scenario, run 2 (`raw/main-184338.*`)

The same steps. In seq order:
```
START             1 4114001094 53369 Calculator
after-te1         1 …094 | 2 4114001095 53466 TextEditor
after-close-calc1 2 …095
after-te2         2 …095 | 3 4114001096 53466 TextEditor
after-calc2       2 …095 | 3 …096 | 4 4114001097 53661 Calculator
[Preppy Closer]   target id 4114001095 seq 2 pid 53466
after-close-te    3 …096 | 4 …097
STOP              3 …096 | 4 …097 | 5 4114001098 53466 TextEditor
```

### Discovery (`raw/discover-184055.steps.log`)
```
org.gtk.Actions.List /org/gnome/TextEditor (app)
(['shortcuts', 'about', 'help', 'quit', 'new-window', 'remove-recent', 'style-scheme', 'clear-history'],)
org.gtk.Actions.List /org/gnome/TextEditor/window/1
(@as [],)
org.gtk.Actions.List /org/gnome/TextEditor/window/2
(@as [],)
```

### mutter warning while closing (in both runs)
```
(gnome-shell:51288): libmutter-WARNING **: 18:43:09.608: Tried to ping window W1 (New Document (Draft) - Text Editor) with a bad serial! Not allowed.
```
It comes from the line `meta_window_check_alive (window, timestamp)` in `delete.c#L123`. Probable cause: `global.get_current_time()` returns 0 because it is called outside an event (not verified). The window closed anyway (after-close-te).

### Main session: document portal (`raw/docportal-restore.txt` and journal)
```
Dec 14 18:40:19.529600 fedora systemd[11796]: xdg-document-portal.service: Main process exited, code=exited, status=21/n/a
Dec 14 18:40:19.529748 fedora systemd[11796]: xdg-document-portal.service: Failed with result 'exit-code'.
```
The nested shell of `discover-184019` was started at 18:40:19.303. There was no other failed unit in the main session (`systemctl --user list-units --state=failed`). Fixed with the user's approval:
```
$ systemctl --user reset-failed xdg-document-portal.service && systemctl --user start xdg-document-portal.service
rc=0
active
/run/user/1000/doc portal fuse.portal rw,nosuid,nodev,relatime,user_id=1000,group_id=1000
(no failed units)
```

## Comparison

### Opening time ↔ `stable_sequence` ↔ id

`base` = the first window's id − 1. 1415286822 in run 1, 4114001093 in run 2. The base changes from run to run (`g_random_int`).

| Opening (action time) | Window | pid | Run 1 seq / id | Run 2 time | Run 2 seq / id | Closing | At Start | At Stop |
|---|---|---|---|---|---|---|---|---|
| 18:42:53.714 | calc1 (before the recording) | 51967 / 53369 | 1 / …823 | 18:43:40.092 | 1 / …094 | SIGTERM 18:43:00.125 / 18:43:46.505 | ✔ | — |
| 18:42:56.974 | te1 (primary instance) | 52064 / 53466 | 2 / …824 | 18:43:43.334 | 2 / …095 | closer 18:43:09.595 / 18:43:55.964 | — | — |
| 18:43:03.280 | te2 (`--new-window`) | 52064 / 53466 | 3 / …825 | 18:43:49.655 | 3 / …096 | — | — | ✔ |
| 18:43:06.438 | calc2 | 52260 / 53661 | 4 / …826 | 18:43:52.807 | 4 / …097 | — | — | ✔ |
| 18:43:12.761 | te3 (`--new-window`) | 52064 / 53466 | 5 / …827 | 18:43:59.147 | 5 / …098 | — | — | ✔ |

- **Order:** the seq order is the same as the opening order in both runs. The counter is single across two different applications and processes: calc and te windows interleave and seq is consecutive.
- **Reuse:** the closed `…823`/`…824` (run 1) and `…094`/`…095` (run 2) did not appear on later windows. Windows opened after a close always got a new value (te3 → seq 5).
- **id ↔ seq:** for every window `id = base + seq − 1`. This is consistent with the two values being assigned one after the other in the same function in the source. I note the link only as an observation; the model must not rely on it.

### Start/Stop difference and the expected set

| Set | Expected | Run 1 | Run 2 |
|---|---|---|---|
| Stop − Start ("opened during the recording and still open") | te2, calc2, te3 | {…825, …826, …827} = te2, calc2, te3 ✔ | {…096, …097, …098} ✔ |
| Start ∩ Stop ("already open and still open") | ∅ (calc1 closed) | ∅ ✔ | ∅ ✔ |
| Start − Stop ("open before, closed during the recording") | calc1 | {…823} ✔ | {…094} ✔ |
| Opened and closed during the recording (te1) | not in the difference | absent ✔ | absent ✔ |
| Opening order (Stop − Start, by seq) | te2 < calc2 < te3 | 3 < 4 < 5 ✔ | 3 < 4 < 5 ✔ |

## Suggestion: can the model become a decision?

**Yes, with these extra conditions.** Steps 1 (source) and 2 (empirical) of the verification method in the whiteboard came out positive.

1. **Definition of "opening order":** what is meant is mutter's `MetaWindow` creation order (Wayland: the moment the `xdg_toplevel` is created; X11: the map moment). This is a few ms before the moment the user sees the first image. But it is not the order in which the processes start: an application that starts earlier but opens its window later is ordered later. That is also what is right for Principle 1 (net result).
2. **The hide/show case:** a window that was open before Start and is hidden and shown again during the recording appears as "new" in the difference (source; not verified). If this is to be accepted, it should be written in the open questions. If not, a warning "the same application had a window at Start" could be produced at Stop by matching (pid, AppID).
3. **Detecting a shell restart:** at Start, a shell instance marker should be kept along with the ids and seqs. For example the gnome-shell pid, or the largest seq + id pair at Start: if at Stop "the same id has a different seq" or "the max seq got smaller", the recording is invalid. Which of these is enough was not verified.
4. **Sorting is done by the consumer:** `list_all_windows()` returns unordered (run 1 STOP: 5, 3, 4). For the opening order, sorting by seq is needed.
5. **Practical information:** a snapshot through disable+enable took ~140-250 ms. The real product will not use this route but the extension's own read method (whiteboard: "its own `GetWindows`").

With these conditions I see nothing against withdrawing K8 and updating B · Recording / A · Infrastructure. The decision is the user's.

## Not verified

- **Hide/show (unmap/remap) → a new `MetaWindow`:** seen only in the source. Not tried with an application that hides its window and shows it again (e.g. those with a "run in background" option, GTK `hide()`/`present()`).
- **seq going back to 1 and the id base changing on a shell restart:** between nested runs the base changed (1872145929, 146391470, 1415286822, 4114001093) and each run started from seq 1. But the shell was not restarted in the main session. What happens to the clients when the shell crashes on Wayland is a separate topic, not tried.
- **Near-simultaneous openings:** there were 3 s between the steps. In races at the ms level, seq does not have to match the order the user perceives (each race depends on the `get_toplevel` time of its own client). Not tried.
- **An X11 (Xwayland) window** was not in this scenario (`--no-x11`; in 03b nested X11 hung). "Creation at map time" on X11 was seen only in the source.
- **Transient dialogs and popups:** not in the scenario. That popups increment the counter is from the source; it leaves gaps in the seq sequence. Whether they appear in `list_all_windows()` was not observed in this spike.
- The model was not tried **in the main session** (constraint: do not touch the main session). In the main session in 03b the window ids were consecutive in the range `3352265278…282`; seq was not logged in that spike.
- **The mechanism of the document portal conflict:** the guess is that the nested `xdg-desktop-portal`/`xdg-document-portal` touches the `/run/user/1000/doc` mount under the same `XDG_RUNTIME_DIR`, but this was not verified. The meaning of exit code 21 was not examined. Whether the same thing happened in 03b (in that spike the main portal had restarted at the 18:05 login) is unknown.
- **Whether `global.get_current_time()` returns 0 outside an event** (the cause of the mutter ping warning): not verified. It only affects the test helper.

## Changes left on the VM

- `~/spikes/04-snapshot-model/`: `run.sh`, `preppy-snap@local/`, `preppy-closer@local/`, `raw/` (discovery and main run logs). `nested-data/` was deleted by the script.
- **Main session:** `xdg-document-portal.service` exited at 18:40:19 because of the nested session. **Restarted with the user's approval** (`reset-failed` + `start`): `active`, `/run/user/1000/doc` mounted again. No change other than the service running as a new instance.
- `~/.config/ibus/bus/8b82cbab50b847398c4144a63113d58c-unix-wayland-1`: updated or created by the nested session at 18:43. **Deleted** with the user's approval. The main session's `…-unix-wayland-0` file is in place.
- No extension was installed in the main session. gsettings did not change (`enabled-extensions=['background-logo@fedorahosted.org']`, `disabled-extensions=@as []`, last check 18:45).
- No leftover processes: after each run `pgrep -af "gnome-shell --wayland|dbus-run-session|gnome-text-editor|run.sh"` → empty. The Calculator with pid 47238 in the main session is not from this spike.
- No sudo, package installation or unsafe mode was used.

## Suggestion for the whiteboard (the whiteboard was not changed)

1. **B · Recording → Two-snapshot model:**
   - The "unverified assumption" line can be updated to "verified (Spike 04)".
   - The definition "Opening order = `MetaWindow` creation order (Wayland `xdg_toplevel`, X11 map)" can be added.
   - "A window that is hidden and shown again counts as new (source, not verified)" and "`list_all_windows()` is unordered, must be sorted by seq" can be added to the loss/risk column.
   - Step 3 of the verification method ("becomes a decision") can now be left to the user's decision.
2. **Shell restart risk:** the suggestion to keep a shell instance marker at Start can be added.
3. **To verify on the VM:**
   - The "Two-snapshot model" item can be checked off.
   - New items: a new id on hide/show; id/seq behaviour when the shell restarts in the main session.
4. **Open questions → "Recording model: event stream or two snapshots?"** The prerequisite is met. Only the decision and whether to accept the hide/show case remain open.
5. **Note for K11 (nested shell):** the isolation is not complete. The nested session stopped `xdg-document-portal` in the main session and broke the `/run/user/1000/doc` mount. Preventing the nested session from starting portal services, or using a separate `XDG_RUNTIME_DIR`, should be examined (not verified). This answers the "not verified" item in 03b.
