// SPDX-License-Identifier: GPL-2.0-or-later
// Main window: start checks, profile list, plan (specs/gui FR-802, FR-803,
// FR-805, FR-806), editing profiles (specs/profile-edit, specs/profile-reorder).
import GObject from 'gi://GObject';
import GLib from 'gi://GLib';
import Gtk from 'gi://Gtk?version=4.0';
import Adw from 'gi://Adw?version=1';

import * as daemon from './daemonClient.js';
import * as ext from './extensionState.js';
import {clean, messageFor, planRow, planHeading, launches, removeQuestion, deleteQuestion} from './text.js';
import {row, label, alert, ask, page, deleteButton} from './ui.js';
import {movedOrder} from './order.js';
import {RowMover, scrollerOf, keepScroll, laidOut} from './reorder.js';

// How long the GUI waits for the extension to become ACTIVE (K18).
const ENABLE_WAIT_MS = 5000;
const ENABLE_POLL_MS = 100;

function sleep(ms) {
    return new Promise(resolve => GLib.timeout_add(GLib.PRIORITY_DEFAULT, ms, () => {
        resolve();
        return GLib.SOURCE_REMOVE;
    }));
}

function errorText(e) {
    return e instanceof daemon.ResultError ? messageFor(e.result, e.detail) : clean(String(e));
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
    // shown and the application quits (FR-802, FR-803). Returns whether the
    // profiles are shown.
    async start() {
        try {
            await daemon.handshake();
        } catch (e) {
            await this._fatal(e);
            return false;
        }
        if (!await this._checkExtension())
            return false;
        await this.reload();
        return true;
    }

    async _fatal(e) {
        await alert(this, 'Preppy cannot start', errorText(e));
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
        const {active, info} = await ext.waitActive(() => daemon.extensionInfo(), sleep, ENABLE_WAIT_MS, ENABLE_POLL_MS);
        if (active)
            return '';
        const s = info === null ? null : ext.stateOf(info);
        return `The GNOME extension did not become active (state: ${clean(s === null ? 'unknown' : String(s))})`;
    }

    // reload reads the profiles (FR-805).
    async reload() {
        this._listHolder.set_child(status('Preppy', 'Reading profiles…'));
        let profiles;
        try {
            profiles = await daemon.listProfiles();
        } catch (e) {
            this._listHolder.set_child(status('Could not read the profiles',
                errorText(e),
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
                const r = row(clean(p.name), `Unreadable: ${clean(p.error)}`);
                r.add_css_class('dim-label');
                r.add_prefix(new Gtk.Image({icon_name: 'dialog-warning-symbolic'}));
                r.add_suffix(this._deleteProfileButton(p.name));
                group.add(r);
                continue;
            }
            const r = row(clean(p.name), `${p.windows} window(s) · ${p.modified.toLocaleString()}`, {activatable: true});
            r.add_suffix(this._deleteProfileButton(p.name));
            r.add_suffix(new Gtk.Image({icon_name: 'go-next-symbolic'}));
            r.connect('activated', () => this._showPlan(p.name));
            group.add(r);
        }
        const prefs = new Adw.PreferencesPage();
        prefs.add(await this._autostartGroup(profiles));
        prefs.add(group);
        this._listHolder.set_child(prefs);
    }

    // _autostartGroup is the setting of specs/autostart-profile FR-1109
    // (design D-11): a switch and the profile it offers at login. The setting
    // is read again on every reload; AutostartGet may have turned it off
    // because its profile is gone (FR-1105).
    async _autostartGroup(profiles) {
        const group = new Adw.PreferencesGroup({title: 'At login'});
        let setting = {profile: '', cleared: '', warnings: []};
        try {
            setting = await daemon.autostartGet();
        } catch (e) {
            setting.warnings = [errorText(e)];
        }
        this._autostart = setting.profile;
        const notes = setting.warnings.map(clean);
        if (setting.cleared)
            notes.push(`Autostart was turned off: profile ${clean(setting.cleared)} not found.`);
        group.description = notes.join('\n');

        const names = profiles.filter(p => !p.error).map(p => p.name);
        const sw = new Adw.SwitchRow({title: 'Offer to restore a profile', use_markup: false,
            subtitle: 'A notification at login asks before anything is opened.',
            active: setting.profile !== '', sensitive: names.length > 0});
        const model = Gtk.StringList.new(names.map(clean));
        const combo = new Adw.ComboRow({title: 'Profile', use_markup: false, model, sensitive: sw.active});
        const current = names.indexOf(setting.profile);
        if (current >= 0)
            combo.selected = current;
        let busy = false;
        const apply = async () => {
            if (busy)
                return;
            busy = true;
            const profile = sw.active && combo.selected < names.length ? names[combo.selected] : '';
            try {
                await daemon.autostartSet(profile);
                this._autostart = profile;
                this._app.autostartChanged();
            } catch (e) {
                await alert(this, 'Could not change autostart', errorText(e));
                await this.reload();
                return;
            } finally {
                busy = false;
            }
            combo.sensitive = sw.active;
        };
        sw.connect('notify::active', () => apply());
        combo.connect('notify::selected', () => {
            if (sw.active)
                apply();
        });
        group.add(sw);
        group.add(combo);
        return group;
    }

    _deleteProfileButton(name) {
        return deleteButton(`Delete profile ${clean(name)}`, () => this._deleteProfile(name));
    }

    // _deleteProfile (specs/profile-edit FR-910). Deleting the autostart
    // profile turns autostart off in the daemon (specs/autostart-profile
    // FR-1104, FR-1109).
    async _deleteProfile(name) {
        const autostart = name === this._autostart;
        const {heading, body} = deleteQuestion(name, autostart);
        if (!await ask(this, heading, body, 'Delete', {destructive: true}))
            return;
        try {
            await daemon.deleteProfile(name);
            if (autostart)
                this._app.autostartChanged();
        } catch (e) {
            await alert(this, 'Could not delete the profile', errorText(e));
        }
        await this.reload();
    }

    // showOffered runs the start checks and shows the plan the autostart offer
    // made (specs/autostart-profile FR-1108): its Restore button is the
    // confirmation. The plan was made on this connection, so its plan_id
    // stays valid.
    async showOffered(profile, plan) {
        if (await this.start())
            await this._showPlan(profile, false, plan);
    }

    // _removeWindow removes one entry of the plan shown, then shows a fresh
    // plan, or the list when the profile is gone (specs/profile-edit
    // FR-901…FR-904).
    async _removeWindow(profile, planId, entry, last) {
        const {heading, body} = removeQuestion(profile, entry, last);
        if (!await ask(this, heading, body, 'Remove', {destructive: true}))
            return;
        this._nav.sensitive = false;
        let remaining = -1;
        try {
            remaining = await daemon.removeWindow(planId, entry.order);
        } catch (e) {
            await alert(this, 'Could not remove the window', errorText(e));
        }
        if (remaining === 0)
            this._nav.pop_to_tag('profiles');
        else
            await this._showPlan(profile, true);
        await this.reload();
        this._nav.sensitive = true;
    }

    // _moveWindow saves a new launch order at once, then shows a fresh plan
    // with the same scroll position (specs/profile-reorder FR-1004…FR-1008).
    async _moveWindow(profile, planId, plan, from, to, byKeyboard) {
        const orders = movedOrder(plan.map(e => e.order), from, to);
        if (orders === null)
            return;
        const scroll = scrollerOf(this._planRows[from]).vadjustment;
        this._nav.sensitive = false;
        let focus = to;
        try {
            await daemon.reorderProfile(planId, orders);
        } catch (e) {
            focus = from;
            await alert(this, 'Could not change the launch order', errorText(e));
        }
        const shown = await this._showPlan(profile, true);
        const rows = this._planRows;
        if (shown && rows.length > 0)
            keepScroll(scrollerOf(rows[0]), scroll);
        await this.reload();
        this._nav.sensitive = true;
        if (shown && rows.length > 0 && byKeyboard) {
            await laidOut(rows[0]); // focusing a row scrolls to it
            rows[Math.min(focus, rows.length - 1)].grab_focus();
            this.focus_visible = true; // grab_focus() draws no focus ring
        }
    }

    // _showPlan asks for the plan and shows it; nothing is launched (FR-806).
    // refresh: the plan page is open and gets the new plan; without one the
    // list is shown again. given: a plan made already (showOffered). Returns
    // whether a plan is shown.
    async _showPlan(profile, refresh = false, given = null) {
        let plan = given;
        try {
            plan ??= await daemon.restorePlan(profile);
        } catch (e) {
            await alert(this, 'No plan', errorText(e));
            if (refresh)
                this._nav.pop_to_tag('profiles');
            return false;
        }
        const prefs = new Adw.PreferencesPage();
        const entries = new Adw.PreferencesGroup({title: `Restore plan: ${clean(profile)}`, description: planHeading(plan.plan)});
        this._planRows = plan.plan.map(e => {
            const {title, lines} = planRow(e);
            const r = row(title, lines.join('\n'));
            r.add_suffix(deleteButton('Remove from the profile',
                () => this._removeWindow(profile, plan.planId, e, plan.plan.length === 1)));
            entries.add(r);
            return r;
        });
        prefs.add(entries);
        // One window cannot be moved (specs/profile-reorder FR-1001).
        if (this._planRows.length > 1) {
            new RowMover(this._planRows, (from, to, byKeyboard) =>
                this._moveWindow(profile, plan.planId, plan.plan, from, to, byKeyboard));
        }
        const addGroup = new Adw.PreferencesGroup();
        const add = new Gtk.Button({label: 'Add applications', halign: Gtk.Align.CENTER});
        add.add_css_class('pill');
        add.connect('clicked', () => this._app.startRecording(this, profile));
        addGroup.add(add);
        prefs.add(addGroup);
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
        const child = page(prefs, {start: [cancel], end: [restore]});
        if (refresh)
            this._nav.find_page('plan')?.set_child(child);
        else
            this._nav.push(new Adw.NavigationPage({title: clean(profile), tag: 'plan', child}));
        return true;
    }
});
