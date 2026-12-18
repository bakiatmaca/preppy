// SPDX-License-Identifier: GPL-2.0-or-later

package restore

import (
	"testing"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
)

const editor = "org.gnome.TextEditor.desktop"

// AC-311: two Text Editor windows, none open before. The first launch gets
// the first new window, the second launch (its before set holds the first
// window) gets the second.
func TestMatchTwoWindowsInOrder(t *testing.T) {
	before1 := IDs(openWindows(t, "org.gnome.Nautilus.desktop||||1"))
	after1 := openWindows(t, "org.gnome.Nautilus.desktop||||1", editor+"|||a|7")
	w, ok := Match(before1, after1, editor)
	if !ok || w.ID != "a" {
		t.Fatalf("first: %v %q", ok, w.ID)
	}
	before2 := IDs(after1)
	after2 := openWindows(t, "org.gnome.Nautilus.desktop||||1", editor+"|||a|7", editor+"|||b|8")
	w, ok = Match(before2, after2, editor)
	if !ok || w.ID != "b" {
		t.Fatalf("second: %v %q", ok, w.ID)
	}
}

// The smallest stable_sequence wins, whatever the reply order.
func TestMatchSmallestSequence(t *testing.T) {
	now := openWindows(t, editor+"|||c|12", editor+"|||a|10", editor+"|||b|11")
	if w, ok := Match(nil, now, editor); !ok || w.ID != "a" {
		t.Errorf("got %v %q, want a", ok, w.ID)
	}
}

// K10 and AppID filters; an already open window is never matched (FR-310).
func TestMatchFilters(t *testing.T) {
	cases := []struct {
		name   string
		before []string
		now    []string
		appID  string
	}{
		{"old window", []string{"a"}, []string{editor + "|||a|1"}, editor},
		{"dialog", nil, []string{editor + "|DIALOG||a|1"}, editor},
		{"transient", nil, []string{editor + "|NORMAL|x|a|1"}, editor},
		{"other app", nil, []string{"x.desktop|||a|1"}, editor},
		{"no app_id", nil, []string{"|||a|1"}, editor},
		{"empty appID", nil, []string{"|||a|1"}, ""},
		{"temporary appID", nil, []string{"window:3|||a|1"}, "window:3"},
		{"no windows", nil, nil, editor},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if w, ok := Match(c.before, openWindows(t, c.now...), c.appID); ok {
				t.Errorf("matched %q", w.ID)
			}
		})
	}
}

// pid plays no part: a D-Bus-activated window with another pid matches.
func TestMatchIgnoresPID(t *testing.T) {
	// openWindows sets pid 0 ("absent") on every window: the match does not
	// need it.
	if _, ok := Match(nil, openWindows(t, editor+"|||a|1"), editor); !ok {
		t.Error("no match without pid")
	}
}

func TestEntryMatchAppID(t *testing.T) {
	e := Entry{Window: record.Window{AppID: ptr(editor)}, Launch: resolve.Launch{DesktopID: "x.desktop"}}
	if got := e.MatchAppID(); got != editor {
		t.Errorf("recorded app_id: %q", got)
	}
	e.Window.AppID = nil
	if got := e.MatchAppID(); got != "x.desktop" {
		t.Errorf("no app_id: %q, want desktop id", got)
	}
}

const vscode = "com.microsoft.VSCode"

// containers maps pids to containers: 41, 42 run in dev-vscode, 51 in
// other, 60 on the host.
func containerOf(pid uint32) string {
	return map[uint32]string{41: "dev-vscode", 42: "dev-vscode", 51: "other"}[pid]
}

// AC-707 (unit): VS Code open in two containers, same wm_class: each record
// gets the window of its own container, whatever the app_id says.
func TestMatchToolboxTwoContainers(t *testing.T) {
	now := openWindows(t,
		"code-dev-toolbox.desktop|||a|5|51|"+vscode,
		"window:9|||b|6|41|"+vscode,
	)
	if w, ok := MatchToolbox(nil, now, vscode, "dev-vscode", containerOf); !ok || w.ID != "b" {
		t.Errorf("dev-vscode: %v %q, want b", ok, w.ID)
	}
	if w, ok := MatchToolbox(nil, now, vscode, "other", containerOf); !ok || w.ID != "a" {
		t.Errorf("other: %v %q, want a", ok, w.ID)
	}
}

// FR-707: old windows, another wm_class, the host, no pid, dialogs and empty
// keys never match; the smallest stable_sequence wins.
func TestMatchToolboxFilters(t *testing.T) {
	cases := []struct {
		name               string
		before             []string
		now                []string
		wmClass, container string
	}{
		{"old window", []string{"a"}, []string{"|||a|1|41|" + vscode}, vscode, "dev-vscode"},
		{"other wm_class", nil, []string{"|||a|1|41|Code"}, vscode, "dev-vscode"},
		{"host process", nil, []string{"|||a|1|60|" + vscode}, vscode, "dev-vscode"},
		{"no pid", nil, []string{"|||a|1||" + vscode}, vscode, "dev-vscode"},
		{"dialog", nil, []string{"|DIALOG||a|1|41|" + vscode}, vscode, "dev-vscode"},
		{"transient", nil, []string{"||x|a|1|41|" + vscode}, vscode, "dev-vscode"},
		{"no recorded wm_class", nil, []string{"|||a|1|41|"}, "", "dev-vscode"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if w, ok := MatchToolbox(c.before, openWindows(t, c.now...), c.wmClass, c.container, containerOf); ok {
				t.Errorf("matched %q", w.ID)
			}
		})
	}
	now := openWindows(t, "|||c|12|42|"+vscode, "|||a|10|41|"+vscode)
	if w, ok := MatchToolbox(nil, now, vscode, "dev-vscode", containerOf); !ok || w.ID != "a" {
		t.Errorf("smallest sequence: %v %q, want a", ok, w.ID)
	}
}

// Entry.Find takes the toolbox rule when the launch has a container, the
// AppID rule otherwise.
func TestEntryFind(t *testing.T) {
	now := openWindows(t, editor+"|||a|1|60|org.gnome.TextEditor", "window:9|||b|2|41|"+vscode)
	host := Entry{Window: record.Window{AppID: strPtr(editor)}}
	if w, ok := host.Find(nil, now, containerOf); !ok || w.ID != "a" {
		t.Errorf("host: %v %q", ok, w.ID)
	}
	tb := Entry{Window: record.Window{AppID: strPtr("window:4"), WMClass: strPtr(vscode)},
		Launch: resolve.Launch{Container: "dev-vscode", DesktopID: "code-dev-toolbox.desktop"}}
	if w, ok := tb.Find(nil, now, containerOf); !ok || w.ID != "b" {
		t.Errorf("toolbox: %v %q", ok, w.ID)
	}
}

func strPtr(s string) *string { return &s }
