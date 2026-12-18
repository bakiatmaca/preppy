// SPDX-License-Identifier: GPL-2.0-or-later
// Main window: start checks, profile list, plan (specs/gui FR-802, FR-803,
// FR-805, FR-806).
import GObject from 'gi://GObject';
import GLib from 'gi://GLib';
import Gtk from 'gi://Gtk?version=4.0';
import Adw from 'gi://Adw?version=1';

import * as daemon from './daemonClient.js';
import * as ext from './extensionState.js';
import {clean, messageFor, planRow, planHeading, launches} from './text.js';
import {row, label, alert, ask, page} from './ui.js';

// How long the GUI waits for the extension to become ACTIVE (K18).
const ENABLE_WAIT_MS = 5000;
const ENABLE_POLL_MS = 100;

function sleep(ms) {
    return new Promise(resolve => GLib.timeout_add(GLib.PRIORITY_DEFAULT, ms, () => {
        resolve();
        return GLib.SOURCE_REMOVE;
    }));
}

// status: AdwStatusPage parses its description as Pango markup, so the text
// is escaped: a daemon error with "<" or "&" is shown as it is (FR-814;
// security audit G-01).
function status(title, description = '', props = {}) {
    return new Adw.StatusPage({title, description: GLib.markup_escape_text(description, -1), ...props});
}

export const MainWindow = GObject.registerClass(
class MainWindow extends Adw.ApplicationWindow {
    _init(app) {
        super._init({application: app, title: 'Preppy', default_width: 520, default_height: 600});
        this._app = app;
        this._nav = new Adw.NavigationView();
        this.set_content(this._nav);

        this._saveButton = new Gtk.Button({label: 'Save', sensitive: false});
        this._saveButton.add_css_class('suggested-action');
        this._saveButton.connect('clicked', () => this._app.startRecording(this));

        this._listHolder = new Adw.Bin({child: status('Preppy', 'Connecting to preppyd…')});
        this._nav.add(new Adw.NavigationPage({
            title: 'Profiles', tag: 'profiles',
            child: page(this._listHolder, {end: [this._saveButton]}),
        }));
    }

    // start runs the start checks, then shows the profiles. Any failure is
    // shown and the application quits (FR-802, FR-803).
    async start() {
        try {
            await daemon.handshake();
        } catch (e) {
            await this._fatal(e);
            return;
        }
        if (!await this._checkExtension())
            return;
        await this.reload();
    }

    async _fatal(e) {
        const msg = e instanceof daemon.ResultError ? messageFor(e.result, e.detail) : clean(String(e));
        await alert(this, 'Preppy cannot start', msg);
        this._app.quit();
    }

    // _checkExtension: false if the application quits (FR-803).
    async _checkExtension() {
        const info = await daemon.extensionInfo();
        switch (ext.decide(info, daemon.hasSystemCopy())) {
        case ext.GO_ON:
            return true;
        case ext.NOT_LOADED_QUIT:
            await alert(this, 'GNOME extension not loaded', ext.NOT_LOADED);
            this._app.quit();
            return false;
        }
        if (!await ask(this, 'GNOME extension disabled', ext.QUESTION, 'Enable')) {
            await alert(this, 'GNOME extension disabled', ext.DECLINED);
            this._app.quit();
            return false;
        }
        let problem;
        try {
            problem = await daemon.enableExtension() ? await this._waitActive() : 'GNOME Shell refused to enable the extension';
        } catch (e) {
            problem = `Could not enable the GNOME extension: ${clean(e.message)}`;
        }
        if (problem) {
            await alert(this, 'GNOME extension', problem);
            this._app.quit();
            return false;
        }
        return true;
    }

    // _waitActive: '' when the extension is ACTIVE within ENABLE_WAIT_MS,
    // otherwise why not.
    async _waitActive() {
        let last = 'unknown';
        for (let waited = 0; ; waited += ENABLE_POLL_MS) {
            const info = await daemon.extensionInfo();
            const s = info === null ? null : ext.stateOf(info);
            if (s === ext.STATE_ACTIVE)
                return '';
            if (s !== null)
                last = String(s);
            if (waited >= ENABLE_WAIT_MS)
                return `The GNOME extension did not become active (state: ${clean(last)})`;
            await sleep(ENABLE_POLL_MS);
        }
    }

    // reload reads the profiles (FR-805).
    async reload() {
        this._listHolder.set_child(status('Preppy', 'Reading profiles…'));
        let profiles;
        try {
            profiles = await daemon.listProfiles();
        } catch (e) {
            this._listHolder.set_child(status('Could not read the profiles',
                e instanceof daemon.ResultError ? messageFor(e.result, e.detail) : clean(String(e)),
                {icon_name: 'dialog-error-symbolic'}));
            return;
        }
        this._saveButton.sensitive = true;
        if (profiles.length === 0) {
            const save = new Gtk.Button({label: 'Save a layout', halign: Gtk.Align.CENTER});
            save.add_css_class('suggested-action');
            save.add_css_class('pill');
            save.connect('clicked', () => this._app.startRecording(this));
            this._listHolder.set_child(status('No profiles',
                'Press Save, arrange your windows, then stop the recording into a profile.',
                {icon_name: 'io.github.bakiatmaca.Preppy.Gui-symbolic', child: save}));
            return;
        }
        const group = new Adw.PreferencesGroup({title: 'Profiles', description: 'Select a profile to see its restore plan.'});
        for (const p of profiles) {
            if (p.error) {
                const r = row(clean(p.name), `Unreadable: ${clean(p.error)}`, {sensitive: false});
                r.add_prefix(new Gtk.Image({icon_name: 'dialog-warning-symbolic'}));
                group.add(r);
                continue;
            }
            const r = row(clean(p.name), `${p.windows} window(s) · ${p.modified.toLocaleString()}`, {activatable: true});
            r.add_suffix(new Gtk.Image({icon_name: 'go-next-symbolic'}));
            r.connect('activated', () => this._showPlan(p.name));
            group.add(r);
        }
        const prefs = new Adw.PreferencesPage();
        prefs.add(group);
        this._listHolder.set_child(prefs);
    }

    // _showPlan asks for the plan and shows it; nothing is launched (FR-806).
    async _showPlan(profile) {
        let plan;
        try {
            plan = await daemon.restorePlan(profile);
        } catch (e) {
            await alert(this, 'No plan', e instanceof daemon.ResultError ? messageFor(e.result, e.detail) : clean(String(e)));
            return;
        }
        const prefs = new Adw.PreferencesPage();
        const entries = new Adw.PreferencesGroup({title: `Restore plan: ${clean(profile)}`, description: planHeading(plan.plan)});
        for (const e of plan.plan) {
            const {title, lines} = planRow(e);
            entries.add(row(title, lines.join('\n')));
        }
        prefs.add(entries);
        if (plan.warnings.length > 0) {
            const warns = new Adw.PreferencesGroup({title: 'Pre-check warnings'});
            for (const w of plan.warnings)
                warns.add(label(clean(w), {margin_bottom: 6}));
            prefs.add(warns);
        }

        const cancel = new Gtk.Button({label: 'Cancel'});
        cancel.connect('clicked', () => this._nav.pop());
        const restore = new Gtk.Button({label: 'Restore'});
        restore.add_css_class('suggested-action');
        restore.connect('clicked', () => this._app.runRestore(this, profile, plan.planId, launches(plan.plan)));
        this._nav.push(new Adw.NavigationPage({
            title: clean(profile), tag: 'plan',
            child: page(prefs, {start: [cancel], end: [restore]}),
        }));
    }
});
