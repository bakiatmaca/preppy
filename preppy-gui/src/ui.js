// SPDX-License-Identifier: GPL-2.0-or-later
// Small GTK helpers shared by the windows. Every string from the daemon is
// shown without Pango markup (specs/gui FR-814): Adw rows parse markup by
// default, so use-markup is turned off on each of them.
import Gtk from 'gi://Gtk?version=4.0';
import Adw from 'gi://Adw?version=1';

export function row(title, subtitle = '', props = {}) {
    return new Adw.ActionRow({title, subtitle, use_markup: false, ...props});
}

export function label(text, props = {}) {
    return new Gtk.Label({label: text, use_markup: false, wrap: true, xalign: 0, selectable: true, ...props});
}

// deleteButton is the delete icon at the end of a row (specs/profile-edit
// FR-901, FR-910).
export function deleteButton(tooltip, onClicked) {
    const b = new Gtk.Button({icon_name: 'user-trash-symbolic', tooltip_text: tooltip, valign: Gtk.Align.CENTER});
    b.add_css_class('flat');
    b.connect('clicked', () => onClicked());
    return b;
}

// alert shows a message with one "OK" button; resolves when it is closed.
export function alert(parent, heading, body) {
    return new Promise(resolve => {
        const d = new Adw.AlertDialog({heading, body});
        d.add_response('ok', 'OK');
        d.set_default_response('ok');
        d.set_close_response('ok');
        d.connect('response', () => resolve());
        d.present(parent);
    });
}

// ask shows a question; resolves to true for the confirming response.
// destructive: the confirming response is styled as destructive.
export function ask(parent, heading, body, confirmLabel, {destructive = false} = {}) {
    return new Promise(resolve => {
        const d = new Adw.AlertDialog({heading, body});
        d.add_response('cancel', 'Cancel');
        d.add_response('confirm', confirmLabel);
        d.set_response_appearance('confirm',
            destructive ? Adw.ResponseAppearance.DESTRUCTIVE : Adw.ResponseAppearance.SUGGESTED);
        d.set_default_response(destructive ? 'cancel' : 'confirm');
        d.set_close_response('cancel');
        d.connect('response', (_d, response) => resolve(response === 'confirm'));
        d.present(parent);
    });
}

// choose shows a question with several responses ([id, label, appearance]
// with appearance 'suggested', 'destructive' or undefined); resolves to the
// id, or 'cancel' when it is closed. A "Cancel" response is added first.
export function choose(parent, heading, body, responses) {
    return new Promise(resolve => {
        const d = new Adw.AlertDialog({heading, body});
        d.add_response('cancel', 'Cancel');
        for (const [id, text, appearance] of responses) {
            d.add_response(id, text);
            if (appearance === 'suggested')
                d.set_response_appearance(id, Adw.ResponseAppearance.SUGGESTED);
            else if (appearance === 'destructive')
                d.set_response_appearance(id, Adw.ResponseAppearance.DESTRUCTIVE);
        }
        d.set_default_response('cancel');
        d.set_close_response('cancel');
        d.connect('response', (_d, response) => resolve(response));
        d.present(parent);
    });
}

// page wraps content in a toolbar view with a header bar.
export function page(content, {start = [], end = []} = {}) {
    const header = new Adw.HeaderBar();
    for (const w of start)
        header.pack_start(w);
    for (const w of end)
        header.pack_end(w);
    const view = new Adw.ToolbarView({content});
    view.add_top_bar(header);
    return view;
}
