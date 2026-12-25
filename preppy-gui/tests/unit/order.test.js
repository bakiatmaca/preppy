// SPDX-License-Identifier: GPL-2.0-or-later
// Unit tests for src/order.js (specs/profile-reorder FR-1002, FR-1004).
// Run: gjs -m tests/unit/order.test.js (tools/unit-test.sh runs them on the test VM).
import {eq, done} from './lib.js';
import {dropIndex, movedOrder} from '../../src/order.js';

eq('gap above the row itself', dropIndex(1, 1), 1);
eq('gap below the row itself', dropIndex(1, 2), 1);
eq('gap further down', dropIndex(0, 3), 2);
eq('gap further up', dropIndex(2, 0), 0);

const orders = [1, 2, 3];
eq('first to the end', movedOrder(orders, 0, 2), [2, 3, 1]);
eq('last to the start', movedOrder(orders, 2, 0), [3, 1, 2]);
eq('one down', movedOrder(orders, 0, 1), [2, 1, 3]);
eq('argument unchanged', orders, [1, 2, 3]);
eq('same position', movedOrder(orders, 1, 1), null);
eq('above the first row', movedOrder(orders, 0, -1), null);
eq('below the last row', movedOrder(orders, 2, 3), null);
eq('one row', movedOrder([1], 0, 1), null);

done();
