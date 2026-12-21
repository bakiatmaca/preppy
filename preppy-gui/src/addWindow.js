// SPDX-License-Identifier: GPL-2.0-or-later
// The dialog that ends "Add applications" (specs/profile-edit FR-906): the
// target profile is fixed. The daemon drops this window from the recording
// (gui FR-813). Same interface to main.js as StopWindow: showError, finish.
import GObject from 'gi://GObject';
import Gtk from 'gi://Gtk?version=4.0';
import Adw from 'gi://Adw?version=1';

import {clean} from './text.js';
import {label, ask, page} from './ui.js';

export const AddWindow = GObject.registerClass(
class AddWindow extends Adw.ApplicationWindow {
    // onStop(name, win) adds to the profile; onDiscard(win) throws the
    // recording away; onCancel() returns to recording mode.
    _init(app, profile, {onStop, onDiscard, onCancel}) {
        super._init({application: app, title: `Add to ${clean(profile)}`, default_width: 420, default_height: 280});
        this._done = false;

        const cancel = new Gtk.Button({label: 'Cancel'});
        cancel.connect('clicked', () => this.close());
        this.connect('close-request', () => {
            if (!this._done) {
                this._done = true;
                onCancel();
            }
            return false;
        });
        const add = new Gtk.Button({label: 'Add'});
        add.add_css_class('suggested-action');
        add.connect('clicked', () => {
            this.sensitive = false;
            this._error.visible = false;
            onStop(profile, this);
        });

        const box = new Gtk.Box({
            orientation: Gtk.Orientation.VERTICAL, spacing: 18,
            margin_top: 24, margin_bottom: 24, margin_start: 24, margin_end: 24,
        });
        box.append(label(`The windows opened since the start of the recording are added to profile ${clean(profile)}. ` +
            'Its existing windows do not change.'));
        this._error = label('', {visible: false});
        this._error.add_css_class('error');
        box.append(this._error);
        const discard = new Gtk.Button({label: 'Discard recording', halign: Gtk.Align.CENTER});
        discard.add_css_class('destructive-action');
        discard.add_css_class('pill');
        discard.connect('clicked', async () => {
            if (await ask(this, 'Discard the recording?', 'Nothing is added; your profiles stay as they are.',
                'Discard', {destructive: true})) {
                this.sensitive = false;
                onDiscard(this);
            }
        });
        box.append(discard);
        this.set_content(page(box, {start: [cancel], end: [add]}));
    }

    // showError shows a message and keeps the dialog open (FR-908).
    showError(text) {
        this._error.label = text;
        this._error.visible = true;
        this.sensitive = true;
    }

    // finish closes the dialog without returning to recording mode.
    finish() {
        this._done = true;
        this.destroy();
    }
});
