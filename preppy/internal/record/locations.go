// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"fmt"
	"slices"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/filemanager"
)

func isNautilus(appID, gtkID *string) bool {
	deref := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return filemanager.IsNautilus(deref(appID), deref(gtkID))
}

// NeedsLocations reports whether r has a Nautilus window, i.e. whether
// OpenWindowsWithLocations has to be read (FR-218).
func NeedsLocations(r Recording) bool {
	for _, w := range r.Windows {
		if isNautilus(w.AppID, w.GtkApplicationID) {
			return true
		}
	}
	return false
}

// AttachLocations puts the OpenWindowsWithLocations result on the recorded
// Nautilus windows (FR-218). minor is the extension's minor version of the
// GetWindows reply that gave end.
//
// From extension 1.2 (extproto.MinWindowObjectPathMinor) a recorded window
// gets the list whose key is its gtk_window_object_path: the end window with
// the same stable_sequence carries it. The list is the window's tabs in tab
// order. A window with no path, or no non-empty list under its path, is marked
// ambiguous.
//
// With an older extension paths cannot be matched to compositor windows, so
// it only assigns when the match is certain: exactly one Nautilus top-level
// window at End and exactly one property entry. Otherwise every recorded
// Nautilus window is marked ambiguous.
//
// locs nil means "could not be read": nothing is assigned and nothing is
// marked. Pure; copies what it keeps.
func AttachLocations(r *Recording, end []extproto.Window, minor uint32, locs map[string][]string) {
	if minor >= extproto.MinWindowObjectPathMinor {
		attachByPath(r, end, locs)
		return
	}
	onScreen := 0
	for _, w := range end {
		if topLevelNautilus(w) {
			onScreen++
		}
	}
	var only []string
	certain := onScreen == 1 && len(locs) == 1
	for _, v := range locs {
		only = v
	}
	for i := range r.Windows {
		w := &r.Windows[i]
		if !isNautilus(w.AppID, w.GtkApplicationID) {
			continue
		}
		w.Locations, w.LocationsAmbiguous = nil, false
		switch {
		case locs == nil:
		case certain:
			w.Locations = slices.Clone(only)
		default:
			w.LocationsAmbiguous = true
		}
	}
}

// attachByPath is AttachLocations for an extension that sends
// gtk_window_object_path.
func attachByPath(r *Recording, end []extproto.Window, locs map[string][]string) {
	paths := make(map[uint32]string)
	for _, w := range end {
		if !topLevelNautilus(w) {
			continue
		}
		if p, ok := w.GtkWindowObjectPath(); ok {
			paths[w.StableSequence] = p
		}
	}
	for i := range r.Windows {
		w := &r.Windows[i]
		if !isNautilus(w.AppID, w.GtkApplicationID) {
			continue
		}
		w.Locations, w.LocationsAmbiguous = nil, false
		if locs == nil {
			continue
		}
		if l := locs[paths[w.StableSequence]]; len(l) > 0 {
			w.Locations = slices.Clone(l)
		} else {
			w.LocationsAmbiguous = true
		}
	}
}

// topLevelNautilus reports whether w is a NORMAL, non-transient Nautilus
// window (the K10 filter; a Save dialog from Nautilus does not count).
func topLevelNautilus(w extproto.Window) bool {
	if w.WindowType != extproto.WindowTypeNormal {
		return false
	}
	if _, ok := w.TransientFor(); ok {
		return false
	}
	app, _ := w.AppID()
	gtk, _ := w.GtkApplicationID()
	return filemanager.IsNautilus(app, gtk)
}

// UnmatchedLocations counts the recorded Nautilus windows marked ambiguous by
// AttachLocations: they will open at the default folder (FR-218 warning).
func UnmatchedLocations(r Recording) int {
	n := 0
	for _, w := range r.Windows {
		if w.LocationsAmbiguous {
			n++
		}
	}
	return n
}

// UnmatchedLocationsWarning is the Stop warning for n windows counted by
// UnmatchedLocations; "" for 0.
func UnmatchedLocationsWarning(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "Files: 1 window could not be matched to its folders; it will open at the default folder"
	}
	return fmt.Sprintf("Files: %d windows could not be matched to their folders; they will open at the default folder", n)
}
