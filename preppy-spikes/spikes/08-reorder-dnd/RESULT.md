# Spike 08 · Reordering Adw rows: drag and drop, autoscroll, Alt+Up / Alt+Down

Related: `preppy/specs/profile-reorder/requirements.md` FR-1001…FR-1004, FR-1006.

Date: 2026-12-25. Environment: test VM (Fedora 45, GNOME Shell 51.2, gtk4 4.24.2, libadwaita 1.10.0, gjs 1.90.2).

## Question

Can the rows of the restore plan page (`AdwPreferencesPage` → `AdwPreferencesGroup` → `AdwActionRow`) be moved with the
mouse and the keyboard, if the whole page is built again after every move as `preppy-gui/src/mainWindow.js` does?

## Method

- `reorder.js`: the page with 14 fake rows; the daemon is a 300 ms delay. `app.js` starts it.
- `auto.js`: drives it with the virtual pointer and keyboard of `org.gnome.Mutter.RemoteDesktop`.
- `run-headless.sh`: a private D-Bus session and `mutter --headless`, so no window opens on the VM's desktop.
- Command: `ssh preppy-vm /tmp/preppy-reorder-spike/run-headless.sh`. Raw log and screenshots: `raw/`.

## Result

Yes. All checks passed in the last run:

```
PASS mark during the drag gap 3
PASS drag row 1 below row 3 2,3,1,4,5,6,7,8,9,10,11,12,13,14
PASS drop at the same position: no save
PASS drop outside the list: no save
PASS Esc: mark removed gap -1
PASS Esc: no save
PASS held at the lower edge: scrolled to the end 387 of 387
PASS dropped at the end 3,1,4,5,6,7,8,9,10,11,12,13,14,2
PASS scroll kept after the drop 387 -> 387
PASS Alt+Down 1, 2, 3; Alt+Up (position and focus)
PASS keyboard move past the edge: row visible and focused at 11
PASS focus ring
PASS Tab reaches a row Adw_ActionRow
PASS Alt+Up on the first row: no save
```

The user then ran `app.js` on the VM's desktop with a real mouse: no problem (user report, 2026-12-25).

(Orders repeated in the raw log are left out here.)

What the implementation needs:

| Point | Finding |
|---|---|
| Drag | `Gtk.DragSource` on a handle, `Gtk.DropTarget` on the parent list of the rows |
| Foreign drops | The value is a `GObject.TYPE_INT`, meant to keep other applications from dropping on the list (**unverified**) |
| When to move | On `drag-end`, not on `drop`: building the page in `drop` destroys the drag source, and GTK reports `drag-cancel` for a successful drop |
| Autoscroll | Own code: `Gtk.DropControllerMotion` on the scrolled window and a tick callback, which also scrolls while the pointer does not move |
| Scroll position | The new page has no size at first. The spike restores the position after the first layout, which shows the start of the list for a moment; the GUI gives the new page a copy of the old adjustment instead (`preppy-gui/src/reorder.js`) |
| Focus | `grab_focus()` on the new row, and `window.focus_visible = true`; without the second no focus ring is drawn |

## Unverified

- Autoscroll at the upper edge: same code, only the lower edge was run automatically.
- Touch screens and screen readers.
- `row.get_parent()` and `get_ancestor(Gtk.ScrolledWindow)` rely on the internal structure of libadwaita 1.10.
