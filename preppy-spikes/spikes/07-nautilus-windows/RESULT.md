# Spike 07 · Nautilus: matching window paths to compositor windows, and reopening N windows

Related: `preppy/specs/record/requirements.md` FR-218 (open question: matching `/org/gnome/Nautilus/window/N`), `preppy/specs/restore/requirements.md` (Nautilus → `ShowFolders`), `docs/whiteboard.md` K5.
Date: 2026-12-18. Times are VM time. Nested headless shell (K11), no VM snapshot (user decision: not needed).

## Trigger

A user test on the VM: three Nautilus windows were recorded and restored; all three opened at the home folder.
`recording.json` had `locations: null, locations_ambiguous: true` on all three windows: `AttachLocations`
assigns locations only when exactly one Nautilus window is on screen.

## Question

1. Does `Meta.Window.get_gtk_window_object_path()` return the Nautilus window path on Wayland, and is it the same string as the key of `OpenWindowsWithLocations`?
2. Does `org.freedesktop.FileManager1.ShowFolders` open a new window per call / per URI?
3. How can Nautilus be made to open a folder in a **new** window over D-Bus?
4. How can a window with several tabs be restored?

## Setup

- `run.sh <stage>`: `dbus-run-session` + `gnome-shell --wayland --headless --no-x11 --virtual-monitor 1280x800`,
  `GSETTINGS_BACKEND=memory`, `XDG_DATA_HOME` under the spike dir. Nautilus is started in the nested session as
  `nautilus --gapplication-service` (pid from `$!`; the main session may run the same argv). Folders: `dirs/a..d` in the spike dir.
- `preppy-probe@local`: logs every window once a second when the list changes:
  `get_gtk_window_object_path()`, `get_gtk_application_object_path()`, `get_gtk_unique_bus_name()`, ids.
- Versions: GNOME nautilus 51.2, mutter 51 (`/usr/lib64/mutter-51/Meta-51.typelib` contains `get_gtk_window_object_path`).

Commands (on the VM):
```
bash ~/spikes/07-nautilus-windows/run.sh 1   # ShowFolders only
bash ~/spikes/07-nautilus-windows/run.sh 2   # org.gtk.Application.Open with/without hint "new-window"
bash ~/spikes/07-nautilus-windows/run.sh 3   # new windows, then ShowFolders for tabs
```

## Raw output (excerpts; `file://…/dirs/` shortened to the letter in stage 3)

Stage 1 (`raw/session-203828.log`):
```
ShowFolders ["…/a"]        → {'/org/gnome/Nautilus/window/1': ['…/a']}
ShowFolders ["…/b"]        → {'/org/gnome/Nautilus/window/1': ['…/a', '…/b']}
ShowFolders ["…/c","…/d"]  → {'/org/gnome/Nautilus/window/1': ['…/a', '…/b', '…/c', '…/d']}
ShowFolders ["…/a"]        → unchanged
[Preppy Probe] {"windows":[{"id":"3368724779","pid":5569,"app_id":"org.gnome.Nautilus.desktop",
  "gtk_application_id":"org.gnome.Nautilus","gtk_window_object_path":"/org/gnome/Nautilus/window/1",
  "gtk_application_object_path":"/org/gnome/Nautilus","gtk_unique_bus_name":":1.34","window_type":0,
  "transient_for":null,"client_type":0}]}
```

Stage 2 (`raw/session-2-*.log`):
```
ShowFolders ["…/a"]                           → window/1: [a]
org.gtk.Application.Open ["…/b"] "new-window" → window/2: [b], window/1: [a]
org.gtk.Application.Open ["…/c","…/d"] "new-window"
                                              → window/4: [d], window/3: [c], window/2: [b], window/1: [a]
org.gtk.Application.Open ["…/a"] ""           → unchanged (a is already open)
probe: gtk_window_object_path /org/gnome/Nautilus/window/1 … /4 (one per compositor window)
```

Stage 3 (`raw/session-3-*.log`):
```
Open ["a"] "new-window"   → window/1: [a]
Open ["b"] "new-window"   → window/2: [b], window/1: [a]
ShowFolders ["c","d"]     → window/2: [b, c, d], window/1: [a]
Open ["a"] "new-window"   → window/3: [a], window/2: [b, c, d], window/1: [a]
probe: window/1, window/2, window/3
```

## Result

| | |
|---|---|
| **1. Exact match is possible** | `get_gtk_window_object_path()` is filled on Wayland for every Nautilus window (`client_type` 0 = Wayland) and is exactly the key of `OpenWindowsWithLocations` (`/org/gnome/Nautilus/window/N`). With this value on the window record, each recorded window gets its own locations, with any number of Nautilus windows. |
| **2. `ShowFolders` adds tabs, not windows** | With a Nautilus window open, every `ShowFolders` call adds its URIs as **tabs** to an existing window (stage 1: one window with 4 tabs). An already open location is not opened again. So the current restore (`ShowFolders` per window) puts all windows into one window. |
| **3. New window: `org.gtk.Application.Open(uris, "new-window", {})`** | On `org.gnome.Nautilus` / `/org/gnome/Nautilus`, hint `"new-window"` opens **one new window per URI**, also when the location is already open (stage 3, last step). Without the hint an already open location only gets focus. |
| **4. Tabs: new window, then `ShowFolders` for the rest** | A list in `OpenWindowsWithLocations` is the tab list of one window, in tab order (`[b, c, d]`). After `Open([first], "new-window")`, `ShowFolders(rest)` added the rest as tabs to the window opened last (stage 3). |

**Unverified:**
- Which window `ShowFolders` adds tabs to in the main session when the user or another application changes focus between the two calls. In the headless shell it was the window opened last; this is likely "the active window", not checked in the Nautilus source.
- Behaviour of `org.gtk.Application.Open` when Nautilus is not running yet (D-Bus activation) — the nested Nautilus was started beforehand.
- X11 (Xwayland) Nautilus windows: not tried (Nautilus 51 runs on Wayland in the main session).
- Whether `OpenWindowsWithLocations` and `get_gtk_window_object_path()` behave the same in Nautilus 51.1 (design.md names 51.1; the VM has 51.2).

## Suggested effect on `docs/whiteboard.md`

- K5: Nautilus is a single-process application whose second window **can** be opened over D-Bus (`org.gtk.Application.Open` + `"new-window"`), with an exact window ↔ location match through `gtk_window_object_path`.

## VM state

- Created: `~/spikes/07-nautilus-windows/` (probe extension, `dirs/a..d`, `nested-data/`, `raw/` logs; ~450 KB).
- No sudo, no packages, no settings of the main session changed. After the runs `pgrep -af "headless|nautilus"` showed no leftover process.
