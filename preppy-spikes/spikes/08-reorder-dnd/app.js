// SPDX-License-Identifier: GPL-2.0-or-later
// Spike 08. Usage: gjs -m app.js [--auto]
import Adw from 'gi://Adw?version=1';
import System from 'system';
import {Spike} from './reorder.js';

const auto = System.programArgs.includes('--auto');
const app = new Adw.Application({application_id: 'io.github.bakiatmaca.Preppy.Spike08'});
app.connect('activate', () => {
    const spike = new Spike(app, 14);
    if (auto)
        spike.win.fullscreen();
    spike.win.present();
    if (auto) {
        import('./auto.js').then(m => m.run(spike)).catch(e => {
            printerr('FAILED', e, e.stack);
        }).finally(() => app.quit());
    }
});
await app.runAsync([]);
