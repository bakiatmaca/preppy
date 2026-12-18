// SPDX-License-Identifier: GPL-2.0-or-later
// The Stop dialog of recording mode (specs/gui FR-811): an existing profile
// (after an overwrite confirmation) or a new name. The daemon drops this
// window from the recording (FR-813).
import GObject from 'gi://GObject';
import Gtk from 'gi://Gtk?version=4.0';
import Adw from 'gi://Adw?version=1';

import * as daemon from './daemonClient.js';
import {clean, messageFor, validProfile, profileNameError} from './text.js';
import {row, label, ask, page} from './ui.js';

export const StopWindow = GObject.registerClass(
class StopWindow extends Adw.ApplicationWindow {
    // onStop(name, win) runs the stop; onDiscard(win) throws the recording
    // away (FR-816); onCancel() returns to recording mode.
    _init(app, {onStop, onDiscard, onCancel}) {
        super._init({application: app, title: 'Save layout', default_width: 460, default_height: 520});
        this._onStop = onStop;
        this._done = false;
        this._names = new Set();

        const cancel = new Gtk.Button({label: 'Cancel'});
        cancel.connect('clicked', () => this.close());
        this.connect('close-request', () => {
            if (!this._done) {
                this._done = true;
                onCancel();
            }
            return false;
        });

        this._prefs = new Adw.PreferencesPage();
        const create = new Adw.PreferencesGroup({
            title: 'New profile',
            description: 'Lower-case letters, digits and single dashes, e.g. coding-work.',
        });
        this._entry = new Adw.EntryRow({title: 'Profile name', show_apply_button: true});
        this._entry.connect('apply', () => this._stopNew());
        this._entry.connect('entry-activated', () => this._stopNew());
        this._entry.connect('changed', () => {
            this._entry.remove_css_class('error');
            this._error.visible = false;
        });
        create.add(this._entry);
        this._error = new Gtk.Label({use_markup: false, wrap: true, xalign: 0, visible: false, margin_top: 6});
        this._error.add_css_class('error');
        create.add(this._error);
        this._prefs.add(create);

        this._existing = new Adw.PreferencesGroup({title: 'Existing profile', description: 'Reading profiles…'});
        this._prefs.add(this._existing);

        // FR-816: leave recording mode without saving.
        const discardGroup = new Adw.PreferencesGroup();
        const discard = new Gtk.Button({label: 'Discard recording', halign: Gtk.Align.CENTER});
        discard.add_css_class('destructive-action');
        discard.add_css_class('pill');
        discard.connect('clicked', async () => {
            if (await ask(this, 'Discard the recording?', 'Nothing is saved; your profiles stay as they are.',
                'Discard', {destructive: true})) {
                this.sensitive = false;
                onDiscard(this);
            }
        });
        discardGroup.add(discard);
        this._prefs.add(discardGroup);

        this.set_content(page(this._prefs, {start: [cancel]}));
        this._loadProfiles();
    }

    async _loadProfiles() {
        try {
            const profiles = await daemon.listProfiles();
            this._existing.description = profiles.length ? 'Overwrites the profile.' : 'No profiles yet.';
            for (const p of profiles) {
                this._names.add(p.name);
                const r = row(clean(p.name), p.error ? 'Unreadable; will be overwritten' : `${p.windows} window(s)`, {activatable: true});
                r.connect('activated', () => this._stopExisting(p.name));
                this._existing.add(r);
            }
        } catch (e) {
            // The group description may be parsed as markup: the daemon's
            // error goes into a plain label (FR-814; security audit G-02).
            this._existing.description = 'Could not read the profiles.';
            const text = e instanceof daemon.ResultError ? messageFor(e.result, e.detail) : clean(String(e));
            const err = label(text);
            err.add_css_class('error');
            this._existing.add(err);
        }
    }

    // showError shows a message under the name entry and keeps the dialog
    // open (FR-811 invalid name; FR-812 ProfileInvalid).
    showError(text) {
        this._entry.add_css_class('error');
        this._error.label = text;
        this._error.visible = true;
        this.sensitive = true;
    }

    _stopNew() {
        const name = this._entry.text;
        if (!validProfile(name)) {
            this.showError(messageFor('ProfileInvalid', profileNameError(name)));
            return;
        }
        if (this._names.has(name))
            this._stopExisting(name);
        else
            this._stop(name);
    }

    async _stopExisting(name) {
        if (await ask(this, `Overwrite ${clean(name)}?`, 'The saved layout of this profile is replaced by the current one.',
            'Overwrite', {destructive: true}))
            this._stop(name);
    }

    _stop(name) {
        this.sensitive = false;
        this._onStop(name, this);
    }

    // finish closes the dialog without returning to recording mode.
    finish() {
        this._done = true;
        this.destroy();
    }
});
