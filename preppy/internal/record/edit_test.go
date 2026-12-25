// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"math"
	"reflect"
	"testing"
)

func editWindow(order int, app string, seq, stack uint32, focus bool) Window {
	return Window{Order: order, AppID: &app, StableSequence: seq, StackingIndex: stack, HasFocus: focus}
}

var monA = Monitor{MonitorID: MonitorID{Connector: "A", Serial: "h1:a"}, Logical: &Logical{Width: 1920, Height: 1080, Scale: 1, Primary: true}}

// AC-902: only the window is gone; the others keep everything but order.
func TestRemoveWindow(t *testing.T) {
	r := Recording{Windows: []Window{
		editWindow(1, "edit", 10, 2, false), editWindow(2, "edit", 11, 0, true), editWindow(3, "files", 12, 1, false),
	}, Monitors: []Monitor{monA}}
	got, ok := RemoveWindow(r, 1)
	want := Recording{Windows: []Window{editWindow(1, "edit", 11, 0, true), editWindow(2, "files", 12, 1, false)}, Monitors: r.Monitors}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("RemoveWindow = %+v, %v; want %+v", got, ok, want)
	}
	if r.Windows[1].Order != 2 || len(r.Windows) != 3 {
		t.Error("argument changed")
	}
	if got, ok := RemoveWindow(r, 4); ok || len(got.Windows) != 3 {
		t.Errorf("unknown order: %+v, %v", got, ok)
	}
	if got, ok := RemoveWindow(Recording{Windows: r.Windows[:1]}, 1); !ok || got.Windows == nil || len(got.Windows) != 0 {
		t.Errorf("last window: %+v, %v", got, ok)
	}
}

// specs/profile-reorder AC-1005, AC-1005b, AC-1009: the stored sequence values
// go to the windows in the new order; nothing else changes.
func TestReorder(t *testing.T) {
	r := Recording{Windows: []Window{
		editWindow(1, "a", 10, 2, true), editWindow(2, "b", 20, 0, false), editWindow(3, "c", 30, 1, false),
	}, Monitors: []Monitor{monA}}
	got, ok := Reorder(r, []int{2, 3, 1})
	want := Recording{Windows: []Window{
		editWindow(1, "b", 10, 0, false), editWindow(2, "c", 20, 1, false), editWindow(3, "a", 30, 2, true),
	}, Monitors: r.Monitors}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("Reorder = %+v, %v; want %+v", got, ok, want)
	}
	if r.Windows[0].StableSequence != 10 || *r.Windows[0].AppID != "a" {
		t.Error("argument changed")
	}

	// Values that are not ascending in the file, or equal.
	odd := Recording{Windows: []Window{editWindow(1, "a", 7, 0, false), editWindow(2, "b", 7, 1, false), editWindow(3, "c", 3, 2, false)}}
	got, ok = Reorder(odd, []int{3, 2, 1})
	if !ok || got.Windows[0].StableSequence != 3 || got.Windows[1].StableSequence != 7 || got.Windows[2].StableSequence != 7 ||
		*got.Windows[1].AppID != "b" || *got.Windows[2].AppID != "a" {
		t.Errorf("equal values: %+v, %v", got, ok)
	}

	for _, bad := range [][]int{nil, {1, 2}, {1, 2, 2}, {1, 2, 4}, {0, 1, 2}, {1, 2, 3, 3}} {
		if got, ok := Reorder(r, bad); ok {
			t.Errorf("Reorder(%v) = %+v; want refused", bad, got)
		}
	}
}

// AC-907, AC-907b, AC-914: added windows come last, whatever their sequence;
// the stored ones, also of the same application, do not change.
func TestAppend(t *testing.T) {
	r := Recording{Windows: []Window{editWindow(1, "edit", 900, 7, true), editWindow(2, "files", 901, 3, false)}, Monitors: []Monitor{monA}}
	added := Recording{Windows: []Window{editWindow(1, "edit", 4, 6, false), editWindow(2, "term", 5, 2, true)}, Monitors: []Monitor{monA}}
	got := Append(r, added)
	want := Recording{Windows: []Window{
		r.Windows[0], r.Windows[1],
		editWindow(3, "edit", 902, 9, false), editWindow(4, "term", 903, 8, false),
	}, Monitors: []Monitor{monA}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Append = %+v; want %+v", got, want)
	}
	if added.Windows[0].Order != 1 || len(r.Windows) != 2 {
		t.Error("arguments changed")
	}

	r.Windows[0].HasFocus = false
	if got := Append(r, added); !got.Windows[3].HasFocus {
		t.Error("focus of the added window lost although the profile has none")
	}
	r.Windows[0].StableSequence = math.MaxUint32
	if got := Append(r, added); got.Windows[2].StableSequence != math.MaxUint32 {
		t.Errorf("sequence wrapped: %d", got.Windows[2].StableSequence)
	}
}

// AC-913: unknown monitors are taken over only when used; a window on a
// monitor with another geometry is converted to the stored one.
func TestAppendMonitors(t *testing.T) {
	on := func(m Monitor, r Rect) Window {
		id := m.MonitorID
		w := editWindow(1, "x", 1, 0, false)
		w.Monitor, w.FrameRect = &id, r
		return w
	}
	big := monA
	big.Logical = &Logical{X: 100, Width: 3840, Height: 2160, Scale: 1}
	monB := Monitor{MonitorID: MonitorID{Connector: "B"}, Logical: &Logical{X: 3940, Width: 1280, Height: 800, Scale: 1}}
	monC := Monitor{MonitorID: MonitorID{Connector: "C"}}
	r := Recording{Windows: []Window{on(monA, Rect{1, 2, 3, 4})}, Monitors: []Monitor{monA}}
	bRect := Rect{4000, 10, 300, 200}
	added := Recording{Windows: []Window{on(big, Rect{2020, 1080, 960, 540}), on(monB, bRect)}, Monitors: []Monitor{big, monB, monC}}

	got := Append(r, added)
	if !reflect.DeepEqual(got.Monitors, []Monitor{monA, monB}) {
		t.Errorf("monitors = %+v", got.Monitors)
	}
	if fr := got.Windows[1].FrameRect; fr != (Rect{960, 540, 480, 270}) {
		t.Errorf("converted rect = %+v", fr)
	}
	if fr := got.Windows[2].FrameRect; fr != bRect {
		t.Errorf("rect on the new monitor = %+v", fr)
	}
	if got.Windows[0].FrameRect != (Rect{1, 2, 3, 4}) {
		t.Error("stored window changed")
	}

	// The topology is unknown now: nothing to convert with.
	added.Monitors = nil
	got = Append(r, added)
	if len(got.Windows) != 3 || got.Windows[1].FrameRect != added.Windows[0].FrameRect || len(got.Monitors) != 1 {
		t.Errorf("without a topology: %+v", got)
	}
}
