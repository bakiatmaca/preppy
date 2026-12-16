// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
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
// Nautilus windows (FR-218). Nautilus window paths cannot be matched to
// compositor windows, so it only assigns when the match is certain: exactly
// one Nautilus top-level window at End and exactly one property entry.
// Otherwise every recorded Nautilus window is marked ambiguous and gets no
// locations. locs nil means "could not be read": nothing is assigned and
// nothing is marked. Pure; copies what it keeps.
func AttachLocations(r *Recording, end []extproto.Window, locs map[string][]string) {
	onScreen := 0
	for _, w := range end {
		if w.WindowType != extproto.WindowTypeNormal {
			continue
		}
		if _, ok := w.TransientFor(); ok {
			continue
		}
		app, _ := w.AppID()
		gtk, _ := w.GtkApplicationID()
		if filemanager.IsNautilus(app, gtk) {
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
