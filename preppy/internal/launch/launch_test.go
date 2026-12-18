// SPDX-License-Identifier: GPL-2.0-or-later

package launch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
)

type call struct {
	dest   string
	path   dbus.ObjectPath
	method string
	args   []any
}

// fakeCaller records calls; errs gives an error per method.
type fakeCaller struct {
	calls []call
	errs  map[string]error
}

func (f *fakeCaller) Call(_ context.Context, dest string, path dbus.ObjectPath, method string, _ dbus.Flags, args ...any) ([]any, error) {
	f.calls = append(f.calls, call{dest, path, method, args})
	if err := f.errs[method]; err != nil {
		return nil, err
	}
	return nil, nil
}

type started struct {
	argv []string
	dir  string
	env  []string
}

// fakeStart records starts and returns pid 4242 or err.
func fakeStart(log *[]started, err error) StartFunc {
	return func(argv []string, dir string, env []string) (uint32, error) {
		*log = append(*log, started{argv, dir, env})
		if err != nil {
			return 0, err
		}
		return 4242, nil
	}
}

func newTest(errs map[string]error, startErr error) (*Starter, *fakeCaller, *[]started) {
	c := &fakeCaller{errs: errs}
	var log []started
	s := &Starter{Caller: c, Env: []string{"HOME=/home/u", "INVOCATION_ID=abc", "WAYLAND_DISPLAY=wayland-0"}, Start: fakeStart(&log, startErr)}
	return s, c, &log
}

func TestLaunchDBus(t *testing.T) {
	s, c, log := newTest(nil, nil)
	l := resolve.Launch{Method: resolve.MethodDBus, BusName: "org.gnome.TextEditor", ObjectPath: "/org/gnome/TextEditor"}
	if w, err := s.Launch(context.Background(), l); err != nil || w != "" {
		t.Fatalf("Launch: %q %v", w, err)
	}
	want := []call{{"org.gnome.TextEditor", "/org/gnome/TextEditor", "org.freedesktop.Application.Activate", []any{map[string]dbus.Variant{}}}}
	if !reflect.DeepEqual(c.calls, want) {
		t.Errorf("calls %+v", c.calls)
	}
	if got := dbus.SignatureOf(c.calls[0].args...).String(); got != "a{sv}" {
		t.Errorf("Activate signature %s", got)
	}
	if len(*log) != 0 {
		t.Errorf("a process was started: %+v", *log)
	}
}

// FR-302, FR-311: a launch with an action calls ActivateAction (sava{sv}).
func TestLaunchDBusAction(t *testing.T) {
	s, c, log := newTest(nil, nil)
	l := resolve.Launch{Method: resolve.MethodDBus, BusName: "org.gnome.TextEditor", ObjectPath: "/org/gnome/TextEditor", Action: "new-window"}
	if w, err := s.Launch(context.Background(), l); err != nil || w != "" {
		t.Fatalf("Launch: %q %v", w, err)
	}
	want := []call{{"org.gnome.TextEditor", "/org/gnome/TextEditor", "org.freedesktop.Application.ActivateAction",
		[]any{"new-window", []dbus.Variant{}, map[string]dbus.Variant{}}}}
	if !reflect.DeepEqual(c.calls, want) {
		t.Errorf("calls %+v", c.calls)
	}
	if got := dbus.SignatureOf(c.calls[0].args...).String(); got != "sava{sv}" {
		t.Errorf("ActivateAction signature %s", got)
	}
	if len(*log) != 0 {
		t.Errorf("a process was started: %+v", *log)
	}
}

func TestLaunchDBusError(t *testing.T) {
	s, _, _ := newTest(map[string]error{activate: dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown", Body: []any{"no such name"}}}, nil)
	_, err := s.Launch(context.Background(), resolve.Launch{Method: resolve.MethodDBus, BusName: "x.Y", ObjectPath: "/x/Y"})
	if err == nil || !strings.Contains(err.Error(), "ServiceUnknown: no such name") {
		t.Errorf("err %v", err)
	}
}

// restore FR-302a: the first location in a new window (org.gtk.Application
// .Open, hint "new-window"), then the other tabs with ShowFolders.
func TestLaunchNautilus(t *testing.T) {
	s, c, _ := newTest(nil, nil)
	l := resolve.Launch{Method: resolve.MethodNautilus, BusName: "org.gnome.Nautilus", ObjectPath: "/org/gnome/Nautilus",
		Locations: []string{"file:///home/u", "file:///tmp", "file:///srv"}}
	if w, err := s.Launch(context.Background(), l); err != nil || w != "" {
		t.Fatalf("Launch: %q %v", w, err)
	}
	want := []call{
		{"org.gnome.Nautilus", "/org/gnome/Nautilus", gtkOpen, []any{[]string{"file:///home/u"}, "new-window", map[string]dbus.Variant{}}},
		{fileManagerName, fileManagerPath, showFolders, []any{[]string{"file:///tmp", "file:///srv"}, ""}},
	}
	if !reflect.DeepEqual(c.calls, want) {
		t.Fatalf("calls %+v", c.calls)
	}
	if got := dbus.SignatureOf(c.calls[0].args...).String(); got != "assa{sv}" {
		t.Errorf("Open signature %s", got)
	}
	if got := dbus.SignatureOf(c.calls[1].args...).String(); got != "ass" {
		t.Errorf("ShowFolders signature %s", got)
	}
}

// One location: no ShowFolders call.
func TestLaunchNautilusOneLocation(t *testing.T) {
	s, c, _ := newTest(nil, nil)
	l := resolve.Launch{Method: resolve.MethodNautilus, BusName: "org.gnome.Nautilus", ObjectPath: "/org/gnome/Nautilus",
		Locations: []string{"file:///home/u"}}
	if _, err := s.Launch(context.Background(), l); err != nil {
		t.Fatal(err)
	}
	if len(c.calls) != 1 || c.calls[0].method != gtkOpen {
		t.Errorf("calls %+v", c.calls)
	}
}

// Open fails: launch failed, no ShowFolders. ShowFolders fails: the window
// was opened; a warning, no error.
func TestLaunchNautilusErrors(t *testing.T) {
	l := resolve.Launch{Method: resolve.MethodNautilus, BusName: "org.gnome.Nautilus", ObjectPath: "/org/gnome/Nautilus",
		Locations: []string{"file:///a", "file:///b"}}
	s, c, _ := newTest(map[string]error{gtkOpen: dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown", Body: []any{"x"}}}, nil)
	if _, err := s.Launch(context.Background(), l); err == nil || !strings.Contains(err.Error(), "could not open Files") || len(c.calls) != 1 {
		t.Errorf("Open error: err %v, calls %+v", err, c.calls)
	}
	s, _, _ = newTest(map[string]error{showFolders: dbus.Error{Name: "org.freedesktop.DBus.Error.Failed", Body: []any{"y"}}}, nil)
	if w, err := s.Launch(context.Background(), l); err != nil || !strings.Contains(w, "Files tabs not opened") {
		t.Errorf("ShowFolders error: warning %q err %v", w, err)
	}
	s, _, _ = newTest(nil, nil)
	if _, err := s.Launch(context.Background(), resolve.Launch{Method: resolve.MethodNautilus}); err == nil {
		t.Error("no locations: no error")
	}
}

// Exec and terminal: started with the session environment, then moved to
// app-preppy-<id>-<pid>.scope.
func TestLaunchExecAndTerminal(t *testing.T) {
	for _, m := range []resolve.Method{resolve.MethodExec, resolve.MethodTerminal} {
		t.Run(string(m), func(t *testing.T) {
			s, c, log := newTest(nil, nil)
			l := resolve.Launch{Method: m, DesktopID: "org.gnome.Ptyxis.desktop", Argv: []string{"ptyxis", "--new-window", "-d", "/src"}, Dir: "/src"}
			if w, err := s.Launch(context.Background(), l); err != nil || w != "" {
				t.Fatalf("Launch: %q %v", w, err)
			}
			want := []started{{[]string{"ptyxis", "--new-window", "-d", "/src"}, "/src", []string{"HOME=/home/u", "WAYLAND_DISPLAY=wayland-0"}}}
			if !reflect.DeepEqual(*log, want) {
				t.Errorf("started %+v", *log)
			}
			if len(c.calls) != 1 || c.calls[0].method != startTransient || c.calls[0].dest != systemdName || c.calls[0].path != systemdPath {
				t.Fatalf("calls %+v", c.calls)
			}
			a := c.calls[0].args
			if got := dbus.SignatureOf(a...).String(); got != "ssa(sv)a(sa(sv))" {
				t.Errorf("StartTransientUnit signature %s", got)
			}
			if a[0] != "app-preppy-org.gnome.Ptyxis-4242.scope" || a[1] != "fail" {
				t.Errorf("name/mode %v %v", a[0], a[1])
			}
			props := reflect.ValueOf(a[2])
			found := false
			for i := 0; i < props.Len(); i++ {
				p := props.Index(i)
				if p.Field(0).String() == "PIDs" {
					found = reflect.DeepEqual(p.Field(1).Interface().(dbus.Variant).Value(), []uint32{4242})
				}
			}
			if !found {
				t.Errorf("PIDs [4242] not in %v", a[2])
			}
		})
	}
}

// AC-307: the Exec= program is missing → error (launch_failed), no scope.
func TestLaunchStartFails(t *testing.T) {
	s, c, _ := newTest(nil, errors.New(`exec: "nope": executable file not found in $PATH`))
	_, err := s.Launch(context.Background(), resolve.Launch{Method: resolve.MethodExec, Argv: []string{"nope"}, Dir: "/"})
	if err == nil || !strings.HasPrefix(err.Error(), "launch failed: ") {
		t.Errorf("err %v", err)
	}
	if len(c.calls) != 0 {
		t.Errorf("calls %+v", c.calls)
	}
}

// The app runs even if the scope cannot be made: a warning, not an error.
func TestLaunchScopeFails(t *testing.T) {
	s, _, log := newTest(map[string]error{startTransient: errors.New("bus closed")}, nil)
	w, err := s.Launch(context.Background(), resolve.Launch{Method: resolve.MethodExec, DesktopID: "a.desktop", Argv: []string{"a"}, Dir: "/"})
	if err != nil || len(*log) != 1 {
		t.Fatalf("err %v, started %d", err, len(*log))
	}
	if !strings.Contains(w, "to its own systemd unit (bus closed)") {
		t.Errorf("warning %q", w)
	}
}

func TestLaunchNoMethod(t *testing.T) {
	s, c, log := newTest(nil, nil)
	for _, l := range []resolve.Launch{
		{Reason: "no .desktop file"},
		{Method: resolve.MethodExec},
		{Method: "weird"},
	} {
		if _, err := s.Launch(context.Background(), l); err == nil {
			t.Errorf("%+v: no error", l)
		}
	}
	if len(c.calls) != 0 || len(*log) != 0 {
		t.Errorf("something was started: %+v %+v", c.calls, *log)
	}
}

func TestScopeName(t *testing.T) {
	cases := map[string]string{
		"org.gnome.TextEditor.desktop": `app-preppy-org.gnome.TextEditor-7.scope`,
		"gnome-display-panel.desktop":  `app-preppy-gnome\x2ddisplay\x2dpanel-7.scope`,
		"":                             `app-preppy-unknown-7.scope`,
		".hidden":                      `app-preppy-\x2ehidden-7.scope`,
		"a b/ç.desktop":                `app-preppy-a\x20b\x2f\xc3\xa7-7.scope`,
	}
	for in, want := range cases {
		if got := ScopeName(in, 7); got != want {
			t.Errorf("ScopeName(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestSessionEnv(t *testing.T) {
	in := []string{"PATH=/usr/bin", "NOTIFY_SOCKET=/run/x", "JOURNAL_STREAM=8:9", "DISPLAY=:0", "MANAGERPID=1"}
	if got, want := SessionEnv(in), []string{"PATH=/usr/bin", "DISPLAY=:0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// lookPath uses the given PATH, not the test process's.
func TestLookPath(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "tool")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plain"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := lookPath("tool", "relative:"+dir); err != nil || got != exe {
		t.Errorf("tool: %q %v", got, err)
	}
	for _, name := range []string{"plain", "missing"} {
		if _, err := lookPath(name, dir); err == nil {
			t.Errorf("%s: found", name)
		}
	}
}

// StartProcess fails, without starting anything, when the program is not in
// the session PATH or does not exist.
func TestStartProcessMissing(t *testing.T) {
	if _, err := StartProcess([]string{"preppy-no-such-program"}, "/", []string{"PATH=" + t.TempDir()}); err == nil {
		t.Error("no error for a program not in PATH")
	}
	if _, err := StartProcess([]string{filepath.Join(t.TempDir(), "nope")}, "/", nil); err == nil {
		t.Error("no error for a missing absolute path")
	}
}

// open-documents AC-502d: a launch with URIs calls Open (asa{sv}), not
// Activate or ActivateAction.
func TestLaunchDBusOpen(t *testing.T) {
	s, c, log := newTest(nil, nil)
	l := resolve.Launch{Method: resolve.MethodDBus, BusName: "org.gnome.Loupe", ObjectPath: "/org/gnome/Loupe",
		Action: "new-window", URIs: []string{"file:///home/u/a.txt"}}
	if w, err := s.Launch(context.Background(), l); err != nil || w != "" {
		t.Fatalf("Launch: %q %v", w, err)
	}
	want := []call{{"org.gnome.Loupe", "/org/gnome/Loupe", "org.freedesktop.Application.Open",
		[]any{[]string{"file:///home/u/a.txt"}, map[string]dbus.Variant{}}}}
	if !reflect.DeepEqual(c.calls, want) {
		t.Errorf("calls %+v", c.calls)
	}
	if got := dbus.SignatureOf(c.calls[0].args...).String(); got != "asa{sv}" {
		t.Errorf("Open signature %s", got)
	}
	if len(*log) != 0 {
		t.Errorf("a process was started: %+v", *log)
	}
}

func TestLaunchDBusOpenError(t *testing.T) {
	s, _, _ := newTest(map[string]error{open: dbus.Error{Name: "org.freedesktop.DBus.Error.NoReply", Body: []any{"timeout"}}}, nil)
	_, err := s.Launch(context.Background(), resolve.Launch{Method: resolve.MethodDBus, BusName: "x.Y", ObjectPath: "/x/Y", URIs: []string{"file:///a"}})
	if err == nil || !strings.Contains(err.Error(), "D-Bus Open failed") || !strings.Contains(err.Error(), "NoReply: timeout") {
		t.Errorf("err %v", err)
	}
}
