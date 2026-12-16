# Spike 06 · Window placement: `frame_rect` origin, placement calls, timing

Related:
- `preppy/specs/restore/requirements.md` (draft): FR-303, FR-306 and the open question "placement API / frame_rect origin";
- `preppy/specs/record/requirements.md`: FR-219 (monitor geometry).

Earlier spikes: 05 (`frame_rect` unit is logical pixels).

Date: 2026-12-14. Environment: test VM (Fedora 45, GNOME Shell 51, `Meta-51.typelib`). Nested headless shell:
`--virtual-monitor 1280x800` ×2, `--no-x11`, separate D-Bus/XDG directories, `GSETTINGS_BACKEND=memory`.
The main session was not touched (before/after comparison identical, no leftover processes or directories).

## Method

- `placement-probe@local` extension: when enabled, it writes the monitor geometries and listens to the
  `window-created` signal on `global.display`. On the first window it:
  - tries `move_resize_frame(100,100,500,400)` at T0 (at creation time),
  - writes the state on the `shown` signal and 1 s later,
  - then applies the steps in order; writes the state right after each step and 0.7 s (runs 2 and 3: 1.5 s) later.
- `app.js`: a 400x300 single-window Gtk 4 application (`io.github.bakiatmaca.Spike06`). In run 3 the client itself
  requests `maximize()` at 30 s and `fullscreen()` at 32 s (cross-check).
- Running: `spikes/06-placement/run-nested.sh`. Raw logs: `raw/nested-*.shell.log`.

## Result (summary)

| Question | Result | Evidence |
|---|---|---|
| `frame_rect` origin | **Global logical coordinate.** Monitor 1 = `1280,0 1280x800`; `move_frame(1330,60)` → `rect=1330,60`, `mon=1` | Run 1, "move_frame" line |
| Reading monitor geometry | **Works:** `get_n_monitors`, `get_monitor_geometry(i)`, `get_monitor_scale(i)`, `get_primary_monitor` | Run 1, first lines |
| `move_frame(true, x, y)` | **Works, immediately** (`frame_rect` up to date in the same loop iteration) | Run 1 |
| `move_resize_frame(true, x, y, w, h)` | **Works, asynchronously.** Right after, the old value; 0.7 s later `200,150 640x480`. It waits for the client's confirmation (configure ack) | Run 1 |
| `move_to_monitor(i)` | **Works, immediately.** Roughly keeps the position relative to the monitor (`1330,60` → `50,87` → `1330,59`): a drift of a few pixels, for an exact position `move_frame` is needed afterwards | Run 1 |
| `change_workspace_by_index(i, false)` | **Works, immediately.** If needed, first `workspace_manager.append_new_workspace(false, t)` | Run 1 |
| `minimize` / `unminimize` | **Works, immediately** | Runs 1–3 |
| `make_above` / `unmake_above` | **Works, immediately** | Runs 1–3 |
| `activate(t)` | **Works** (`focus=true`) | Runs 1–3 |
| `maximize` / `unmaximize` (GNOME 51 API) | **Signature changed:** no arguments (passing `Meta.MaximizeFlags` gives the warning "Too many arguments … expected 0"). State: `is_maximized()`. **The effect could not be verified in this environment**: it did not maximize either from the extension or from the client itself (`Gtk.Window.maximize()`) | Runs 2, 3 |
| `make_fullscreen` / `unmake_fullscreen` | **The effect could not be verified in this environment** (the client's own request had no effect either) | Runs 2, 3 |
| Placement at creation time (T0) | **The position is ignored, the size is applied.** At T0 `rect=0,0 0x0`; the requested 500x400 size came through but the position was centered by the initial placement (`390,216`). mutter warning: `meta_window_move_resize_internal: runtime check failed: (priv->is_ready)` | Run 1, "T0" and "shown" lines |
| Placement after `shown` | **Works** (all the moves above came after `shown`+1 s) | Runs 1–3 |

## Interpretation and recommendation for restore

1. The recorded `frame_rect` is a global coordinate; on restore the proportional scaling (FR-303) must be done relative
   to the monitor by subtracting the monitor's `x,y` origin, and then the origin of the target monitor must be added.
2. Placement must be done **after** the window's `shown` signal (at `window-created` time the position is lost).
3. Order: `change_workspace_by_index` → `move_to_monitor` → `move_resize_frame` (global coordinate) →
   state flags (maximize/fullscreen/minimize/above) → last, `activate` in the recorded stacking order.
   Since `move_resize_frame` is asynchronous, the result must be checked at least ~0.5–1 s later.
4. Maximize and fullscreen did not work in the headless nested shell, not even from the client; this looks like
   a limit of the environment (`priv->is_ready` warnings), not of the mutter API. **It must be verified in a real session**
   (open point; a spike in the main session needs the user's approval).
5. These calls can only be made from inside the shell → the extension needs a new method (e.g. `PlaceWindow`);
   this is a `docs/protocol.md` contract change and needs the user's approval.

## Open points

- Do maximize / fullscreen work in a real session? (`maximize()` with no arguments, `is_maximized()`.)
- The cause of the few-pixel drift after `move_to_monitor` (may be the top bar / work area constraint); not a problem on
  restore, since `move_resize_frame` gives the exact position.
