// SPDX-License-Identifier: GPL-2.0-or-later
// preppy GUI (specs/gui): a single-instance Adw.Application (FR-801) with
// three modes after the start checks:
//   idle      the main window (profiles, plan);
//   restoring no window; RestoreRun runs; a notification, then quit (FR-807, FR-808);
//   recording no window; an urgent notification with "Stop" (FR-809, FR-810);
//             the Stop dialog; a notification, then quit (FR-811, FR-812).
import GObject from 'gi://GObject';
import Gio from 'gi://Gio';
// Gtk is imported first so that version 4.0 is loaded, not 3.0.
import 'gi://Gtk?version=4.0';
import Adw from 'gi://Adw?version=1';
import System from 'system';

import * as daemon from './daemonClient.js';
import {MainWindow} from './mainWindow.js';
import {StopWindow} from './stopWindow.js';
import {AddWindow} from './addWindow.js';
import {clean, messageFor, restoreSummary, stopSummary, addSummary, appendEnds} from './text.js';
import {alert, choose} from './ui.js';

export const APP_ID = 'io.github.bakiatmaca.Preppy.Gui';

const IDLE = 'idle', RESTORING = 'restoring', RECORDING = 'recording', STOPPING = 'stopping';

function errorText(e) {
    return e instanceof daemon.ResultError ? messageFor(e.result, e.detail) : clean(String(e));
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
    }

    vfunc_startup() {
        super.vfunc_startup();
        // Application actions are exported on the session bus (org.gtk.Actions):
        // any process of the user can activate them. Keep them harmless: an
        // action may open a window but must never start a restore, a recording
        // or a stop by itself, nor take a plan id (security audit G-06).
        const stop = new Gio.SimpleAction({name: 'stop'});
        stop.connect('activate', () => this._openStop());
        this.add_action(stop);
    }

    // A second launch lands here in the running instance (FR-801, FR-810).
    vfunc_activate() {
        switch (this._mode) {
        case RECORDING:
            this._openStop();
            return;
        case RESTORING:
        case STOPPING:
            return;
        }
        if (this._main) {
            this._main.present();
            return;
        }
        this._main = new MainWindow(this);
        this._main.connect('destroy', () => {
            this._main = null;
        });
        this._main.present();
        this._main.start();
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
