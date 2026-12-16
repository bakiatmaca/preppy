// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"reflect"
	"testing"
)

func nautilusEnd(t *testing.T, ids ...string) []map[string]any {
	var out []map[string]any
	for i, id := range ids {
		out = append(out, map[string]any{"id": id, "stable_sequence": float64(i + 1), "pid": 50.0,
			"app_id": "org.gnome.Nautilus.desktop", "gtk_application_id": "org.gnome.Nautilus"})
	}
	return out
}

// AC-218a: one Nautilus window on screen, one property entry: the window
// gets its locations.
func TestAttachLocationsOne(t *testing.T) {
	end := windows(t, append(nautilusEnd(t, "1"), map[string]any{"id": "2", "stable_sequence": 9.0, "app_id": "x.desktop"}))
	r := Normalize(nil, end, nil, nil)
	locs := map[string][]string{"/org/gnome/Nautilus/window/1": {"file:///home/u/Documents"}}
	AttachLocations(&r, end, locs)
	if !reflect.DeepEqual(r.Windows[0].Locations, []string{"file:///home/u/Documents"}) || r.Windows[0].LocationsAmbiguous {
		t.Errorf("nautilus window = %+v", r.Windows[0])
	}
	if r.Windows[1].Locations != nil || r.Windows[1].LocationsAmbiguous {
		t.Errorf("other window got locations: %+v", r.Windows[1])
	}
	locs["/org/gnome/Nautilus/window/1"][0] = "changed"
	if r.Windows[0].Locations[0] != "file:///home/u/Documents" {
		t.Error("result aliases the input")
	}
}

// Two Nautilus windows on screen (one from before Begin): no guess, the
// recorded one is marked ambiguous.
func TestAttachLocationsAmbiguous(t *testing.T) {
	end := windows(t, nautilusEnd(t, "1", "2"))
	r := Normalize([]string{"1"}, end, nil, nil)
	AttachLocations(&r, end, map[string][]string{"/w/1": {"file:///a"}, "/w/2": {"file:///b"}})
	if len(r.Windows) != 1 || r.Windows[0].Locations != nil || !r.Windows[0].LocationsAmbiguous {
		t.Errorf("windows = %+v", r.Windows)
	}
}

// AC-218b: the property could not be read (nil): locations "absent", not
// ambiguous. A count mismatch (one window, two entries) is ambiguous.
func TestAttachLocationsUnknown(t *testing.T) {
	end := windows(t, nautilusEnd(t, "1"))
	r := Normalize(nil, end, nil, nil)
	AttachLocations(&r, end, nil)
	if r.Windows[0].Locations != nil || r.Windows[0].LocationsAmbiguous {
		t.Errorf("nil locations: %+v", r.Windows[0])
	}
	AttachLocations(&r, end, map[string][]string{"/w/1": {"file:///a"}, "/w/2": {"file:///b"}})
	if r.Windows[0].Locations != nil || !r.Windows[0].LocationsAmbiguous {
		t.Errorf("count mismatch: %+v", r.Windows[0])
	}
}

// NeedsLocations: the property is read only if a Nautilus window is recorded.
func TestNeedsLocations(t *testing.T) {
	end := windows(t, nautilusEnd(t, "1"))
	if !NeedsLocations(Normalize(nil, end, nil, nil)) {
		t.Error("nautilus recorded: false")
	}
	if NeedsLocations(Normalize([]string{"1"}, end, nil, nil)) {
		t.Error("nothing recorded: true")
	}
}
