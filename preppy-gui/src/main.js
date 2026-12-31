// SPDX-License-Identifier: GPL-2.0-or-later
// preppy GUI (specs/gui): a single-instance Adw.Application (FR-801) with
// three modes after the start checks:
//   idle      the main window (profiles, plan);
//   restoring no window; RestoreRun runs; a notification, then quit (FR-807, FR-808);
//   recording no window; an urgent notification with "Stop" (FR-809, FR-810);
//             the Stop dialog; a notification, then quit (FR-811, FR-812).
// With --autostart (the XDG autostart entry, specs/autostart-profile) the
// first activation opens no window: it offers the autostart profile in a
// notification with Load and Cancel (FR-1105…FR-1108).
import GObject from 'gi://GObject';
import GLib from 'gi://GLib';
import Gio from 'gi://Gio';
// Gtk is imported first so that version 4.0 is loaded, not 3.0.
import 'gi://Gtk?version=4.0';
import Adw from 'gi://Adw?version=1';
import System from 'system';

import * as daemon from './daemonClient.js';
import {MainWindow} from './mainWindow.js';
import {StopWindow} from './stopWindow.js';
import {AddWindow} from './addWindow.js';
import {clean, messageFor, restoreSummary, stopSummary, addSummary, appendEnds, launches} from './text.js';
import {alert, choose} from './ui.js';
import * as auto from './autostart.js';
import * as ext from './extensionState.js';

export const APP_ID = 'io.github.bakiatmaca.Preppy.Gui';

const IDLE = 'idle', RESTORING = 'restoring', RECORDING = 'recording', STOPPING = 'stopping';

function errorText(e) {
    return e instanceof daemon.ResultError ? messageFor(e.result, e.detail) : clean(String(e));
}

function sleep(ms) {
    return new Promise(resolve => GLib.timeout_add(GLib.PRIORITY_DEFAULT, ms, () => {
        resolve();
        return GLib.SOURCE_REMOVE;
    }));
}

// randomToken is the one-time token of the Load action: TOKEN_BYTES from
// /dev/urandom, hex (specs/autostart-profile FR-1108, design D-10).
function randomToken() {
    const stream = Gio.File.new_for_path('/dev/urandom').read(null);
    try {
        const token = auto.hexToken(Array.from(stream.read_bytes(auto.TOKEN_BYTES, null).toArray()));
        if (token === null)
            throw new Error('short read from /dev/urandom');
        return token;
    } finally {
        stream.close(null);
    }
}

const PreppyApplication = GObject.registerClass(
class PreppyApplication extends Adw.Application {
    _init() {
        super._init({application_id: APP_ID, flags: Gio.ApplicationFlags.DEFAULT_FLAGS});
        this._mode = IDLE;
        this._main = null;
        this._stopWindow = null;
        // The profile "Add applications" adds to; null: save as a whole
        // (specs/profile-edit FR-905).
        this._target = null;
        // Autostart (specs/autostart-profile): started with --autostart; the
        // flow ran; the pending offer, its timer, and whether the flow holds
        // the application.
        this._autostartMode = false;
        this._autostartStarted = false;
        this._offer = new auto.Offer();
        this._offerTimer = 0;
        this._autostartHeld = false;

        this.add_main_option('autostart', 0, GLib.OptionFlags.NONE, GLib.OptionArg.NONE,
            'Offer to restore the autostart profile (used at login)', null);
        this.connect('handle-local-options', (_app, options) => this._localOptions(options));
    }

    // _localOptions: with --autostart and an instance already running, this
    // process exits without forwarding anything: an open GUI needs no offer
    // (design D-8).
    _localOptions(options) {
        if (!options.contains('autostart'))
            return -1;
        this._autostartMode = true;
        try {
            this.register(null);
        } catch (e) {
            logError(e, 'register');
            return 1;
        }
        return this.get_is_remote() ? 0 : -1;
    }

    vfunc_startup() {
        super.vfunc_startup();
        // Application actions are exported on the session bus (org.gtk.Actions):
        // any process of the user can activate them. Keep them harmless: an
        // action may open a window or end an offer, but must never start a
        // restore, a recording or a stop by itself, nor take a plan id
        // (security audit G-06). The one exception is autostart-load: it
        // restores only with the one-time token of the pending offer, once,
        // while the offer is shown (specs/autostart-profile FR-1108, D-10).
        const stop = new Gio.SimpleAction({name: 'stop'});
        stop.connect('activate', () => this._openStop());
        this.add_action(stop);
        const load = new Gio.SimpleAction({name: 'autostart-load', parameter_type: new GLib.VariantType('s')});
        load.connect('activate', (_a, param) => this._load(param?.unpack()));
        this.add_action(load);
        const cancel = new Gio.SimpleAction({name: 'autostart-cancel'});
        cancel.connect('activate', () => this._endOffer());
        this.add_action(cancel);
    }

    // A second launch lands here in the running instance (FR-801, FR-810).
    vfunc_activate() {
        if (this._autostartMode && !this._autostartStarted) {
            this._autostartStarted = true;
            this._runAutostart();
            return;
        }
        switch (this._mode) {
        case RECORDING:
            this._openStop();
            return;
        case RESTORING:
        case STOPPING:
            return;
        }
        this._openMain().start();
    }

    _openMain() {
        if (this._main) {
            this._main.present();
            return this._main;
        }
        this._main = new MainWindow(this);
        this._main.connect('destroy', () => {
            this._main = null;
        });
        this._main.present();
        return this._main;
    }

    // --- Autostart (specs/autostart-profile FR-1105…FR-1108, design D-8)

    // _runAutostart: the start checks, the wait for the extension, then the
    // offer. No window opens; every problem is a notification.
    async _runAutostart() {
        this.hold();
        this._autostartHeld = true;
        let profile = '';
        try {
            await daemon.handshake();
            const setting = await daemon.autostartGet();
            if (setting.profile === '' && !setting.cleared) {
                this._dropAutostart();
                return;
            }
            const d = auto.startDecision(setting, setting.profile ? await daemon.listProfiles() : []);
            profile = d.profile;
            switch (d.kind) {
            case 'quit':
                this._dropAutostart();
                return;
            case 'cleared':
                this._notifyThenDrop(auto.clearedText(d.profile));
                return;
            case 'error':
                this._notifyThenDrop(auto.notRestoredText(d.profile, clean(d.error)));
                return;
            }
            const {active, info} = await ext.waitActive(() => daemon.extensionInfo(), sleep,
                auto.EXTENSION_WAIT_MS, auto.EXTENSION_POLL_MS);
            if (!active) {
                this._notifyThenDrop(auto.notRestoredText(d.profile, auto.extensionProblem(info)));
                return;
            }
            this._offerProfile(d.profile, d.windows);
        } catch (e) {
            const message = errorText(e);
            this._notifyThenDrop(profile ? auto.notRestoredText(profile, message) : {title: 'Preppy autostart', body: message});
        }
    }

    _offerProfile(profile, windows) {
        const token = randomToken();
        this._offer.start(profile, token);
        const {title, body} = auto.offerText(profile, windows);
        const n = new Gio.Notification();
        n.set_title(title);
        n.set_body(body);
        n.add_button_with_target('Load', 'app.autostart-load', new GLib.Variant('s', token));
        n.add_button('Cancel', 'app.autostart-cancel');
        this.send_notification('autostart', n);
        this._offerTimer = GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, auto.OFFER_SECONDS, () => {
            this._offerTimer = 0;
            this._endOffer();
            return GLib.SOURCE_REMOVE;
        });
    }

    // _closeOffer withdraws the notification and stops the timer; the token
    // is no longer accepted.
    _closeOffer() {
        this._offer.end();
        this.withdraw_notification('autostart');
        if (this._offerTimer) {
            GLib.source_remove(this._offerTimer);
            this._offerTimer = 0;
        }
    }

    // _endOffer: Cancel, the 3 minutes, or a change of the setting
    // (FR-1107). Nothing is started.
    _endOffer() {
        if (!this._offer.pending)
            return;
        this._closeOffer();
        this._dropAutostart();
    }

    // autostartChanged: the main window changed the setting (FR-1107).
    autostartChanged() {
        this._endOffer();
    }

    // _load is the Load action (FR-1108): the token of the pending offer,
    // once. The setting must still name the profile; the plan is made now.
    async _load(token) {
        if (!this._offer.take(token))
            return;
        const profile = this._offer.profile;
        this._closeOffer();
        let plan;
        try {
            const setting = await daemon.autostartGet();
            if (setting.profile !== profile) {
                this._dropAutostart();
                return;
            }
            plan = await daemon.restorePlan(profile);
        } catch (e) {
            // e.g. RecordingActive while a recording is open (FR-1113).
            this._notifyThenDrop(auto.notRestoredText(profile, errorText(e)));
            return;
        }
        // runRestore and the main window hold the application themselves.
        if (auto.cleanPlan(plan))
            this.runRestore(null, profile, plan.planId, launches(plan.plan));
        else
            this._openMain().showOffered(profile, plan);
        this._dropAutostart();
    }

    _notify(id, {title, body}) {
        const n = new Gio.Notification();
        n.set_title(title);
        n.set_body(body);
        this.send_notification(id, n);
    }

    // _notifyThenDrop sends a notification, flushes the connection so that it
    // is not lost when the application exits, then drops the hold.
    _notifyThenDrop(text) {
        this._notify('result', text);
        Gio.DBus.session.flush(null, (conn, res) => {
            try {
                conn.flush_finish(res);
            } catch (e) {
                logError(e, 'flush');
            }
            this._dropAutostart();
        });
    }

    // _dropAutostart releases the hold of the autostart flow (once); the
    // application exits when nothing else holds it.
    _dropAutostart() {
        if (!this._autostartHeld)
            return;
        this._autostartHeld = false;
        this.release();
    }

    // _background: the work goes on without a window (FR-807, FR-809).
    _background(mode) {
        if (this._mode === IDLE)
            this.hold();
        this._mode = mode;
        this._main?.destroy();
    }

    // _finish sends the last notification and quits (FR-808, FR-812). The
    // connection is flushed first so the notification is not lost on exit.
    _finish(title, body) {
        this.withdraw_notification('recording');
        const n = new Gio.Notification();
        n.set_title(title);
        n.set_body(body);
        this.send_notification('result', n);
        Gio.DBus.session.flush(null, (conn, res) => {
            try {
                conn.flush_finish(res);
            } catch (e) {
                logError(e, 'flush');
            }
            this.quit();
        });
    }

    // --- Restore (FR-807, FR-808)

    async runRestore(_parent, profile, planId, launchCount) {
        if (this._mode !== IDLE)
            return;
        this._background(RESTORING);
        let title, body;
        try {
            const {results, warnings} = await daemon.restoreRun(planId, launchCount);
            title = `Profile ${clean(profile)} restored`;
            body = [restoreSummary(results), ...warnings.map(clean)].join('\n');
        } catch (e) {
            title = `Profile ${clean(profile)} not restored`;
            body = errorText(e);
        }
        this._finish(title, body);
    }

    // --- Recording (FR-809…FR-812)

    // target: the profile the windows are added to (specs/profile-edit FR-905).
    async startRecording(parent, target = null) {
        if (this._mode !== IDLE)
            return;
        try {
            await daemon.recordStart();
        } catch (e) {
            if (e instanceof daemon.ResultError && e.result === 'RecordingActive') {
                // FR-810, FR-816: a recording left open (e.g. by a crashed GUI).
                const answer = await choose(parent, 'A recording is already open',
                    'Save it into a profile, or discard it and start again?',
                    [['discard', 'Discard', 'destructive'], ['stop', 'Save…', 'suggested']]);
                if (answer === 'stop')
                    this._enterRecording(true);
                else if (answer === 'discard')
                    await this._discardOpen(parent);
                return;
            }
            await alert(parent, 'Could not start the recording', errorText(e));
            return;
        }
        this._target = target;
        this._enterRecording(false);
    }

    // _discardOpen discards a recording left open, from the main window: the
    // window stays (FR-816).
    async _discardOpen(parent) {
        try {
            await daemon.recordCancel();
        } catch (e) {
            if (!(e instanceof daemon.ResultError && e.result === 'NoRecording')) {
                await alert(parent, 'Could not discard the recording', errorText(e));
                return;
            }
        }
        await alert(parent, 'Recording discarded', 'Nothing was saved. You can start a new recording now.');
    }

    _enterRecording(openStop) {
        this._background(RECORDING);
        if (openStop)
            this._openStop();
        else
            this._notifyRecording();
    }

    _notifyRecording() {
        const n = new Gio.Notification();
        if (this._target === null) {
            n.set_title('Recording');
            n.set_body('Open and arrange your applications, then press Stop.');
        } else {
            n.set_title(`Adding to profile ${clean(this._target)}`);
            n.set_body('Open and arrange the applications to add, then press Stop.');
        }
        n.set_priority(Gio.NotificationPriority.URGENT);
        n.add_button('Stop', 'app.stop');
        n.set_default_action('app.stop');
        this.send_notification('recording', n);
    }

    _openStop() {
        if (this._mode !== RECORDING)
            return;
        if (this._stopWindow) {
            this._stopWindow.present();
            return;
        }
        this.withdraw_notification('recording');
        const handlers = {
            onStop: (name, win) => this._stop(name, win),
            onDiscard: win => this._discard(win),
            onCancel: () => {
                this._stopWindow = null;
                if (this._mode === RECORDING)
                    this._notifyRecording();
            },
        };
        this._stopWindow = this._target === null
            ? new StopWindow(this, handlers) : new AddWindow(this, this._target, handlers);
        this._stopWindow.present();
    }

    // _discard leaves recording mode without saving (FR-816). NoRecording
    // counts as discarded: the recording is closed already.
    async _discard(win) {
        this._mode = STOPPING;
        try {
            await daemon.recordCancel();
        } catch (e) {
            if (!(e instanceof daemon.ResultError && e.result === 'NoRecording')) {
                this._mode = RECORDING;
                win.showError(errorText(e));
                return;
            }
        }
        this._stopWindow = null;
        win.finish();
        this._finish('Recording discarded', 'Nothing was saved.');
    }

    async _stop(name, win) {
        this._mode = STOPPING;
        let title, body;
        const adding = this._target !== null;
        try {
            if (adding) {
                const {windows, warnings} = await daemon.recordAppend(name);
                title = 'Applications added';
                body = addSummary(name, windows, warnings);
            } else {
                const {windows, warnings} = await daemon.recordStop(name);
                title = 'Layout saved';
                body = stopSummary(name, windows, warnings);
            }
        } catch (e) {
            if (e instanceof daemon.ResultError && (adding ? !appendEnds(e.result) : e.result === 'ProfileInvalid')) {
                this._mode = RECORDING;
                win.showError(errorText(e));
                return;
            }
            title = adding ? 'Applications not added' : 'Layout not saved';
            body = errorText(e);
        }
        this._stopWindow = null;
        win.finish();
        this._finish(title, body);
    }
});

new PreppyApplication().run([System.programInvocationName, ...System.programArgs]);
