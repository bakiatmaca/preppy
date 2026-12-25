// SPDX-License-Identifier: GPL-2.0-or-later
// Spike 08: reordering Adw rows by drag and drop and with Alt+Up / Alt+Down.
// Fake data; the "daemon" is a 300 ms delay.
import GObject from 'gi://GObject';
import GLib from 'gi://GLib';
import Gdk from 'gi://Gdk?version=4.0';
import Gtk from 'gi://Gtk?version=4.0';
import Adw from 'gi://Adw?version=1';
import Graphene from 'gi://Graphene';

const EDGE = 48; // px at the edge of the list where a drag scrolls it
const SPEED = 10; // px per frame
const CSS = `
row.drop-above { box-shadow: inset 0 3px 0 0 @accent_color; }
row.drop-below { box-shadow: inset 0 -3px 0 0 @accent_color; }
`;

export const sleep = ms => new Promise(r => GLib.timeout_add(GLib.PRIORITY_DEFAULT, ms, () => {
    r();
    return GLib.SOURCE_REMOVE;
}));

export class Spike {
    constructor(app, count) {
        this.names = Array.from({length: count}, (_, i) => `App ${i + 1}`);
        this.saves = 0; // calls to the "daemon"
        this.busy = false;
        this.nav = new Adw.NavigationView();
        this.pageNav = new Adw.NavigationPage({title: 'work', tag: 'plan'});
        this.nav.add(this.pageNav);
        this.win = new Adw.ApplicationWindow({application: app, default_width: 520, default_height: 600, content: this.nav});
        const css = new Gtk.CssProvider();
        css.load_from_string(CSS);
        Gtk.StyleContext.add_provider_for_display(this.win.get_display(), css, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION);
        this.build();
    }

    // build replaces the whole page, as mainWindow.js _showPlan does.
    build() {
        const prefs = new Adw.PreferencesPage();
        const group = new Adw.PreferencesGroup({title: 'Restore plan: work', description: 'Spike 08, fake data'});
        this.rows = this.names.map((name, i) => {
            const row = new Adw.ActionRow({title: name, subtitle: 'exec: something', use_markup: false});
            if (this.names.length > 1)
                this.makeMovable(row, i);
            row.add_suffix(new Gtk.Button({icon_name: 'user-trash-symbolic', valign: Gtk.Align.CENTER, css_classes: ['flat']}));
            group.add(row);
            return row;
        });
        prefs.add(group);
        const more = new Adw.PreferencesGroup();
        more.add(new Gtk.Button({label: 'Add applications', halign: Gtk.Align.CENTER, css_classes: ['pill']}));
        prefs.add(more);
        const view = new Adw.ToolbarView({content: prefs});
        view.add_top_bar(new Adw.HeaderBar());
        this.pageNav.set_child(view);

        this.list = this.rows[0].get_parent();
        this.scroller = this.rows[0].get_ancestor(Gtk.ScrolledWindow.$gtype);
        this.makeDropArea();
    }

    makeMovable(row, index) {
        const handle = new Gtk.Image({icon_name: 'list-drag-handle-symbolic', tooltip_text: 'Drag to change the launch order'});
        handle.set_cursor_from_name('grab');
        row.add_prefix(handle);
        row.handle = handle;

        const source = new Gtk.DragSource({actions: Gdk.DragAction.MOVE});
        source.connect('prepare', (_s, x, y) => {
            if (this.busy)
                return null;
            const [, p] = handle.compute_point(row, point(x, y));
            source.set_icon(new Gtk.WidgetPaintable({widget: row}), p.x, p.y);
            // An int is not serializable: other applications cannot drop one.
            const v = new GObject.Value();
            v.init(GObject.TYPE_INT);
            v.set_int(index);
            return Gdk.ContentProvider.new_for_value(v);
        });
        source.connect('drag-begin', () => {
            this.dropped = undefined;
            print('drag-begin', index);
        });
        source.connect('drag-cancel', (_s, _d, reason) => {
            print('drag-cancel', reason);
            return false;
        });
        source.connect('drag-end', () => {
            this.stopScroll();
            this.mark(-1);
            print('drag-end');
            // Not in 'drop': the new page would destroy the source of a
            // running drag, and GTK reports it as cancelled.
            if (this.dropped !== undefined)
                this.move(index, this.dropped, false);
        });
        handle.add_controller(source);

        const keys = new Gtk.ShortcutController();
        for (const [accel, delta] of [['<Alt>Up', -1], ['<Alt>Down', 1]]) {
            keys.add_shortcut(new Gtk.Shortcut({
                trigger: Gtk.ShortcutTrigger.parse_string(accel),
                action: Gtk.CallbackAction.new(() => {
                    print('key', accel, index);
                    this.move(index, index + delta, true);
                    return true;
                }),
            }));
        }
        row.add_controller(keys);
    }

    makeDropArea() {
        const target = Gtk.DropTarget.new(GObject.TYPE_INT, Gdk.DragAction.MOVE);
        target.connect('drop', (_t, value, _x, y) => {
            const gap = this.gapAt(y);
            print('drop', value, 'gap', gap);
            this.dropped = gap > value ? gap - 1 : gap;
            return true;
        });
        this.list.add_controller(target);

        // The motion of the whole page: marks the gap and scrolls at the edges.
        const motion = new Gtk.DropControllerMotion();
        const at = (_m, _x, y) => {
            this.y = y;
            this.startScroll();
            this.markPointer();
        };
        motion.connect('enter', at);
        motion.connect('motion', at);
        motion.connect('leave', () => {
            this.stopScroll();
            this.mark(-1);
        });
        this.scroller.add_controller(motion);
    }

    // gapAt: the gap (0 … n) nearest to y in the list.
    gapAt(y) {
        for (const [i, r] of this.rows.entries()) {
            const [, b] = r.compute_bounds(this.list);
            if (y < b.get_y() + b.get_height() / 2)
                return i;
        }
        return this.rows.length;
    }

    markPointer() {
        const [, p] = this.scroller.compute_point(this.list, point(0, this.y));
        this.mark(p.y < 0 || p.y > this.list.get_height() ? -1 : this.gapAt(p.y));
    }

    mark(gap) {
        this.gap = gap;
        for (const [i, r] of this.rows.entries()) {
            r.remove_css_class('drop-above');
            r.remove_css_class('drop-below');
            if (i === gap)
                r.add_css_class('drop-above');
            else if (gap === this.rows.length && i === gap - 1)
                r.add_css_class('drop-below');
        }
    }

    startScroll() {
        this.tick ??= this.scroller.add_tick_callback(() => {
            const h = this.scroller.get_height();
            const d = this.y < EDGE ? -SPEED : this.y > h - EDGE ? SPEED : 0;
            if (d !== 0) {
                this.scroller.vadjustment.value += d;
                this.markPointer();
            }
            return GLib.SOURCE_CONTINUE;
        });
    }

    stopScroll() {
        if (this.tick)
            this.scroller.remove_tick_callback(this.tick);
        this.tick = undefined;
    }

    async move(from, to, keepFocus) {
        if (this.busy || to === from || to < 0 || to >= this.names.length)
            return;
        this.busy = true;
        this.saves++;
        const scroll = this.scroller.vadjustment.value;
        this.nav.sensitive = false;
        await sleep(300); // the daemon: save and make a new plan
        this.names.splice(to, 0, ...this.names.splice(from, 1));
        this.build();
        this.nav.sensitive = true;
        // The new page has no size before its first layout.
        await this.laidOut();
        this.scroller.vadjustment.value = scroll;
        if (keepFocus) {
            this.rows[to].grab_focus();
            // grab_focus() alone does not draw the focus ring.
            this.win.focus_visible = true;
        }
        this.busy = false;
        print('moved', from, '->', to, 'scroll', scroll, '->', this.scroller.vadjustment.value);
    }

    laidOut() {
        return new Promise(resolve => {
            const adj = this.scroller.vadjustment;
            if (adj.upper > adj.page_size && adj.page_size > 0) {
                resolve();
                return;
            }
            let frames = 0;
            this.scroller.add_tick_callback(() => {
                if (adj.page_size > 0 && (adj.upper > adj.page_size || ++frames > 3)) {
                    resolve();
                    return GLib.SOURCE_REMOVE;
                }
                return GLib.SOURCE_CONTINUE;
            });
        });
    }
}

export function point(x, y) {
    return new Graphene.Point({x, y});
}
