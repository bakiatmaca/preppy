// SPDX-License-Identifier: GPL-2.0-or-later
// Order logic of moving plan rows, without GTK (specs/profile-reorder).

// dropIndex is the index of the row from after it is dropped into a gap; gap
// i is above row i, the last one below all rows.
export function dropIndex(from, gap) {
    return gap > from ? gap - 1 : gap;
}

// movedOrder returns orders with the element at from moved to the index to, or
// null if nothing changes or to is outside the list (FR-1002, FR-1004).
export function movedOrder(orders, from, to) {
    if (from === to || to < 0 || to >= orders.length)
        return null;
    const out = [...orders];
    out.splice(to, 0, ...out.splice(from, 1));
    return out;
}
