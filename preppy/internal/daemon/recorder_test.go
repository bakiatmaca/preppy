// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	recording "github.com/bakiatmaca/preppy/preppy/internal/record"
)

// recEnv is a Recorder over fakes: shell, /proc, /dev, monitors, Nautilus
// locations and a temporary config directory.
type recEnv struct {
	shell    *fakeShell
	cfg      string
	monWarn  string
	locCalls int
	locs     map[string][]string // nil: the default single window
	writeErr error
	writes   int
	recorder *Recorder
}

func procFS() fstest.MapFS {
	return fstest.MapFS{
		"46725/stat":    &fstest.MapFile{Data: []byte("46725 (gnome-text-edit) S 1 0 0 0 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 999 0 0\n")},
		"46725/exe":     &fstest.MapFile{Data: []byte("/usr/bin/gnome-text-editor"), Mode: os.ModeSymlink},
		"46725/cmdline": &fstest.MapFile{Data: []byte("gnome-text-editor\x00--token\x00t0k\x00")},
		"1/stat":        &fstest.MapFile{Data: []byte("1 (systemd) S 0 0 0 0 -1 0 0 0 0 0 0 0 0 0 0 0 0 0 1 0 0\n")},
	}
}

func newRecEnv(t *testing.T) *recEnv {
	e := &recEnv{shell: healthy(), cfg: t.TempDir()}
	e.recorder = NewRecorder(newChecker(e.shell), RecorderDeps{
		Proc: procFS(),
		Dev:  fstest.MapFS{},
		Monitors: func(context.Context) ([]recording.Monitor, string) {
			if e.monWarn != "" {
				return nil, e.monWarn
			}
			return []recording.Monitor{{MonitorID: recording.MonitorID{Connector: "Virtual-1"},
				Logical: &recording.Logical{Width: 1280, Height: 800, Scale: 1, Primary: true}}}, ""
		},
		Locations: func(context.Context) (map[string][]string, string) {
			e.locCalls++
			if e.locs != nil {
				return e.locs, ""
			}
			return map[string][]string{"/org/gnome/Nautilus/window/1": {"file:///home/u"}}, ""
		},
		Getenv: func(k string) string {
			if k == "XDG_STATE_HOME" {
				return e.cfg
			}
			return ""
		},
		Now: func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) },
		Write: func(path string, data []byte) error {
			e.writes++
			if e.writeErr != nil {
				return e.writeErr
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			return os.WriteFile(path, data, 0o600)
		},
	})
	return e
}

func (e *recEnv) file() string { return filepath.Join(e.cfg, "preppy", "recording.json") }

// openWindow adds a new window to what the extension returns.
func (e *recEnv) openWindow(id string, seq uint32) {
	e.shell.recs = append(e.shell.recs, record(id, seq))
}

func expectName(t *testing.T, what string, r extproto.Result, name string) {
	t.Helper()
	if r.Name() != name {
		t.Fatalf("%s: result %q (%s), want %q", what, r.Name(), r.Message(), name)
	}
}

// AC-201a: Start succeeds, keeps the Begin snapshot in memory only.
func TestRecorderStart(t *testing.T) {
	e := newRecEnv(t)
	expectName(t, "Start", e.recorder.Start(), "")
	if e.writes != 0 {
		t.Errorf("Start wrote %d files", e.writes)
	}
	if !e.recorder.Open() {
		t.Error("recording not open after Start")
	}
}

// AC-201b: a failed check opens no recording; Stop then gives NoRecording.
func TestRecorderStartFails(t *testing.T) {
	e := newRecEnv(t)
	e.shell.versionErr = callErr(errUnknownMethod, "no Preppy1")
	e.shell.info = map[string]dbus.Variant{}
	expectName(t, "Start", e.recorder.Start(), "ExtensionMissing")
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "NoRecording")
}

// AC-202: a second Start is refused without calling the shell; the open
// recording is unchanged.
func TestRecorderStartTwice(t *testing.T) {
	e := newRecEnv(t)
	e.recorder.Start()
	e.shell.take()
	e.openWindow("3312616037", 3)
	expectName(t, "second Start", e.recorder.Start(), "RecordingActive")
	if c := e.shell.take(); len(c) != 0 {
		t.Errorf("second Start called the shell: %q", c)
	}
	res, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "")
	if res.Windows != 1 {
		t.Errorf("windows = %d, want 1 (begin set of the first Start)", res.Windows)
	}
}

// AC-203: Stop without Start writes nothing.
func TestRecorderStopWithoutStart(t *testing.T) {
	e := newRecEnv(t)
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "NoRecording")
	if e.writes != 0 || e.shell.take() != nil {
		t.Error("Stop without Start wrote or called the shell")
	}
}

// Success, AC-204c, AC-213a: one GetWindows call at End, the file holds the
// new window with its process context, masked; the recording closes.
func TestRecorderStop(t *testing.T) {
	e := newRecEnv(t)
	e.recorder.Start()
	e.shell.take()
	e.openWindow("3312616037", 3)
	res, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "")
	if c := e.shell.take(); strings.Join(c, ",") != "Version,GetWindows" {
		t.Errorf("End calls = %q, want Version,GetWindows", c)
	}
	if res.Path != e.file() || res.Windows != 1 || len(res.Warnings) != 0 {
		t.Errorf("result = %+v", res)
	}
	b, err := os.ReadFile(e.file())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		SchemaVersion int `json:"schema_version"`
		Windows       []struct {
			StableSequence uint32 `json:"stable_sequence"`
			Process        *struct {
				Exe  *string  `json:"exe"`
				Argv []string `json:"argv"`
			} `json:"process"`
		} `json:"windows"`
		Monitors []struct {
			Connector string
			Logical   *struct{ Width, Height int32 }
		} `json:"monitors"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != 4 || len(doc.Windows) != 1 || doc.Windows[0].StableSequence != 3 || len(doc.Monitors) != 1 ||
		doc.Monitors[0].Logical == nil || doc.Monitors[0].Logical.Width != 1280 {
		t.Fatalf("file = %s", b)
	}
	p := doc.Windows[0].Process
	// A host window: no container, and no wm_class (F-12, toolbox-apps FR-702).
	if !strings.Contains(string(b), `"wm_class": null`) || !strings.Contains(string(b), `"container": null`) {
		t.Errorf("wm_class or container written for a host window: %s", b)
	}
	// Schema 3: no exe (P-02), and no clear monitor serial (F-07).
	if strings.Contains(string(b), `"serial": "0x`) {
		t.Errorf("clear monitor serial in file: %s", b)
	}
	if p == nil || p.Exe != nil || strings.Join(p.Argv, " ") != "gnome-text-editor --token ***" {
		t.Errorf("process = %+v", p)
	}
	if strings.Contains(string(b), "t0k") {
		t.Error("secret written to disk")
	}
	if e.recorder.Open() {
		t.Error("recording still open after Stop")
	}
	if e.locCalls != 0 {
		t.Error("Nautilus locations read without a Nautilus window")
	}
}

// AC-206: another shell at End: no file, recording closed.
func TestRecorderShellRestarted(t *testing.T) {
	e := newRecEnv(t)
	e.recorder.Start()
	e.openWindow("3312616037", 3)
	e.shell.shell = extproto.ShellID{PID: 1, StartTime: 2}
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "ShellRestarted")
	if e.writes != 0 {
		t.Error("file written")
	}
	_, r = e.recorder.Stop("default")
	expectName(t, "second Stop", r, "NoRecording")
}

// AC-214a: no new window: NothingRecorded, the previous file stays, closed.
func TestRecorderNothingRecorded(t *testing.T) {
	e := newRecEnv(t)
	os.MkdirAll(filepath.Dir(e.file()), 0o700)
	os.WriteFile(e.file(), []byte("previous\n"), 0o600)
	e.recorder.Start()
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "NothingRecorded")
	if b, _ := os.ReadFile(e.file()); string(b) != "previous\n" || e.writes != 0 {
		t.Errorf("previous file changed: %q (writes %d)", b, e.writes)
	}
	_, r = e.recorder.Stop("default")
	expectName(t, "second Stop", r, "NoRecording")
}

// AC-213e: the write fails: RecordWriteFailed with the OS error, closed.
func TestRecorderWriteFails(t *testing.T) {
	e := newRecEnv(t)
	e.writeErr = &os.PathError{Op: "open", Path: "/x", Err: syscall.EROFS}
	e.recorder.Start()
	e.openWindow("3312616037", 3)
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "RecordWriteFailed")
	if !strings.Contains(r.Message(), "read-only file system") {
		t.Errorf("message %q does not name the OS error", r.Message())
	}
	_, r = e.recorder.Stop("default")
	expectName(t, "second Stop", r, "NoRecording")
}

// AC-208: monitors unreadable: written anyway, with the warning.
func TestRecorderMonitorWarning(t *testing.T) {
	e := newRecEnv(t)
	e.monWarn = "Could not read monitor information: test"
	e.recorder.Start()
	e.openWindow("3312616037", 3)
	res, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "")
	if len(res.Warnings) != 1 || res.Warnings[0] != e.monWarn {
		t.Errorf("warnings = %q", res.Warnings)
	}
	if b, _ := os.ReadFile(e.file()); !strings.Contains(string(b), `"monitors": null`) {
		t.Error("monitors not null")
	}
}

// A temporary failure of the End check (e.g. ExtensionBusy, whose message
// says "wait and retry") keeps the recording open, so a retry can finish it.
func TestRecorderEndBusyKeepsOpen(t *testing.T) {
	e := newRecEnv(t)
	e.recorder.Start()
	e.openWindow("3312616037", 3)
	e.shell.versionErr = callErr(errUnknownMethod, "no Preppy1")
	e.shell.info = state(8)
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "ExtensionBusy")
	if !e.recorder.Open() {
		t.Fatal("recording closed after a temporary failure")
	}
	e.shell.versionErr, e.shell.info = nil, nil
	res, r := e.recorder.Stop("default")
	expectName(t, "retry", r, "")
	if res.Windows != 1 {
		t.Errorf("windows = %d", res.Windows)
	}
}

// FR-218: the Nautilus property is read only when a Nautilus window is
// recorded, and its locations land in the file.
func TestRecorderNautilus(t *testing.T) {
	e := newRecEnv(t)
	e.recorder.Start()
	w := record("3312616037", 3)
	w["app_id"] = dbus.MakeVariant("org.gnome.Nautilus.desktop")
	w["gtk_application_id"] = dbus.MakeVariant("org.gnome.Nautilus")
	e.shell.recs = append(e.shell.recs, w)
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "")
	if e.locCalls != 1 {
		t.Errorf("locations read %d times", e.locCalls)
	}
	if b, _ := os.ReadFile(e.file()); !strings.Contains(string(b), `"file:///home/u"`) {
		t.Error("location not in file")
	}
}

// nautilusRec is a Nautilus window record; path "" leaves out
// gtk_window_object_path (extension before 1.2).
func nautilusRec(id string, seq uint32, path string) map[string]dbus.Variant {
	w := record(id, seq)
	w["app_id"] = dbus.MakeVariant("org.gnome.Nautilus.desktop")
	w["gtk_application_id"] = dbus.MakeVariant("org.gnome.Nautilus")
	if path != "" {
		w["gtk_window_object_path"] = dbus.MakeVariant(path)
	}
	return w
}

// AC-218c at Stop: extension 1.2, two Nautilus windows: each gets its own
// folders (tabs in order), no warning.
func TestRecorderNautilusByPath(t *testing.T) {
	e := newRecEnv(t)
	e.shell.version = 2
	for _, r := range e.shell.recs {
		r["gtk_window_object_path"] = dbus.MakeVariant("")
	}
	e.recorder.Start()
	e.shell.recs = append(e.shell.recs,
		nautilusRec("3312616037", 3, "/org/gnome/Nautilus/window/2"),
		nautilusRec("3312616038", 4, "/org/gnome/Nautilus/window/1"))
	e.locs = map[string][]string{
		"/org/gnome/Nautilus/window/1": {"file:///home/u/b"},
		"/org/gnome/Nautilus/window/2": {"file:///home/u/a", "file:///home/u/c"},
	}
	res, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "")
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %q", res.Warnings)
	}
	b, _ := os.ReadFile(e.file())
	var doc struct {
		Windows []struct {
			StableSequence uint32   `json:"stable_sequence"`
			Locations      []string `json:"locations"`
		} `json:"windows"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	got := map[uint32][]string{}
	for _, w := range doc.Windows {
		got[w.StableSequence] = w.Locations
	}
	want := map[uint32][]string{3: {"file:///home/u/a", "file:///home/u/c"}, 4: {"file:///home/u/b"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("locations = %v, want %v", got, want)
	}
	if strings.Contains(string(b), "gtk_window_object_path") || strings.Contains(string(b), "/org/gnome/Nautilus/window") {
		t.Error("object path written to the recording")
	}
}

// AC-218d at Stop: extension 1.1, two Nautilus windows: no locations, one
// warning naming 2 windows, success.
func TestRecorderNautilusOldExtensionWarns(t *testing.T) {
	e := newRecEnv(t)
	e.shell.version = 1
	e.recorder.Start()
	e.shell.recs = append(e.shell.recs, nautilusRec("3312616037", 3, ""), nautilusRec("3312616038", 4, ""))
	e.locs = map[string][]string{"/org/gnome/Nautilus/window/1": {"file:///a"}, "/org/gnome/Nautilus/window/2": {"file:///b"}}
	res, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "")
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "Files: 2 windows could not be matched") {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

// AC-214: a new daemon (new Recorder) has no open recording.
func TestRecorderRestart(t *testing.T) {
	e := newRecEnv(t)
	e.recorder.Start()
	e2 := newRecEnv(t)
	_, r := e2.recorder.Stop("default")
	expectName(t, "Stop on new daemon", r, "NoRecording")
}

// Path cannot be determined: RecordWriteFailed, closed.
func TestRecorderNoPath(t *testing.T) {
	e := newRecEnv(t)
	e.cfg = ""
	e.recorder.Start()
	e.openWindow("3312616037", 3)
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "RecordWriteFailed")
	if e.writes != 0 {
		t.Error("written without a path")
	}
}

// Security audit P-04: a new recording removes the one at the old config
// place.
func TestRecorderStopRemovesLegacy(t *testing.T) {
	e := newRecEnv(t)
	legacyDir := t.TempDir()
	getenv := e.recorder.deps.Getenv
	e.recorder.deps.Getenv = func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return legacyDir
		}
		return getenv(k)
	}
	legacy := filepath.Join(legacyDir, "preppy", "recording.json")
	os.MkdirAll(filepath.Dir(legacy), 0o700)
	os.WriteFile(legacy, []byte("{}"), 0o600)
	e.recorder.Start()
	e.openWindow("3312616037", 3)
	if _, r := e.recorder.Stop("default"); r.Name() != "" {
		t.Fatalf("Stop: %s", r.Name())
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("legacy file still there: %v", err)
	}
	if _, err := os.Stat(e.file()); err != nil {
		t.Errorf("new file: %v", err)
	}
}

// specs/profiles AC-601, AC-603, AC-603d: an invalid name changes nothing; a
// named profile gets its own file, and the default profile and an old default
// recording stay.
func TestRecorderStopProfile(t *testing.T) {
	e := newRecEnv(t)
	legacyDir := t.TempDir()
	getenv := e.recorder.deps.Getenv
	e.recorder.deps.Getenv = func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return legacyDir
		}
		return getenv(k)
	}
	legacy := filepath.Join(legacyDir, "preppy", "recording.json")
	for _, p := range []string{legacy, e.file()} {
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte("old"), 0o600)
	}
	e.recorder.Start()
	e.openWindow("3312616037", 3)
	for _, name := range []string{"Coding Work", "../x", ""} {
		_, r := e.recorder.Stop(name)
		expectName(t, "Stop "+name, r, "ProfileInvalid")
	}
	if !e.recorder.Open() || e.writes != 0 {
		t.Fatalf("after invalid names: open %v, %d writes", e.recorder.Open(), e.writes)
	}
	res, r := e.recorder.Stop("coding-work")
	expectName(t, "Stop", r, "")
	if want := filepath.Join(e.cfg, "preppy", "profiles", "coding-work.json"); res.Path != want {
		t.Errorf("path %q, want %q", res.Path, want)
	}
	for _, p := range []string{legacy, e.file()} {
		if b, err := os.ReadFile(p); err != nil || string(b) != "old" {
			t.Errorf("%s changed: %q %v", p, b, err)
		}
	}
}

// AC-701 (unit, toolbox-apps FR-701, FR-702): a window whose process runs in
// a toolbox container is written with the container and its wm_class.
func TestRecorderStopContainer(t *testing.T) {
	e := newRecEnv(t)
	proc := procFS()
	proc["46725/root/run/.containerenv"] = &fstest.MapFile{Data: []byte("engine=\"podman-6.2.1\"\nname=\"dev-vscode\"\n")}
	e.recorder.deps.Proc = proc
	e.recorder.Start()
	e.openWindow("3312616037", 3)
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop", r, "")
	b, err := os.ReadFile(e.file())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Windows []struct {
			Container *string `json:"container"`
			WMClass   *string `json:"wm_class"`
		} `json:"windows"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Windows) != 1 || doc.Windows[0].Container == nil || *doc.Windows[0].Container != "dev-vscode" ||
		doc.Windows[0].WMClass == nil || *doc.Windows[0].WMClass != "org.gnome.TextEditor" {
		t.Errorf("file = %s", b)
	}
}

// AC-220 (daemon part): Cancel closes the open recording without calling the
// shell and without writing; Stop then gives NoRecording and Start opens a
// new recording. Without an open recording Cancel gives NoRecording.
func TestRecorderCancel(t *testing.T) {
	e := newRecEnv(t)
	expectName(t, "Cancel without a recording", e.recorder.Cancel(), "NoRecording")
	e.recorder.Start()
	e.shell.take()
	e.openWindow("3312616037", 3)
	expectName(t, "Cancel", e.recorder.Cancel(), "")
	if c := e.shell.take(); len(c) != 0 || e.writes != 0 {
		t.Errorf("Cancel called the shell %q or wrote %d files", c, e.writes)
	}
	if e.recorder.Open() {
		t.Error("recording still open after Cancel")
	}
	_, r := e.recorder.Stop("default")
	expectName(t, "Stop after Cancel", r, "NoRecording")
	expectName(t, "Start after Cancel", e.recorder.Start(), "")
}
