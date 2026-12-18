// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"reflect"
	"strings"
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
	AttachLocations(&r, end, 1, locs)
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
	AttachLocations(&r, end, 1, map[string][]string{"/w/1": {"file:///a"}, "/w/2": {"file:///b"}})
	if len(r.Windows) != 1 || r.Windows[0].Locations != nil || !r.Windows[0].LocationsAmbiguous {
		t.Errorf("windows = %+v", r.Windows)
	}
}

// AC-218b: the property could not be read (nil): locations "absent", not
// ambiguous. A count mismatch (one window, two entries) is ambiguous.
func TestAttachLocationsUnknown(t *testing.T) {
	end := windows(t, nautilusEnd(t, "1"))
	r := Normalize(nil, end, nil, nil)
	AttachLocations(&r, end, 1, nil)
	if r.Windows[0].Locations != nil || r.Windows[0].LocationsAmbiguous {
		t.Errorf("nil locations: %+v", r.Windows[0])
	}
	AttachLocations(&r, end, 1, map[string][]string{"/w/1": {"file:///a"}, "/w/2": {"file:///b"}})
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

// nautilusPaths is nautilusEnd with a gtk_window_object_path per window
// (extension 1.2); paths[i] belongs to ids[i].
func nautilusPaths(t *testing.T, ids, paths []string) []map[string]any {
	out := nautilusEnd(t, ids...)
	for i := range out {
		out[i]["gtk_window_object_path"] = paths[i]
	}
	return out
}

// AC-218c: extension 1.2, three Nautilus windows: each gets its own list,
// tabs in order; nothing is ambiguous, no warning.
func TestAttachLocationsByPath(t *testing.T) {
	end := windowsMinor(t, 2, nautilusPaths(t, []string{"1", "2", "3"}, []string{"/w1", "/w2", "/w3"}))
	r := Normalize(nil, end, nil, nil)
	locs := map[string][]string{"/w1": {"file:///a"}, "/w2": {"file:///b", "file:///c"}, "/w3": {"file:///d"}}
	AttachLocations(&r, end, 2, locs)
	want := map[uint32][]string{1: {"file:///a"}, 2: {"file:///b", "file:///c"}, 3: {"file:///d"}}
	for _, w := range r.Windows {
		if !reflect.DeepEqual(w.Locations, want[w.StableSequence]) || w.LocationsAmbiguous {
			t.Errorf("window %d = %v, ambiguous %v; want %v", w.StableSequence, w.Locations, w.LocationsAmbiguous, want[w.StableSequence])
		}
	}
	if n := UnmatchedLocations(r); n != 0 || UnmatchedLocationsWarning(n) != "" {
		t.Errorf("unmatched = %d, warning %q", n, UnmatchedLocationsWarning(n))
	}
	locs["/w2"][0] = "changed"
	if r.Windows[1].Locations[0] != "file:///b" {
		t.Error("result aliases the input")
	}
}

// Extension 1.2: a window from before Begin is not recorded and its list is
// not used; a window without a path, or whose path has no list, is ambiguous.
func TestAttachLocationsByPathUnmatched(t *testing.T) {
	end := windowsMinor(t, 2, nautilusPaths(t, []string{"1", "2", "3", "4"}, []string{"/w1", "", "/w3", "/w4"}))
	r := Normalize([]string{"1"}, end, nil, nil)
	AttachLocations(&r, end, 2, map[string][]string{"/w1": {"file:///a"}, "/w4": {"file:///d"}, "/w3": {}})
	got := map[uint32]bool{}
	for _, w := range r.Windows {
		got[w.StableSequence] = w.LocationsAmbiguous
		if w.StableSequence == 4 && !reflect.DeepEqual(w.Locations, []string{"file:///d"}) {
			t.Errorf("window 4 = %v", w.Locations)
		}
	}
	if !reflect.DeepEqual(got, map[uint32]bool{2: true, 3: true, 4: false}) {
		t.Errorf("ambiguous by window = %v", got)
	}
	if n := UnmatchedLocations(r); n != 2 {
		t.Errorf("unmatched = %d, want 2", n)
	}
}

// Extension 1.2, property not read: nothing assigned, nothing marked.
func TestAttachLocationsByPathUnknown(t *testing.T) {
	end := windowsMinor(t, 2, nautilusPaths(t, []string{"1"}, []string{"/w1"}))
	r := Normalize(nil, end, nil, nil)
	AttachLocations(&r, end, 2, nil)
	if r.Windows[0].Locations != nil || r.Windows[0].LocationsAmbiguous {
		t.Errorf("nil locations: %+v", r.Windows[0])
	}
}

// AC-218d: extension 1.1, two Nautilus windows, two lists: both ambiguous,
// one warning naming 2 windows.
func TestAttachLocationsOldExtensionTwoWindows(t *testing.T) {
	end := windows(t, nautilusEnd(t, "1", "2"))
	r := Normalize(nil, end, nil, nil)
	AttachLocations(&r, end, 1, map[string][]string{"/w/1": {"file:///a"}, "/w/2": {"file:///b"}})
	for _, w := range r.Windows {
		if w.Locations != nil || !w.LocationsAmbiguous {
			t.Errorf("window %d = %+v", w.StableSequence, w)
		}
	}
	n := UnmatchedLocations(r)
	want := "Files: 2 windows could not be matched to their folders; they will open at the default folder"
	if n != 2 || UnmatchedLocationsWarning(n) != want {
		t.Errorf("unmatched = %d, warning %q", n, UnmatchedLocationsWarning(n))
	}
	if w := UnmatchedLocationsWarning(1); !strings.Contains(w, "1 window could") {
		t.Errorf("warning for 1 = %q", w)
	}
}
