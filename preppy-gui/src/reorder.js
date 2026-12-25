// SPDX-License-Identifier: GPL-2.0-or-later
// Moving the rows of a list with the mouse and the keyboard
// (specs/profile-reorder FR-1001…FR-1004; preppy-spikes 08-reorder-dnd).
import GObject from 'gi://GObject';
import GLib from 'gi://GLib';
import Gdk from 'gi://Gdk?version=4.0';
import Graphene from 'gi://Graphene';
import Gtk from 'gi://Gtk?version=4.0';

import {dropIndex} from './order.js';

// A drag this near to the edge of the page scrolls it, in px and px per frame.
const EDGE = 48;
const SPEED = 10;

const CSS = `
row.preppy-drop-above { box-shadow: inset 0 3px 0 0 @accent_color; }
row.preppy-drop-below { box-shadow: inset 0 -3px 0 0 @accent_color; }
`;

let cssLoaded = false;

function loadCss(display) {
    if (cssLoaded)
        return;
    const provider = new Gtk.CssProvider();
    provider.load_from_string(CSS);
    Gtk.StyleContext.add_provider_for_display(display, provider, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION);
    cssLoaded = true;
}

// yIn is y of the widget from in the coordinates of the widget to.
function yIn(from, y, to) {
    const [, p] = from.compute_point(to, new Graphene.Point({x: 0, y}));
    return p.y;
}

// RowMover makes rows movable: all rows of one list inside a scrolled window.
// onMove(from, to, byKeyboard) gets indexes; to may be the same as from or,
// from the keyboard, outside the list.
export class RowMover {
    constructor(rows, onMove) {
        this._rows = rows;
        this._onMove = onMove;
        this._list = rows[0].get_parent();
        this._scroller = scrollerOf(rows[0]);
        this._from = -1; // the row being dragged
        this._to = -1; // where it was dropped
        this._y = 0; // the pointer in the scrolled window
        this._tick = 0;

        loadCss(rows[0].get_display());
        rows.forEach((row, i) => {
            this._addHandle(row, i);
            this._addKeys(row, i);
        });
        this._addDropTarget();
        this._addMotion();
    }

    _addHandle(row, index) {
        const handle = new Gtk.Image({
            icon_name: 'list-drag-handle-symbolic',
            tooltip_text: 'Drag, or press Alt+Up or Alt+Down, to change the launch order',
        });
        handle.set_cursor_from_name('grab');
        row.add_prefix(handle);

        const source = new Gtk.DragSource({actions: Gdk.DragAction.MOVE});
        source.connect('prepare', (_source, x, y) => {
            const [, p] = handle.compute_point(row, new Graphene.Point({x, y}));
            source.set_icon(new Gtk.WidgetPaintable({widget: row}), p.x, p.y);
            const value = new GObject.Value();
            value.init(GObject.TYPE_INT);
            value.set_int(index);
            return Gdk.ContentProvider.new_for_value(value);
        });
        source.connect('drag-begin', () => {
            this._from = index;
            this._to = -1;
        });
        source.connect('drag-end', () => {
            const to = this._to;
            this._from = this._to = -1;
            this._stopScroll();
            this._mark(-1);
            // Not in 'drop': onMove builds a new page, which would destroy the
            // source of a running drag.
            if (to >= 0)
                this._onMove(index, to, false);
        });
        handle.add_controller(source);
    }

    _addKeys(row, index) {
        const keys = new Gtk.ShortcutController();
        for (const [accel, delta] of [['<Alt>Up', -1], ['<Alt>Down', 1]]) {
            keys.add_shortcut(new Gtk.Shortcut({
                trigger: Gtk.ShortcutTrigger.parse_string(accel),
                action: Gtk.CallbackAction.new(() => {
                    this._onMove(index, index + delta, true);
                    return true;
                }),
            }));
        }
        row.add_controller(keys);
    }

    _addDropTarget() {
        const target = Gtk.DropTarget.new(GObject.TYPE_INT, Gdk.DragAction.MOVE);
        target.connect('drop', (_target, _value, _x, y) => {
            if (this._from < 0) // not a drag of this list
                return false;
            this._to = dropIndex(this._from, this._gapAt(y));
            return true;
        });
        this._list.add_controller(target);
    }

    // _addMotion watches a drag over the whole page: it marks the gap and
    // scrolls at the edges, also while the pointer does not move (FR-1003).
    _addMotion() {
        const motion = new Gtk.DropControllerMotion();
        const at = (_motion, _x, y) => {
            if (this._from < 0)
                return;
            this._y = y;
            this._markPointer();
            this._startScroll();
        };
        motion.connect('enter', at);
        motion.connect('motion', at);
        motion.connect('leave', () => {
            this._stopScroll();
            this._mark(-1);
        });
        this._scroller.add_controller(motion);
    }

    // _gapAt is the gap nearest to y of the list (order.js dropIndex).
    _gapAt(y) {
        const i = this._rows.findIndex(r => y < yIn(r, r.get_height() / 2, this._list));
        return i < 0 ? this._rows.length : i;
    }

    _markPointer() {
        const y = yIn(this._scroller, this._y, this._list);
        this._mark(y < 0 || y > this._list.get_height() ? -1 : this._gapAt(y));
    }

    // _mark shows where the row would be dropped; -1: nowhere.
    _mark(gap) {
        const last = this._rows.length - 1;
        this._rows.forEach((row, i) => {
            for (const [cls, on] of [['preppy-drop-above', i === gap], ['preppy-drop-below', i === last && gap === last + 1]]) {
                if (on)
                    row.add_css_class(cls);
                else
                    row.remove_css_class(cls);
            }
        });
    }

    _startScroll() {
        if (this._tick)
            return;
        this._tick = this._scroller.add_tick_callback(() => {
            const step = this._y < EDGE ? -SPEED : this._y > this._scroller.get_height() - EDGE ? SPEED : 0;
            if (step !== 0) {
                this._scroller.vadjustment.value += step;
                this._markPointer();
            }
            return GLib.SOURCE_CONTINUE;
        });
    }

    _stopScroll() {
        if (this._tick)
            this._scroller.remove_tick_callback(this._tick);
        this._tick = 0;
    }
}

export function scrollerOf(row) {
    return row.get_ancestor(Gtk.ScrolledWindow.$gtype);
}

// keepScroll gives a page that was just built the scroll position adj of the
// page it replaces. It is set before the first layout, with the old sizes:
// later, the new page would be seen at its start first.
export function keepScroll(scroller, adj) {
    const {value, lower, upper, page_size, step_increment, page_increment} = adj;
    scroller.vadjustment = new Gtk.Adjustment({lower, upper, page_size, step_increment, page_increment, value});
}

// laidOut resolves when widget has been through a layout: the first tick comes
// before it, the second after it.
export function laidOut(widget) {
    return new Promise(resolve => {
        let ticks = 0;
        widget.add_tick_callback(() => {
            if (++ticks < 2)
                return GLib.SOURCE_CONTINUE;
            resolve();
            return GLib.SOURCE_REMOVE;
        });
    });
}
