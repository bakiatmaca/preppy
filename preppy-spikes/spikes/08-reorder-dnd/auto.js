// SPDX-License-Identifier: GPL-2.0-or-later
// Drives the spike with the virtual pointer and keyboard of a headless mutter
// (org.gnome.Mutter.RemoteDesktop). The window is fullscreen, so window
// coordinates are screen coordinates.
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import Gtk from 'gi://Gtk?version=4.0';
import {sleep, point} from './reorder.js';

const NAME = 'org.gnome.Mutter.RemoteDesktop';
const BTN_LEFT = 0x110;
const KEY = {esc: 1, tab: 15, alt: 56, up: 103, down: 108};

export async function run(s) {
    const bus = Gio.DBus.session;
    const call = (path, iface, method, args) =>
        bus.call_sync(NAME, path, iface, method, args, null, Gio.DBusCallFlags.NONE, 5000, null);
    const [session] = call('/org/gnome/Mutter/RemoteDesktop', NAME, 'CreateSession', null).deepUnpack();
    const send = (method, sig, ...args) => call(session, `${NAME}.Session`, method, sig ? new GLib.Variant(sig, args) : null);
    send('Start');

    let px = 0, py = 0;
    const moveTo = async (x, y, steps = 12) => {
        const [x0, y0] = [px, py];
        for (let i = 1; i <= steps; i++) {
            const [nx, ny] = [x0 + (x - x0) * i / steps, y0 + (y - y0) * i / steps];
            send('NotifyPointerMotionRelative', '(dd)', nx - px, ny - py);
            [px, py] = [nx, ny];
            await sleep(16);
        }
    };
    const button = async down => {
        send('NotifyPointerButton', '(ib)', BTN_LEFT, down);
        await sleep(60);
    };
    const key = async (k, down) => {
        send('NotifyKeyboardKeycode', '(ub)', KEY[k], down);
        await sleep(40);
    };
    const center = w => {
        const [, p] = w.compute_point(s.win, point(w.get_width() / 2, w.get_height() / 2));
        return [p.x, p.y];
    };
    const rowAt = (i, fraction) => {
        const r = s.rows[i];
        const [, p] = r.compute_point(s.win, point(200, r.get_height() * fraction));
        return [p.x, p.y];
    };
    const shot = name => {
        const w = s.win.get_width(), h = s.win.get_height();
        const snapshot = new Gtk.Snapshot();
        new Gtk.WidgetPaintable({widget: s.win}).snapshot(snapshot, w, h);
        s.win.get_renderer().render_texture(snapshot.to_node(), null).save_to_png(`${name}.png`);
    };
    const settle = async () => {
        await sleep(200);
        while (s.busy)
            await sleep(50);
        await sleep(200);
    };
    const check = (what, ok, detail = '') => print(ok ? 'PASS' : 'FAIL', what, detail);
    const order = () => s.names.map(n => n.slice(4)).join(',');
    const focused = () => s.rows.findIndex(r => r === s.win.get_focus() || s.win.get_focus()?.is_ancestor(r));

    await sleep(1500);
    send('NotifyPointerMotionRelative', '(dd)', -9999, -9999);
    await sleep(100);
    print('window', s.win.get_width(), s.win.get_height(), 'scroll', s.scroller.vadjustment.page_size, '/', s.scroller.vadjustment.upper);

    // 1 A drag to another position.
    await moveTo(...center(s.rows[0].handle));
    await button(true);
    await moveTo(...rowAt(2, 0.8));
    await sleep(100);
    check('mark during the drag', s.gap === 3 && s.rows[3].has_css_class('drop-above'), `gap ${s.gap}`);
    shot('during-drag');
    await button(false);
    await settle();
    check('drag row 1 below row 3', order().startsWith('2,3,1,4') && s.saves === 1, order());

    // 2 Dropped at its own position.
    let saves = s.saves;
    await moveTo(...center(s.rows[1].handle));
    await button(true);
    await moveTo(...rowAt(2, 0.2));
    await button(false);
    await settle();
    check('drop at the same position: no save', s.saves === saves, order());

    // 3 Dropped outside the list (header bar).
    await moveTo(...center(s.rows[1].handle));
    await button(true);
    await moveTo(300, 10);
    await button(false);
    await settle();
    check('drop outside the list: no save', s.saves === saves, order());

    // 4 Esc during the drag.
    await moveTo(...center(s.rows[0].handle));
    await button(true);
    await moveTo(...rowAt(3, 0.8));
    await key('esc', true);
    await key('esc', false);
    await sleep(200);
    check('Esc: mark removed', s.gap === -1, `gap ${s.gap}`);
    await button(false);
    await settle();
    check('Esc: no save', s.saves === saves, order());

    // 5 Autoscroll: first row to the end.
    const first = s.names[0];
    await moveTo(...center(s.rows[0].handle));
    await button(true);
    await moveTo(300, s.win.get_height() - 12);
    await sleep(3000); // the pointer does not move
    const adj = s.scroller.vadjustment;
    check('held at the lower edge: scrolled to the end', adj.value >= adj.upper - adj.page_size - 1, `${adj.value} of ${adj.upper - adj.page_size}`);
    await moveTo(...rowAt(s.rows.length - 1, 0.8));
    shot('drag-end-of-list');
    await button(false);
    const before = adj.value;
    await settle();
    check('dropped at the end', s.names.at(-1) === first, order());
    check('scroll kept after the drop', Math.abs(s.scroller.vadjustment.value - before) < 2, `${before} -> ${s.scroller.vadjustment.value}`);

    // 6 Keyboard, repeated.
    s.scroller.vadjustment.value = 0;
    s.rows[0].grab_focus();
    await sleep(100);
    const name = s.names[0];
    for (let i = 1; i <= 3; i++) {
        await key('alt', true);
        await key('down', true);
        await key('down', false);
        await key('alt', false);
        await settle();
        check(`Alt+Down ${i}`, s.names[i] === name && focused() === i, `at ${s.names.indexOf(name)}, focus ${focused()}`);
    }
    await key('alt', true);
    await key('up', true);
    await key('up', false);
    await key('alt', false);
    await settle();
    check('Alt+Up', s.names[2] === name && focused() === 2, `at ${s.names.indexOf(name)}, focus ${focused()}`);

    // 6b Past the lower edge: the moved row stays visible.
    for (let i = 0; i < 9; i++) {
        await key('alt', true);
        await key('down', true);
        await key('down', false);
        await key('alt', false);
        await settle();
    }
    const at = s.names.indexOf(name);
    const [, b] = s.rows[at].compute_bounds(s.scroller);
    check('keyboard move past the edge: row visible and focused', at === 11 && focused() === 11 &&
        b.get_y() >= -1 && b.get_y() + b.get_height() <= s.scroller.get_height() + 1,
    `at ${at}, focus ${focused()}, y ${b.get_y()}, scroll ${s.scroller.vadjustment.value}`);
    check('focus ring', s.win.focus_visible);
    shot('keyboard-focus');

    // 6c Tab reaches a row.
    s.win.set_focus(null);
    let reached = false;
    for (let i = 0; i < 6 && !reached; i++) {
        await key('tab', true);
        await key('tab', false);
        reached = s.rows.includes(s.win.get_focus());
    }
    check('Tab reaches a row', reached, `${s.win.get_focus()?.constructor.name}`);

    // 7 The ends of the list.
    saves = s.saves;
    s.rows[0].grab_focus();
    await key('alt', true);
    await key('up', true);
    await key('up', false);
    await key('alt', false);
    await settle();
    check('Alt+Up on the first row: no save', s.saves === saves, order());
}
