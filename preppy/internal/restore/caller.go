// SPDX-License-Identifier: GPL-2.0-or-later

package restore

import "github.com/bakiatmaca/preppy/preppy/internal/extproto"

// countsAsOpen reports whether w makes its application "already open"
// (FR-310): a NORMAL window that is not transient for another one and is not
// a window of the preppy GUI (specs/gui FR-813).
func countsAsOpen(w extproto.Window) bool {
	_, transient := w.TransientFor()
	return w.WindowType == extproto.WindowTypeNormal && !transient && !w.PreppyGUI()
}

// CallerWindow is the id of the window in which the restore was asked for
// (specs/profiles FR-609): the only open window of the nearest of parents,
// the parent processes of the caller (nearest first), that has a window. ""
// if none has one or if it has several: it is then not known which one it is.
func CallerWindow(ws []extproto.Window, parents []uint32) string {
	for _, parent := range parents {
		id, n := "", 0
		for _, w := range ws {
			if pid, ok := w.PID(); ok && pid == parent && countsAsOpen(w) {
				id = w.ID
				n++
			}
		}
		switch {
		case n == 1:
			return id
		case n > 1:
			return ""
		}
	}
	return ""
}
