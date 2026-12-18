// SPDX-License-Identifier: GPL-2.0-or-later

package restore

import (
	"testing"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
)

// specs/profiles FR-609: the only window of the nearest parent with a window.
func TestCallerWindow(t *testing.T) {
	const term = "term.desktop"
	cases := []struct {
		name    string
		open    []string
		parents []uint32
		want    string
	}{
		{"one window", []string{term + "|||||10", "b.desktop|||||20"}, []uint32{30, 10, 1}, "1"},
		{"two windows", []string{term + "|||||10", term + "|||||10"}, []uint32{30, 10, 1}, ""},
		{"a dialog does not count", []string{term + "|||||10", term + "|DIALOG||||10", term + "||1|||10"}, []uint32{10}, "1"},
		{"no parent has a window", []string{term + "|||||10"}, []uint32{30, 1}, ""},
		{"caller unknown", []string{term + "|||||10"}, nil, ""},
		{"nearest parent decides", []string{term + "|||||10", term + "|||||10", "shell.desktop|||||5"}, []uint32{10, 5}, ""},
		{"window without pid", []string{term}, []uint32{0, 10}, ""},
	}
	for _, c := range cases {
		if got := CallerWindow(openWindows(t, c.open...), c.parents); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// AC-609, AC-609b, AC-609d: the calling window does not make its application
// already open, and a D-Bus application opens a new window instead of raising
// it; another window of the application and other applications still count.
func TestPlanCaller(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	r := record.Rect{Width: 10, Height: 10}
	rec := loaded(2, mons, win(1, 1, "term.desktop", &monA, r), win(2, 2, "term.desktop", &monA, r), win(3, 3, "files.desktop", &monA, r))
	dbusApp := resolve.Launch{Method: resolve.MethodDBus, DesktopID: "term.desktop", BusName: "term", NewWindow: true}
	resolved := []resolve.Launch{dbusApp, dbusApp, exec("files")}

	p, _ := BuildPlan(rec, resolved, mons, Open{Windows: openWindows(t, "term.desktop", "files.desktop"), Caller: "1"}, false)
	for i, want := range []Action{ActionLaunch, ActionLaunch, ActionAlreadyOpen} {
		if p.Entries[i].Action != want {
			t.Errorf("#%d: %s, want %s", i+1, p.Entries[i].Action, want)
		}
	}
	for i := range 2 {
		if a := p.Entries[i].Launch.Action; a != resolve.NewWindowAction {
			t.Errorf("#%d: action %q, want new-window", i+1, a)
		}
	}

	p, _ = BuildPlan(rec, resolved, mons, Open{Windows: openWindows(t, "term.desktop", "term.desktop"), Caller: "1"}, false)
	if a := p.Entries[0].Action; a != ActionAlreadyOpen {
		t.Errorf("another window is open: %s", a)
	}
}

// specs/gui FR-813, AC-813: an open window of the preppy GUI never counts as
// open, by either id.
func TestCountsAsOpenGUI(t *testing.T) {
	ws := openWindows(t, "io.github.bakiatmaca.Preppy.Gui.desktop", "org.gnome.TextEditor.desktop")
	if countsAsOpen(ws[0]) || !countsAsOpen(ws[1]) {
		t.Errorf("countsAsOpen = %v, %v; want false, true", countsAsOpen(ws[0]), countsAsOpen(ws[1]))
	}
}
