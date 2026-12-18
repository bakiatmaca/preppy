// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	recording "github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
	"github.com/bakiatmaca/preppy/preppy/internal/restore"
)

// ---- fake clock ----

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time        { return c.t }
func (c *fakeClock) Sleep(d time.Duration) { c.t = c.t.Add(d) }

// ---- fake extension: a small window world ----

type fwin struct {
	id         string
	seq        uint32
	appID      string
	typ        string
	rect       extproto.Rect
	mon        string
	ws         int32
	max        bool
	full, min  bool
	above      bool
	appearAt   time.Time
	stuck      bool // placement is ignored (position does not hold)
	notApplied []string
	pid        uint32
	wmClass    string
}

type world struct {
	clock   *fakeClock
	version uint32
	verErr  *extproto.CallError
	info    map[string]dbus.Variant
	shell   extproto.ShellID
	origins map[string][2]int32
	wins    []*fwin
	nextSeq uint32
	nextID  int
	// placeErr answers PlaceWindow for a window id.
	placeErr map[string]*extproto.CallError
	log      []string
	// stuckApps: windows of these AppIDs ignore placement.
	stuckApps map[string]bool
	// placed is the last placement (without activate) per window id.
	placed map[string]map[string]dbus.Variant
}

func newWorld(clock *fakeClock) *world {
	return &world{
		clock: clock, version: 1, shell: shellA, nextSeq: 100,
		origins:   map[string][2]int32{"Virtual-1": {0, 0}, "Virtual-2": {1280, 0}},
		placeErr:  map[string]*extproto.CallError{},
		stuckApps: map[string]bool{},
		placed:    map[string]map[string]dbus.Variant{},
	}
}

func (w *world) Version(context.Context) (uint32, *extproto.CallError) { return w.version, w.verErr }

func (w *world) FillExtInfo(_ context.Context, in *extproto.Input) { in.ExtInfo = w.info }

func (w *world) GetWindows(context.Context) (extproto.ShellID, []map[string]dbus.Variant, *extproto.CallError) {
	var recs []map[string]dbus.Variant
	for _, f := range w.wins {
		if w.clock.t.Before(f.appearAt) {
			continue
		}
		var mf uint32
		if f.max {
			mf = 3
		}
		typ := f.typ
		if typ == "" {
			typ = "NORMAL"
		}
		recs = append(recs, map[string]dbus.Variant{
			"id": dbus.MakeVariant(f.id), "stable_sequence": dbus.MakeVariant(f.seq),
			"pid": dbus.MakeVariant(f.pid), "app_id": dbus.MakeVariant(f.appID),
			"gtk_application_id": dbus.MakeVariant(""), "sandboxed_app_id": dbus.MakeVariant(""),
			"wm_class": dbus.MakeVariant(f.wmClass), "window_type": dbus.MakeVariant(typ),
			"transient_for": dbus.MakeVariant(""), "client_type": dbus.MakeVariant("WAYLAND"),
			"frame_rect": dbus.MakeVariantWithSignature([]any{f.rect.X, f.rect.Y, f.rect.W, f.rect.H}, dbus.ParseSignatureMust("(iiii)")),
			"monitor":    dbus.MakeVariantWithSignature([]any{f.mon, "", "", ""}, dbus.ParseSignatureMust("(ssss)")),
			"workspace":  dbus.MakeVariant(f.ws), "on_all_workspaces": dbus.MakeVariant(false),
			"maximize_flags": dbus.MakeVariant(mf), "fullscreen": dbus.MakeVariant(f.full),
			"minimized": dbus.MakeVariant(f.min), "above": dbus.MakeVariant(f.above),
			"stacking_index": dbus.MakeVariant(uint32(0)), "has_focus": dbus.MakeVariant(false),
		})
	}
	return w.shell, recs, nil
}

func (w *world) PlaceWindow(_ context.Context, shell extproto.ShellID, id string, p map[string]dbus.Variant) ([]string, *extproto.CallError) {
	if _, ok := p["activate"]; ok {
		w.log = append(w.log, "activate "+id)
	} else {
		w.log = append(w.log, "place "+id)
		w.placed[id] = p
	}
	if e := w.placeErr[id]; e != nil {
		return nil, e
	}
	if shell != w.shell {
		return nil, &extproto.CallError{Name: extproto.PlaceErrorPrefix + "ShellChanged"}
	}
	var f *fwin
	for _, c := range w.wins {
		if c.id == id {
			f = c
		}
	}
	if f == nil {
		return nil, &extproto.CallError{Name: extproto.PlaceErrorPrefix + "WindowNotFound"}
	}
	if f.stuck {
		return f.notApplied, nil
	}
	if v, ok := p["monitor"]; ok {
		f.mon = v.Value().(string)
	}
	if v, ok := p["rect"]; ok {
		r := v.Value().(rectArg)
		o := w.origins[f.mon]
		f.rect.X, f.rect.Y = o[0]+r.X, o[1]+r.Y
		if r.W > 0 && r.H > 0 {
			f.rect.W, f.rect.H = r.W, r.H
		}
	}
	if v, ok := p["workspace"]; ok {
		f.ws = v.Value().(int32)
	}
	for k, dst := range map[string]*bool{"maximized": &f.max, "fullscreen": &f.full, "minimized": &f.min, "above": &f.above} {
		if v, ok := p[k]; ok {
			*dst = v.Value().(bool)
		}
	}
	return f.notApplied, nil
}

// add puts a window in the world now (an already open one).
func (w *world) add(appID string) *fwin {
	w.nextID++
	w.nextSeq++
	f := &fwin{id: fmt.Sprintf("w%d", w.nextID), seq: w.nextSeq, appID: appID, mon: "Virtual-1",
		rect: extproto.Rect{X: 5, Y: 5, W: 300, H: 200}, appearAt: w.clock.t}
	w.wins = append(w.wins, f)
	return f
}

// ---- fake launcher ----

type appBehaviour struct {
	err    error
	none   bool          // no window ever
	delay  time.Duration // window appears after this
	extra  string        // also opens a dialog with this AppID
	launch int
}

type fakeLauncher struct {
	mu       sync.Mutex
	w        *world
	apps     map[string]*appBehaviour
	launched []string
	at       []time.Time
}

func (l *fakeLauncher) Launch(_ context.Context, ln resolve.Launch) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.launched = append(l.launched, ln.DesktopID)
	l.at = append(l.at, l.w.clock.t)
	b := l.apps[ln.DesktopID]
	if b == nil {
		b = &appBehaviour{delay: 500 * time.Millisecond}
	}
	b.launch++
	if b.err != nil {
		return "", b.err
	}
	if b.none {
		return "", nil
	}
	f := l.w.add(ln.DesktopID)
	f.appearAt = l.w.clock.t.Add(b.delay)
	f.stuck = l.w.stuckApps[ln.DesktopID]
	return "", nil
}

// ---- environment ----

type restEnv struct {
	clock    *fakeClock
	world    *world
	launcher *fakeLauncher
	cfg      string
	r        *Restorer
}

var nowMonitors = []recording.Monitor{
	{MonitorID: recording.MonitorID{Connector: "Virtual-1"}, Logical: &recording.Logical{X: 0, Y: 0, Width: 1280, Height: 800, Scale: 1, Primary: true}},
	{MonitorID: recording.MonitorID{Connector: "Virtual-2"}, Logical: &recording.Logical{X: 1280, Y: 0, Width: 1280, Height: 800, Scale: 1}},
}

func newRestEnv(t *testing.T) *restEnv {
	clock := &fakeClock{t: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)}
	w := newWorld(clock)
	e := &restEnv{clock: clock, world: w, launcher: &fakeLauncher{w: w, apps: map[string]*appBehaviour{}}, cfg: t.TempDir()}
	n := 0
	e.r = NewRestorer(New(w, selfExe), w, RestorerDeps{
		Getenv: func(k string) string {
			if k == "XDG_STATE_HOME" {
				return e.cfg
			}
			return ""
		},
		Resolve: func(ws []recording.Window) []resolve.Launch {
			out := make([]resolve.Launch, len(ws))
			for i, rw := range ws {
				if *rw.AppID == "missing.desktop" {
					out[i] = resolve.Launch{DesktopID: *rw.AppID, Reason: "no .desktop file: missing.desktop"}
					continue
				}
				out[i] = resolve.Launch{Method: resolve.MethodExec, DesktopID: *rw.AppID, Argv: []string{"x"}, Command: "x"}
			}
			return out
		},
		Monitors: func(context.Context) ([]recording.Monitor, string) { return nowMonitors, "" },
		Launcher: e.launcher,
		Now:      clock.Now,
		Sleep:    clock.Sleep,
		NewID:    func() string { n++; return fmt.Sprintf("plan-%d", n) },
	})
	return e
}

// rw is a recorded window on Virtual-1 or Virtual-2 at a position relative
// to it.
func rw(order int, app, mon string, x, y int32, stack uint32) recording.Window {
	var ox int32
	if mon == "Virtual-2" {
		ox = 1280
	}
	return recording.Window{
		Order: order, StableSequence: uint32(order), StackingIndex: stack, AppID: &app,
		FrameRect: recording.Rect{X: ox + x, Y: y, Width: 800, Height: 600},
		Monitor:   &recording.MonitorID{Connector: mon}, Workspace: new(int32),
	}
}

func (e *restEnv) write(t *testing.T, ws ...recording.Window) {
	t.Helper()
	e.writeProfile(t, "recording.json", ws...)
}

// writeProfile writes a recording to file in the state directory.
func (e *restEnv) writeProfile(t *testing.T, file string, ws ...recording.Window) {
	t.Helper()
	p := filepath.Join(e.cfg, "preppy", file)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	data := recording.Encode(recording.Recording{Windows: ws, Monitors: nowMonitors}, e.clock.t)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (e *restEnv) planAndRun(t *testing.T) ([]restore.Result, []string) {
	t.Helper()
	id, _, _, res := e.r.Plan("default", 0)
	if res.Name() != "" {
		t.Fatalf("Plan: %s %s", res.Name(), res.Detail())
	}
	out, warns, res := e.r.Run(id)
	if res.Name() != "" {
		t.Fatalf("Run: %s %s", res.Name(), res.Detail())
	}
	return out, warns
}

func statuses(rs []restore.Result) []string {
	var s []string
	for _, r := range rs {
		s = append(s, string(r.Status))
	}
	return s
}

func (w *world) byApp(app string) []*fwin {
	var out []*fwin
	for _, f := range w.wins {
		if f.appID == app {
			out = append(out, f)
		}
	}
	return out
}

// ---- tests ----

// AC-305, AC-306, AC-306b, AC-306c, AC-311: launched in order, each new
// window placed on its monitor at the relative position; activation by
// stacking order with the focused window last.
func TestRestoreHappyPath(t *testing.T) {
	e := newRestEnv(t)
	// a is focused but lowest in the recorded stacking order: the focused
	// window is activated last whatever its stacking_index.
	a := rw(1, "org.gnome.TextEditor.desktop", "Virtual-2", 50, 60, 0)
	a.HasFocus = true
	b := rw(2, "org.gnome.TextEditor.desktop", "Virtual-1", 10, 20, 2)
	c := rw(3, "org.gnome.Calculator.desktop", "Virtual-1", 100, 100, 1)
	e.write(t, a, b, c)
	rs, warns := e.planAndRun(t)
	if got, want := statuses(rs), []string{"placed", "placed", "placed"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("statuses %v, want %v (%+v) warnings %q", got, want, rs, warns)
	}
	if got, want := e.launcher.launched, []string{"org.gnome.TextEditor.desktop", "org.gnome.TextEditor.desktop", "org.gnome.Calculator.desktop"}; !reflect.DeepEqual(got, want) {
		t.Errorf("launch order %v", got)
	}
	eds := e.world.byApp("org.gnome.TextEditor.desktop")
	if eds[0].mon != "Virtual-2" || eds[0].rect != (extproto.Rect{X: 1330, Y: 60, W: 800, H: 600}) {
		t.Errorf("first editor window (AC-306b, AC-311): %s %+v", eds[0].mon, eds[0].rect)
	}
	if eds[1].mon != "Virtual-1" || eds[1].rect != (extproto.Rect{X: 10, Y: 20, W: 800, H: 600}) {
		t.Errorf("second editor window: %s %+v", eds[1].mon, eds[1].rect)
	}
	calc := e.world.byApp("org.gnome.Calculator.desktop")[0]
	var acts []string
	for _, l := range e.world.log {
		if strings.HasPrefix(l, "activate ") {
			acts = append(acts, strings.TrimPrefix(l, "activate "))
		}
	}
	if want := []string{calc.id, eds[1].id, eds[0].id}; !reflect.DeepEqual(acts, want) {
		t.Errorf("activation %v, want %v (stacking order, focused last)", acts, want)
	}
	// Plans run once.
	if _, _, res := e.r.Run("plan-1"); res.Name() != "PlanStale" {
		t.Errorf("second Run: %q", res.Name())
	}
}

// AC-301 and friends: Plan errors, nothing launched.
func TestRestorePlanErrors(t *testing.T) {
	e := newRestEnv(t)
	if _, _, _, res := e.r.Plan("default", 0); res.Name() != "RecordingMissing" || res.ExitCode() != 17 {
		t.Errorf("missing: %s %d", res.Name(), res.ExitCode())
	}
	p := filepath.Join(e.cfg, "preppy", "recording.json")
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, []byte(`{"schema_version": 9}`), 0o600)
	if _, _, _, res := e.r.Plan("default", 0); res.Name() != "RecordingInvalid" || !strings.Contains(res.Detail(), "schema_version 9") {
		t.Errorf("invalid: %s %q", res.Name(), res.Detail())
	}
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	e.world.verErr = &extproto.CallError{Name: "org.freedesktop.DBus.Error.ServiceUnknown"}
	if _, _, _, res := e.r.Plan("default", 0); res.Name() != "ShellNotRunning" {
		t.Errorf("no shell: %s", res.Name())
	}
	if len(e.launcher.launched) != 0 {
		t.Errorf("launched %v", e.launcher.launched)
	}
}

// AC-308b: a second Plan or Run while one runs is RestoreActive.
func TestRestoreActive(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	id, _, _, _ := e.r.Plan("default", 0)
	e.r.active = true
	if _, _, _, res := e.r.Plan("default", 0); res.Name() != "RestoreActive" || res.ExitCode() != 20 {
		t.Errorf("Plan: %s", res.Name())
	}
	if _, _, res := e.r.Run(id); res.Name() != "RestoreActive" {
		t.Errorf("Run: %s", res.Name())
	}
	e.r.active = false
	if _, _, res := e.r.Run(id); res.Name() != "" {
		t.Errorf("Run after: %s %s", res.Name(), res.Detail())
	}
}

// AC-304c and FR-304: unknown id, an old plan, a changed file → PlanStale,
// nothing launched.
func TestRestorePlanStale(t *testing.T) {
	cases := []struct {
		name   string
		change func(e *restEnv, t *testing.T) string // returns the id to run
		detail string
	}{
		{"unknown id", func(e *restEnv, t *testing.T) string { return "nope" }, "unknown plan"},
		{"expired", func(e *restEnv, t *testing.T) string { e.clock.Sleep(PlanTTL + time.Second); return "plan-1" }, "older than 10 minutes"},
		{"file changed", func(e *restEnv, t *testing.T) string {
			e.write(t, rw(1, "b.desktop", "Virtual-1", 0, 0, 0))
			return "plan-1"
		}, "changed"},
		{"file removed", func(e *restEnv, t *testing.T) string {
			os.Remove(filepath.Join(e.cfg, "preppy", "recording.json"))
			return "plan-1"
		}, "changed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newRestEnv(t)
			e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
			if _, _, _, res := e.r.Plan("default", 0); res.Name() != "" {
				t.Fatal(res.Name())
			}
			_, _, res := e.r.Run(c.change(e, t))
			if res.Name() != "PlanStale" || res.ExitCode() != 19 || !strings.Contains(res.Detail(), c.detail) {
				t.Errorf("got %s %q", res.Name(), res.Detail())
			}
			if len(e.launcher.launched) != 0 {
				t.Errorf("launched %v", e.launcher.launched)
			}
		})
	}
}

// A plan just under 10 minutes old still runs.
func TestRestorePlanNotYetStale(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	id, _, _, _ := e.r.Plan("default", 0)
	e.clock.Sleep(PlanTTL)
	if _, _, res := e.r.Run(id); res.Name() != "" {
		t.Errorf("Run: %s %s", res.Name(), res.Detail())
	}
}

// AC-305b: no window in 20 s → not_opened; the next app starts then.
func TestRestoreNotOpened(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "slow.desktop", "Virtual-1", 0, 0, 0), rw(2, "b.desktop", "Virtual-1", 0, 0, 1))
	e.launcher.apps["slow.desktop"] = &appBehaviour{none: true}
	start := e.clock.t
	rs, _ := e.planAndRun(t)
	if got := statuses(rs); !reflect.DeepEqual(got, []string{"not_opened", "placed"}) {
		t.Fatalf("statuses %v", got)
	}
	if d := e.launcher.at[1].Sub(start); d < MatchTimeout || d > MatchTimeout+time.Second {
		t.Errorf("second launch after %v, want ≈ %v", d, MatchTimeout)
	}
	if !strings.Contains(rs[0].Detail, "20 s") {
		t.Errorf("detail %q", rs[0].Detail)
	}
}

// FR-311: a dialog or another app's window is not the launched window.
func TestRestoreMatchIgnoresOthers(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	e.launcher.apps["a.desktop"] = &appBehaviour{delay: 3 * time.Second}
	d := e.world.add("a.desktop")
	d.typ, d.appearAt = "DIALOG", e.clock.t.Add(time.Second)
	o := e.world.add("other.desktop")
	o.appearAt = e.clock.t.Add(time.Second)
	rs, _ := e.planAndRun(t)
	win := e.world.byApp("a.desktop")[1]
	if rs[0].Status != "placed" || !slices.Contains(e.world.log, "place "+win.id) {
		t.Errorf("result %+v, log %v (want place %s)", rs[0], e.world.log, win.id)
	}
}

// AC-307: a failed launch does not stop the others; exit code 0.
func TestRestoreLaunchFailed(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0), rw(2, "broken.desktop", "Virtual-1", 0, 0, 1), rw(3, "c.desktop", "Virtual-1", 0, 0, 2))
	e.launcher.apps["broken.desktop"] = &appBehaviour{err: errors.New("launch failed: no such file")}
	rs, _ := e.planAndRun(t)
	if got := statuses(rs); !reflect.DeepEqual(got, []string{"placed", "launch_failed", "placed"}) {
		t.Fatalf("statuses %v", got)
	}
	if rs[1].Detail != "launch failed: no such file" {
		t.Errorf("detail %q", rs[1].Detail)
	}
}

// Skipped (FR-302) and already open (FR-310) are not launched; the open
// window is not touched.
func TestRestoreSkipAndAlreadyOpen(t *testing.T) {
	e := newRestEnv(t)
	open := e.world.add("org.gnome.Nautilus.desktop")
	before := *open
	e.write(t, rw(1, "org.gnome.Nautilus.desktop", "Virtual-2", 0, 0, 0), rw(2, "missing.desktop", "Virtual-1", 0, 0, 1), rw(3, "c.desktop", "Virtual-1", 0, 0, 2))
	rs, _ := e.planAndRun(t)
	if got := statuses(rs); !reflect.DeepEqual(got, []string{"already_open", "skipped", "placed"}) {
		t.Fatalf("statuses %v", got)
	}
	if rs[1].Detail != "no .desktop file: missing.desktop" {
		t.Errorf("skip detail %q", rs[1].Detail)
	}
	if !reflect.DeepEqual(e.launcher.launched, []string{"c.desktop"}) {
		t.Errorf("launched %v", e.launcher.launched)
	}
	if !reflect.DeepEqual(*open, before) {
		t.Errorf("open window changed: %+v", *open)
	}
	for _, l := range e.world.log {
		if strings.HasSuffix(l, " "+open.id) {
			t.Errorf("open window touched: %s", l)
		}
	}
}

// AC-308: the extension is off: apps open, not placed, warning names the
// result; FR-310 cannot be checked.
func TestRestoreExtensionMissing(t *testing.T) {
	e := newRestEnv(t)
	e.world.add("a.desktop") // open, but cannot be seen
	e.world.verErr = &extproto.CallError{Name: "org.freedesktop.DBus.Error.UnknownMethod"}
	e.world.info = state(2)
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0), rw(2, "b.desktop", "Virtual-1", 0, 0, 1))
	id, plan, pw, res := e.r.Plan("default", 0)
	if res.Name() != "" {
		t.Fatal(res.Name())
	}
	if plan.Entries[0].Action != restore.ActionLaunch {
		t.Errorf("FR-310 checked without the extension: %s", plan.Entries[0].Action)
	}
	if !slices.ContainsFunc(pw, func(s string) bool {
		return strings.HasPrefix(s, "Extension unavailable (ExtensionMissing: ") && strings.Contains(s, "already open")
	}) {
		t.Errorf("plan warnings %q", pw)
	}
	rs, warns, res := e.r.Run(id)
	if res.Name() != "" {
		t.Fatal(res.Name())
	}
	if got := statuses(rs); !reflect.DeepEqual(got, []string{"not_placed", "not_placed"}) {
		t.Errorf("statuses %v", got)
	}
	if len(e.launcher.launched) != 2 || len(e.world.log) != 0 {
		t.Errorf("launched %v, extension calls %v", e.launcher.launched, e.world.log)
	}
	if len(warns) == 0 || !strings.HasPrefix(warns[0], "ExtensionMissing: ") {
		t.Errorf("run warnings %q", warns)
	}
}

// FR-308: an extension without PlaceWindow (version 0): matched, not placed.
func TestRestoreOldExtension(t *testing.T) {
	e := newRestEnv(t)
	e.world.version = 0
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	_, _, pw, _ := e.r.Plan("default", 0)
	if len(pw) == 0 || !strings.HasPrefix(pw[0], "ExtensionIncompatible: extension version 0") {
		t.Errorf("plan warnings %q", pw)
	}
	e.r.last.at = e.clock.t
	rs, _, res := e.r.Run("plan-1")
	if res.Name() != "" || rs[0].Status != "not_placed" || !strings.Contains(rs[0].Detail, "no PlaceWindow") {
		t.Errorf("%s %+v", res.Name(), rs)
	}
	if len(e.world.log) != 0 {
		t.Errorf("PlaceWindow called: %v", e.world.log)
	}
}

// ShellChanged: the rest is not launched; RestoreRun fails with
// ShellRestarted.
func TestRestoreShellChanged(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0), rw(2, "b.desktop", "Virtual-1", 0, 0, 1))
	id, _, _, _ := e.r.Plan("default", 0)
	e.world.placeErr["w1"] = &extproto.CallError{Name: extproto.PlaceErrorPrefix + "ShellChanged"}
	_, _, res := e.r.Run(id)
	if res.Name() != "ShellRestarted" || res.ExitCode() != 5 {
		t.Errorf("got %s", res.Name())
	}
	if !reflect.DeepEqual(e.launcher.launched, []string{"a.desktop"}) {
		t.Errorf("launched %v", e.launcher.launched)
	}
}

// A new shell between the launches (GetWindows shell id changes) stops too.
func TestRestoreShellIDChanges(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	id, _, _, _ := e.r.Plan("default", 0)
	e.launcher.apps["a.desktop"] = &appBehaviour{delay: time.Second}
	e.r.deps.Launcher = launcherFunc(func(ctx context.Context, l resolve.Launch) (string, error) {
		e.world.shell = extproto.ShellID{PID: 1, StartTime: 2}
		return e.launcher.Launch(ctx, l)
	})
	if _, _, res := e.r.Run(id); res.Name() != "ShellRestarted" {
		t.Errorf("got %q", res.Name())
	}
}

type launcherFunc func(context.Context, resolve.Launch) (string, error)

func (f launcherFunc) Launch(ctx context.Context, l resolve.Launch) (string, error) { return f(ctx, l) }

// FR-306: a placement that does not hold, or keys not applied → partial
// with the fields; WindowNotFound → not_placed; the rest goes on.
func TestRestorePartialAndNotPlaced(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "stuck.desktop", "Virtual-2", 50, 60, 0), rw(2, "gone.desktop", "Virtual-1", 0, 0, 1), rw(3, "c.desktop", "Virtual-1", 0, 0, 2))
	e.world.stuckApps["stuck.desktop"] = true
	id, _, _, _ := e.r.Plan("default", 0)
	e.world.placeErr["w2"] = &extproto.CallError{Name: extproto.PlaceErrorPrefix + "WindowNotFound"}
	rs, _, res := e.r.Run(id)
	if res.Name() != "" {
		t.Fatal(res.Name())
	}
	if got := statuses(rs); !reflect.DeepEqual(got, []string{"partial", "not_placed", "placed"}) {
		t.Fatalf("statuses %v", got)
	}
	for _, want := range []string{`monitor "Virtual-1" (wanted "Virtual-2")`, "position 5,5 300×200 (wanted 1330,60 800×600)"} {
		if !strings.Contains(rs[0].Detail, want) {
			t.Errorf("partial detail %q lacks %q", rs[0].Detail, want)
		}
	}
	if rs[1].Detail != "window closed" {
		t.Errorf("not_placed detail %q", rs[1].Detail)
	}
}

func TestRestoreNotApplied(t *testing.T) {
	e := newRestEnv(t)
	w := rw(1, "a.desktop", "Virtual-1", 0, 0, 0)
	w.MaximizeFlags = 3
	e.write(t, w)
	id, _, _, _ := e.r.Plan("default", 0)
	e.r.deps.Launcher = launcherFunc(func(ctx context.Context, l resolve.Launch) (string, error) {
		s, err := e.launcher.Launch(ctx, l)
		f := e.world.wins[len(e.world.wins)-1]
		f.stuck, f.notApplied = true, []string{"maximized"}
		return s, err
	})
	rs, _, _ := e.r.Run(id)
	if rs[0].Status != "partial" || !strings.Contains(rs[0].Detail, "not applied: maximized") || !strings.Contains(rs[0].Detail, "maximized false (wanted true)") {
		t.Errorf("%+v", rs[0])
	}
}

// FR-306: the placement sent: monitor, relative rect, workspace, state.
func TestRestorePlacementArgs(t *testing.T) {
	e := restore.Entry{Monitor: "HDMI-1", Rect: recording.Rect{X: 50, Y: 60, Width: 800, Height: 600},
		Workspace: 2, State: []string{restore.StateMinimized, restore.StateAbove}}
	p := placement(e)
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if want := []string{"above", "fullscreen", "maximized", "minimized", "monitor", "on_all_workspaces", "rect", "workspace"}; !reflect.DeepEqual(keys, want) {
		t.Errorf("keys %v", keys)
	}
	if p["rect"].Signature().String() != "(iiii)" || p["rect"].Value() != (rectArg{50, 60, 800, 600}) {
		t.Errorf("rect %v", p["rect"])
	}
	if p["workspace"].Value() != int32(2) || p["minimized"].Value() != true || p["maximized"].Value() != false {
		t.Errorf("placement %v", p)
	}
	q := placement(restore.Entry{Workspace: -1, State: []string{}})
	for _, k := range []string{"monitor", "rect", "workspace"} {
		if _, ok := q[k]; ok {
			t.Errorf("%s sent without a value", k)
		}
	}
	// WorkspaceByMonitor: neither workspace key.
	b := placement(restore.Entry{Monitor: "HDMI-1", Workspace: -1, WorkspaceByMonitor: true, State: []string{}})
	for _, k := range []string{"workspace", "on_all_workspaces"} {
		if _, ok := b[k]; ok {
			t.Errorf("WorkspaceByMonitor: %s sent", k)
		}
	}
}

// workspaces-only-on-primary: the setting reaches the plan; a window going
// to Virtual-2 (not primary) gets no workspace keys, one going to Virtual-1
// gets both; the setting not readable is a warning and taken as true.
func TestRestoreWorkspacesOnlyOnPrimary(t *testing.T) {
	keys := func(p map[string]dbus.Variant) (ws, onAll bool) {
		_, ws = p["workspace"]
		_, onAll = p["on_all_workspaces"]
		return
	}
	for _, tc := range []struct {
		name      string
		setting   func(context.Context) (bool, error)
		secondary bool // Virtual-2 window gets workspace keys
		warning   string
	}{
		{"unset", nil, true, ""},
		{"false", func(context.Context) (bool, error) { return false, nil }, true, ""},
		{"true", func(context.Context) (bool, error) { return true, nil }, false, ""},
		{"error", func(context.Context) (bool, error) { return false, errors.New("gsettings: exit status 1") },
			false, "Could not read the GNOME setting workspaces-only-on-primary (gsettings: exit status 1); assuming workspaces are on the primary monitor only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newRestEnv(t)
			e.r.deps.WorkspacesOnlyOnPrimary = tc.setting
			e.write(t, rw(1, "a.desktop", "Virtual-1", 10, 10, 0), rw(2, "b.desktop", "Virtual-2", 10, 10, 1))
			id, _, warns, res := e.r.Plan("default", 0)
			if res.Name() != "" {
				t.Fatalf("Plan: %s", res.Name())
			}
			if got := slices.Contains(warns, tc.warning); tc.warning != "" && !got {
				t.Errorf("warnings %q", warns)
			} else if tc.warning == "" && len(warns) != 0 {
				t.Errorf("warnings %q", warns)
			}
			if _, _, res := e.r.Run(id); res.Name() != "" {
				t.Fatalf("Run: %s", res.Name())
			}
			a, b := e.world.byApp("a.desktop")[0], e.world.byApp("b.desktop")[0]
			if ws, onAll := keys(e.world.placed[a.id]); !ws || !onAll {
				t.Errorf("Virtual-1 window: workspace %t on_all_workspaces %t", ws, onAll)
			}
			if ws, onAll := keys(e.world.placed[b.id]); ws != tc.secondary || onAll != tc.secondary {
				t.Errorf("Virtual-2 window: workspace %t on_all_workspaces %t, want %t", ws, onAll, tc.secondary)
			}
		})
	}
}

// Minimized windows are minimized and not activated (FR-306).
func TestRestoreMinimizedNotActivated(t *testing.T) {
	e := newRestEnv(t)
	m := rw(1, "a.desktop", "Virtual-1", 0, 0, 1)
	m.Minimized = true
	e.write(t, m, rw(2, "b.desktop", "Virtual-1", 0, 0, 0))
	rs, _ := e.planAndRun(t)
	if got := statuses(rs); !reflect.DeepEqual(got, []string{"placed", "placed"}) {
		t.Fatalf("statuses %v", got)
	}
	a := e.world.byApp("a.desktop")[0]
	if !a.min || slices.Contains(e.world.log, "activate "+a.id) {
		t.Errorf("minimized %v, log %v", a.min, e.world.log)
	}
}

// Security audit F-07: a schema 3 recording has hashed serials; the plan
// hashes the current serials with the same key, so the monitor still matches.
func TestPlanHashedSerials(t *testing.T) {
	e := newRestEnv(t)
	key := []byte("machine")
	e.r.deps.SerialKey = key
	clear := []recording.Monitor{
		{MonitorID: recording.MonitorID{Connector: "Virtual-1", Vendor: "V", Product: "P", Serial: "SER1"}, Logical: nowMonitors[0].Logical},
		{MonitorID: recording.MonitorID{Connector: "Virtual-2", Vendor: "V", Product: "P", Serial: "SER2"}, Logical: nowMonitors[1].Logical},
	}
	e.r.deps.Monitors = func(context.Context) ([]recording.Monitor, string) { return clear, "" }
	w := rw(1, "a.desktop", "Virtual-2", 10, 10, 0)
	w.Monitor = &recording.MonitorID{Connector: "Virtual-2", Vendor: "V", Product: "P", Serial: "SER2"}
	rec := recording.Recording{Windows: []recording.Window{w}, Monitors: recording.HashMonitors(clear, nil)}
	recording.HashSerials(&rec, key)
	p := filepath.Join(e.cfg, "preppy", "recording.json")
	os.MkdirAll(filepath.Dir(p), 0o700)
	data := recording.Encode(rec, e.clock.t)
	if strings.Contains(string(data), "SER2") {
		t.Fatalf("clear serial written: %s", data)
	}
	os.WriteFile(p, data, 0o600)
	_, plan, warns, res := e.r.Plan("default", 0)
	if res.Name() != "" {
		t.Fatalf("Plan: %s", res.Name())
	}
	if len(plan.Entries) != 1 || plan.Entries[0].Monitor != "Virtual-2" {
		t.Errorf("entry = %+v", plan.Entries)
	}
	for _, s := range warns {
		if strings.Contains(s, "replaced") || strings.Contains(s, "not connected") {
			t.Errorf("monitor not matched: %q", s)
		}
	}
}

// Security audit P-04: a recording at the old config place is still restored.
func TestPlanLegacyPath(t *testing.T) {
	e := newRestEnv(t)
	legacy := t.TempDir()
	getenv := e.r.deps.Getenv
	e.r.deps.Getenv = func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return legacy
		}
		return getenv(k)
	}
	p := filepath.Join(legacy, "preppy", "recording.json")
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, recording.Encode(recording.Recording{Windows: []recording.Window{rw(1, "a.desktop", "Virtual-1", 0, 0, 0)}, Monitors: nowMonitors}, e.clock.t), 0o600)
	_, plan, _, res := e.r.Plan("default", 0)
	if res.Name() != "" || len(plan.Entries) != 1 {
		t.Errorf("Plan = %s, %d entries", res.Name(), len(plan.Entries))
	}
}

// specs/profiles AC-604, AC-601: the plan is made from the file of the
// profile; a missing one names it, also when an old default recording exists.
func TestPlanProfile(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	e.writeProfile(t, "profiles/coding-work.json", rw(1, "b.desktop", "Virtual-1", 0, 0, 0), rw(2, "c.desktop", "Virtual-1", 0, 0, 1))
	for profile, want := range map[string]int{"default": 1, "coding-work": 2} {
		if _, plan, _, res := e.r.Plan(profile, 0); res.Name() != "" || len(plan.Entries) != want {
			t.Errorf("Plan(%q) = %s, %d entries; want %d", profile, res.Name(), len(plan.Entries), want)
		}
	}
	if _, _, _, res := e.r.Plan("writing", 0); res.Name() != "RecordingMissing" || !strings.Contains(res.Message(), "profile writing") {
		t.Errorf("missing profile: %s %q", res.Name(), res.Message())
	}
	if _, _, _, res := e.r.Plan("../recording", 0); res.Name() != "ProfileInvalid" || res.ExitCode() != 21 {
		t.Errorf("invalid name: %s", res.Name())
	}
}

// AC-608b: only a change of the planned profile makes the plan stale.
func TestPlanProfileStale(t *testing.T) {
	a, b := rw(1, "a.desktop", "Virtual-1", 0, 0, 0), rw(1, "b.desktop", "Virtual-1", 0, 0, 0)
	e := newRestEnv(t)
	e.writeProfile(t, "profiles/coding-work.json", a)
	id, _, _, _ := e.r.Plan("coding-work", 0)
	e.write(t, b)
	if _, _, res := e.r.Run(id); res.Name() != "" {
		t.Errorf("another profile changed: %s", res.Name())
	}
	e = newRestEnv(t)
	e.writeProfile(t, "profiles/coding-work.json", a)
	id, _, _, _ = e.r.Plan("coding-work", 0)
	e.writeProfile(t, "profiles/coding-work.json", b)
	if _, _, res := e.r.Run(id); res.Name() != "PlanStale" {
		t.Errorf("the planned profile changed: %s", res.Name())
	}
}

// AC-609, AC-609c: the records of the calling terminal's application open as
// new windows and the calling window is not touched; from a process outside
// the terminal they are already open.
func TestRestoreFromTerminal(t *testing.T) {
	e := newRestEnv(t)
	e.r.deps.Parents = func(pid uint32) []uint32 {
		if pid == 30 {
			return []uint32{20, 10, 1}
		}
		return []uint32{1}
	}
	caller := e.world.add("term.desktop")
	caller.pid = 10
	before := *caller
	e.write(t, rw(1, "term.desktop", "Virtual-1", 10, 20, 0), rw(2, "term.desktop", "Virtual-2", 30, 40, 1))

	_, plan, _, _ := e.r.Plan("default", 31)
	for _, x := range plan.Entries {
		if x.Action != restore.ActionAlreadyOpen {
			t.Errorf("outside the terminal: %s", x.Action)
		}
	}
	id, _, _, res := e.r.Plan("default", 30)
	if res.Name() != "" {
		t.Fatal(res.Message())
	}
	rs, _, res := e.r.Run(id)
	if got := statuses(rs); res.Name() != "" || !reflect.DeepEqual(got, []string{"placed", "placed"}) {
		t.Errorf("Run: %s %v", res.Name(), got)
	}
	if !reflect.DeepEqual(*caller, before) || len(e.world.byApp("term.desktop")) != 3 {
		t.Errorf("calling window %+v, was %+v; %d windows", *caller, before, len(e.world.byApp("term.desktop")))
	}
	for _, l := range e.world.log {
		if strings.HasSuffix(l, " "+caller.id) {
			t.Errorf("the calling window was touched: %s", l)
		}
	}
}

// AC-707 (unit, toolbox-apps FR-707): VS Code recorded in two toolbox
// containers. Each launch's window is found by wm_class and the container of
// its pid, whatever its temporary app_id; a VS Code window of the other
// container that opens meanwhile is neither matched nor placed.
func TestRestoreToolbox(t *testing.T) {
	const vscode = "com.microsoft.VSCode"
	e := newRestEnv(t)
	pids := map[string]uint32{"dev-vscode": 41, "other": 51}
	e.r.deps.Resolve = func(ws []recording.Window) []resolve.Launch {
		out := make([]resolve.Launch, len(ws))
		for i, w := range ws {
			out[i] = resolve.Launch{Method: resolve.MethodExec, DesktopID: "code-" + *w.Container + ".desktop",
				Container: *w.Container, Argv: []string{"toolbox", "run", "-c", *w.Container, "code"}, Command: "toolbox"}
		}
		return out
	}
	e.r.deps.ContainerOf = func(pid uint32) string {
		for c, p := range pids {
			if p == pid {
				return c
			}
		}
		return ""
	}
	var decoy *fwin
	e.r.deps.Launcher = launcherFunc(func(_ context.Context, l resolve.Launch) (string, error) {
		if decoy == nil {
			// The user's other VS Code opens a window first.
			decoy = e.world.add("window:90")
			decoy.wmClass, decoy.pid = vscode, pids["other"]
			decoy.appearAt = e.clock.t.Add(100 * time.Millisecond)
		}
		f := e.world.add("window:91")
		f.wmClass, f.pid = vscode, pids[l.Container]
		f.appearAt = e.clock.t.Add(500 * time.Millisecond)
		return "", nil
	})
	dev, other := "dev-vscode", "other"
	a := rw(1, "window:4", "Virtual-1", 10, 20, 0)
	a.Container, a.WMClass = &dev, new(string)
	*a.WMClass = vscode
	b := rw(2, "code-dev-toolbox.desktop", "Virtual-2", 50, 60, 1)
	b.Container, b.WMClass = &other, new(string)
	*b.WMClass = vscode
	e.write(t, a, b)
	rs, warns := e.planAndRun(t)
	if got, want := statuses(rs), []string{"placed", "placed"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("statuses %v, want %v (%+v) warnings %q", got, want, rs, warns)
	}
	for _, f := range e.world.wins {
		switch {
		case f == decoy:
			if _, placed := e.world.placed[f.id]; placed {
				t.Errorf("the other container's window %s was placed", f.id)
			}
		case f.pid == pids["dev-vscode"]:
			if f.mon != "Virtual-1" || f.rect != (extproto.Rect{X: 10, Y: 20, W: 800, H: 600}) {
				t.Errorf("dev-vscode window: %s %+v", f.mon, f.rect)
			}
		case f.pid == pids["other"]:
			if f.mon != "Virtual-2" || f.rect != (extproto.Rect{X: 1330, Y: 60, W: 800, H: 600}) {
				t.Errorf("other window: %s %+v", f.mon, f.rect)
			}
		}
	}
}
