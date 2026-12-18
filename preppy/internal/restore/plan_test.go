// SPDX-License-Identifier: GPL-2.0-or-later

package restore

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden.json")

func ptr[T any](v T) *T { return &v }

var (
	monA = record.MonitorID{Connector: "eDP-1", Vendor: "BOE", Product: "0x0bca", Serial: "0x00000000"}
	monB = record.MonitorID{Connector: "HDMI-1", Vendor: "DEL", Product: "DELL U2720Q", Serial: "ABC123"}
)

func mon(id record.MonitorID, x, y, w, h int32, scale float64, primary bool) record.Monitor {
	return record.Monitor{MonitorID: id, Logical: &record.Logical{X: x, Y: y, Width: w, Height: h, Scale: scale, Primary: primary}}
}

// win is a recorded window on m at the global frame rect r.
func win(order int, seq uint32, app string, m *record.MonitorID, r record.Rect) record.Window {
	return record.Window{Order: order, StableSequence: seq, AppID: ptr(app), FrameRect: r, Monitor: m, Workspace: ptr(int32(0))}
}

func exec(cmd string) resolve.Launch {
	return resolve.Launch{Method: resolve.MethodExec, Argv: []string{cmd}, Command: cmd}
}

// openWindows builds GetWindows records through the real parser. Each spec
// is "app_id|WINDOW_TYPE|transient_for|id|stable_sequence|pid|wm_class";
// trailing fields may be left out (NORMAL, none, position + 1, position + 1,
// absent, "").
func openWindows(t *testing.T, specs ...string) []extproto.Window {
	t.Helper()
	type rect4 struct{ X, Y, W, H int32 }
	type mon4 struct{ C, V, P, S string }
	var recs []map[string]dbus.Variant
	for i, s := range specs {
		f := strings.Split(s+"||||||", "|")
		id, seq := strconv.Itoa(i+1), uint32(i+1)
		if f[3] != "" {
			id = f[3]
		}
		if f[4] != "" {
			n, err := strconv.Atoi(f[4])
			if err != nil {
				t.Fatal(err)
			}
			seq = uint32(n)
		}
		pid, _ := strconv.Atoi(f[5])
		typ := f[1]
		if typ == "" {
			typ = "NORMAL"
		}
		r := map[string]any{
			"id": id, "stable_sequence": seq, "pid": uint32(pid),
			"app_id": f[0], "gtk_application_id": "", "sandboxed_app_id": "", "wm_class": f[6],
			"window_type": typ, "transient_for": f[2], "client_type": "WAYLAND",
			"frame_rect": rect4{0, 0, 100, 100}, "monitor": mon4{"eDP-1", "", "", ""},
			"workspace": int32(0), "on_all_workspaces": false, "maximize_flags": uint32(0),
			"fullscreen": false, "minimized": false, "above": false,
			"stacking_index": uint32(i), "has_focus": false,
		}
		v := map[string]dbus.Variant{}
		for k, x := range r {
			v[k] = dbus.MakeVariant(x)
		}
		recs = append(recs, v)
	}
	if recs == nil {
		return nil
	}
	// A D-Bus wire round trip, as the daemon receives the records.
	msg := &dbus.Message{
		Type: dbus.TypeMethodReply,
		Headers: map[dbus.HeaderField]dbus.Variant{
			dbus.FieldReplySerial: dbus.MakeVariant(uint32(1)),
			dbus.FieldSignature:   dbus.MakeVariant(dbus.SignatureOf(recs)),
		},
		Body: []any{recs},
	}
	var buf bytes.Buffer
	if err := msg.EncodeTo(&buf, binary.LittleEndian); err != nil {
		t.Fatal(err)
	}
	dec, err := dbus.DecodeMessage(&buf)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := extproto.ParseWindows(0, dec.Body[0].([]map[string]dbus.Variant))
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func loaded(schema int, mons []record.Monitor, ws ...record.Window) record.Loaded {
	return record.Loaded{SchemaVersion: schema, Recording: record.Recording{Windows: ws, Monitors: mons}}
}

func launches(n int) []resolve.Launch {
	out := make([]resolve.Launch, n)
	for i := range out {
		out[i] = exec("app" + strconv.Itoa(i+1))
	}
	return out
}

func hasWarning(ws []string, sub string) bool {
	return slices.ContainsFunc(ws, func(w string) bool { return strings.Contains(w, sub) })
}

// AC-306b: a window on the second monitor at (50, 60) relative to it keeps
// that relative position.
func TestPlanRelativeToMonitor(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true), mon(monB, 1280, 0, 1920, 1080, 1, false)}
	rec := loaded(2, mons, win(1, 5, "a.desktop", &monB, record.Rect{X: 1330, Y: 60, Width: 800, Height: 600}))
	p, warns := BuildPlan(rec, launches(1), mons, Open{}, false)
	e := p.Entries[0]
	if e.Monitor != "HDMI-1" || e.Rect != (record.Rect{X: 50, Y: 60, Width: 800, Height: 600}) {
		t.Errorf("got %s %+v", e.Monitor, e.Rect)
	}
	if len(warns) != 0 {
		t.Errorf("warnings: %q", warns)
	}
}

// AC-303: HDMI-1 is not connected: the window goes to the primary monitor,
// scaled, with a warning; never to HDMI-1.
func TestPlanMissingMonitorToPrimary(t *testing.T) {
	recMons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true), mon(monB, 1280, 0, 1920, 1080, 1, false)}
	now := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	rec := loaded(2, recMons, win(1, 1, "a.desktop", &monB, record.Rect{X: 1280 + 960, Y: 540, Width: 960, Height: 540}))
	p, warns := BuildPlan(rec, launches(1), now, Open{}, false)
	e := p.Entries[0]
	if e.Monitor != "eDP-1" {
		t.Fatalf("monitor %q, want eDP-1", e.Monitor)
	}
	if want := (record.Rect{X: 640, Y: 400, Width: 640, Height: 400}); e.Rect != want {
		t.Errorf("rect %+v, want %+v", e.Rect, want)
	}
	if !hasWarning(warns, "Monitor HDMI-1 (DEL DELL U2720Q ABC123) is not connected: 1 window(s) will be moved to the primary monitor (eDP-1), positions will be scaled") {
		t.Errorf("warnings: %q", warns)
	}
}

// A different monitor on the recorded connector is not the recorded monitor.
func TestPlanOtherMonitorOnConnector(t *testing.T) {
	other := monB
	other.Serial = "XYZ"
	recMons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true), mon(monB, 1280, 0, 1920, 1080, 1, false)}
	now := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true), mon(other, 1280, 0, 1920, 1080, 1, false)}
	rec := loaded(2, recMons, win(1, 1, "a.desktop", &monB, record.Rect{X: 1300, Y: 0, Width: 100, Height: 100}))
	p, warns := BuildPlan(rec, launches(1), now, Open{}, false)
	if p.Entries[0].Monitor != "eDP-1" {
		t.Errorf("monitor %q", p.Entries[0].Monitor)
	}
	if !hasWarning(warns, "has been replaced by another monitor (DEL DELL U2720Q XYZ)") {
		t.Errorf("warnings: %q", warns)
	}
}

// FR-303: a resolution/scale change scales the relative rect.
func TestPlanResolutionChange(t *testing.T) {
	recMons := []record.Monitor{mon(monA, 0, 0, 1920, 1080, 1, true)}
	now := []record.Monitor{mon(monA, 0, 0, 1280, 720, 1.5, true)}
	rec := loaded(2, recMons, win(1, 1, "a.desktop", &monA, record.Rect{X: 300, Y: 90, Width: 900, Height: 600}))
	p, warns := BuildPlan(rec, launches(1), now, Open{}, false)
	if want := (record.Rect{X: 200, Y: 60, Width: 600, Height: 400}); p.Entries[0].Rect != want {
		t.Errorf("rect %+v, want %+v", p.Entries[0].Rect, want)
	}
	if !hasWarning(warns, "Monitor eDP-1: 1920×1080 (scale 1) → 1280×720 (scale 1.5); positions will be scaled") {
		t.Errorf("warnings: %q", warns)
	}
}

// Schema 1: no geometry, no scaling; the same monitor's origin now is used,
// another monitor gets the top-left corner.
func TestPlanSchema1(t *testing.T) {
	recMons := []record.Monitor{{MonitorID: monA}, {MonitorID: monB}}
	now := []record.Monitor{mon(monA, 0, 0, 1280, 720, 1, true)}
	rec := loaded(1, recMons,
		win(1, 1, "a.desktop", &monA, record.Rect{X: 100, Y: 50, Width: 800, Height: 600}),
		win(2, 2, "b.desktop", &monB, record.Rect{X: 2000, Y: 50, Width: 400, Height: 300}))
	p, warns := BuildPlan(rec, launches(2), now, Open{}, false)
	if want := (record.Rect{X: 100, Y: 50, Width: 800, Height: 600}); p.Entries[0].Rect != want {
		t.Errorf("same monitor rect %+v, want %+v", p.Entries[0].Rect, want)
	}
	if want := (record.Rect{Width: 400, Height: 300}); p.Entries[1].Rect != want || p.Entries[1].Monitor != "eDP-1" {
		t.Errorf("moved: %s %+v", p.Entries[1].Monitor, p.Entries[1].Rect)
	}
	for _, w := range []string{
		"Recording schema_version 1: no monitor geometry; positions will not be scaled",
		"#2 b.desktop: no monitor geometry in the recording; will be put at the top-left corner of the primary monitor (eDP-1)",
	} {
		if !hasWarning(warns, w) {
			t.Errorf("missing warning %q in %q", w, warns)
		}
	}
	if hasWarning(warns, "will be scaled") {
		t.Errorf("schema 1 must not scale: %q", warns)
	}
}

// No monitor now: no window is put on a monitor or at a position.
func TestPlanNoMonitorsNow(t *testing.T) {
	recMons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	rec := loaded(2, recMons, win(1, 1, "a.desktop", &monA, record.Rect{X: 10, Y: 10, Width: 100, Height: 100}))
	p, warns := BuildPlan(rec, launches(1), nil, Open{}, false)
	if e := p.Entries[0]; e.Monitor != "" || e.Rect != (record.Rect{}) || e.Action != ActionLaunch {
		t.Errorf("entry %+v", e)
	}
	if !hasWarning(warns, "Could not read the current monitors: 1 window(s)") {
		t.Errorf("warnings: %q", warns)
	}
}

// No monitor flagged primary: the first by connector, with a warning.
func TestPlanNoPrimaryFlag(t *testing.T) {
	recMons := []record.Monitor{mon(monB, 0, 0, 1280, 800, 1, true)}
	now := []record.Monitor{mon(record.MonitorID{Connector: "DP-2"}, 0, 0, 1280, 800, 1, false), mon(monA, 1280, 0, 1280, 800, 1, false)}
	rec := loaded(2, recMons, win(1, 1, "a.desktop", &monB, record.Rect{X: 10, Y: 20, Width: 100, Height: 100}))
	p, warns := BuildPlan(rec, launches(1), now, Open{}, false)
	if p.Entries[0].Monitor != "DP-2" {
		t.Errorf("monitor %q", p.Entries[0].Monitor)
	}
	if !hasWarning(warns, "Could not determine the primary monitor; DP-2 will be used") {
		t.Errorf("warnings: %q", warns)
	}
}

// FR-305: launch order is stable_sequence; FR-302: skip keeps its reason.
func TestPlanOrderAndSkip(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	r := record.Rect{Width: 10, Height: 10}
	rec := loaded(2, mons, win(1, 9, "c.desktop", &monA, r), win(2, 3, "a.desktop", &monA, r), win(3, 5, "b.desktop", &monA, r))
	l := launches(3)
	l[2] = resolve.Launch{Reason: "no .desktop file: b.desktop"}
	p, _ := BuildPlan(rec, l, mons, Open{}, false)
	var got []string
	for _, e := range p.Entries {
		got = append(got, *e.Window.AppID+":"+string(e.Action))
	}
	want := []string{"a.desktop:launch", "b.desktop:skip", "c.desktop:launch"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if p.Launches() != 2 {
		t.Errorf("Launches() = %d", p.Launches())
	}
	recs := p.Records()
	if recs[1]["reason"].Value() != "no .desktop file: b.desktop" || recs[1]["method"].Value() != "" || recs[1]["monitor"].Value() != "" {
		t.Errorf("skip record %v", recs[1])
	}
}

// AC-310: an AppID with an open NORMAL window is already_open; dialogs,
// transient windows and temporary ids do not count.
func TestPlanAlreadyOpen(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	r := record.Rect{Width: 10, Height: 10}
	rec := loaded(2, mons,
		win(1, 1, "org.gnome.Nautilus.desktop", &monA, r),
		win(2, 2, "org.gnome.TextEditor.desktop", &monA, r),
		win(3, 3, "d.desktop", &monA, r),
		win(4, 4, "window:7", &monA, r))
	l := launches(4)
	l[3] = resolve.Launch{Reason: "temporary AppID"}
	open := openWindows(t, "org.gnome.Nautilus.desktop",
		"org.gnome.TextEditor.desktop|DIALOG", "d.desktop|NORMAL|99", "window:7")
	p, _ := BuildPlan(rec, l, mons, Open{Windows: open}, false)
	want := []Action{ActionAlreadyOpen, ActionLaunch, ActionLaunch, ActionSkip}
	for i, e := range p.Entries {
		if e.Action != want[i] {
			t.Errorf("#%d %s: %s, want %s", e.Window.Order, *e.Window.AppID, e.Action, want[i])
		}
	}
	if e := p.Entries[0]; e.Monitor != "" || e.Workspace != -1 || len(e.State) != 0 {
		t.Errorf("already_open entry has a placement: %+v", e)
	}
}

// FR-308: without the extension FR-310 is not checked and the report says so.
func TestPlanExtensionProblem(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	rec := loaded(2, mons, win(1, 1, "a.desktop", &monA, record.Rect{Width: 10, Height: 10}))
	p, warns := BuildPlan(rec, launches(1), mons, Open{Windows: openWindows(t, "a.desktop"), Problem: "ExtensionMissing: extension not installed"}, false)
	if p.Entries[0].Action != ActionLaunch {
		t.Errorf("action %s", p.Entries[0].Action)
	}
	if !hasWarning(warns, "Extension unavailable (ExtensionMissing: extension not installed): already open applications could not be checked") {
		t.Errorf("warnings: %q", warns)
	}
}

// State, workspace and the §3.2 record types.
func TestPlanRecordTypes(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	w := win(1, 1, "a.desktop", &monA, record.Rect{X: 1, Y: 2, Width: 3, Height: 4})
	w.MaximizeFlags, w.Fullscreen, w.Minimized, w.Above, w.Workspace = 3, true, true, true, ptr(int32(2))
	half := win(2, 2, "b.desktop", &monA, record.Rect{})
	half.MaximizeFlags, half.Workspace = 2, nil
	p, _ := BuildPlan(loaded(2, mons, w, half), launches(2), mons, Open{}, false)
	recs := p.Records()
	sigs := map[string]string{
		"order": "u", "app_id": "s", "action": "s", "method": "s", "command": "s", "reason": "s",
		"monitor": "s", "rect": "(iiii)", "workspace": "i", "state": "as", "documents": "as",
	}
	for i, r := range recs {
		if len(r) != len(sigs) {
			t.Errorf("record %d has %d keys, want %d", i, len(r), len(sigs))
		}
		for k, s := range sigs {
			if got := r[k].Signature().String(); got != s {
				t.Errorf("record %d %s: %s, want %s", i, k, got, s)
			}
		}
	}
	if got := recs[0]["state"].Value(); !reflect.DeepEqual(got, []string{"maximized", "fullscreen", "minimized", "above"}) {
		t.Errorf("state %v", got)
	}
	if recs[0]["workspace"].Value() != int32(2) || recs[1]["workspace"].Value() != int32(-1) {
		t.Errorf("workspace %v %v", recs[0]["workspace"], recs[1]["workspace"])
	}
	if got := recs[1]["state"].Value(); !reflect.DeepEqual(got, []string{}) {
		t.Errorf("half-maximized state %v, want []", got)
	}
	if got := recs[1]["rect"].Value(); got != (rectWire{}) {
		t.Errorf("unknown size rect %v, want w = 0", got)
	}
}

// goldenInput is testdata/<case>.input.json.
type goldenInput struct {
	Comment string `json:"comment"`
	// Recording is a recording file, read with record.Load.
	Recording json.RawMessage `json:"recording"`
	// Launches are by recorded order; missing orders are skipped ("no .desktop file").
	Launches map[string]resolve.Launch `json:"launches"`
	Monitors []record.Monitor          `json:"monitors"`
	// Open are GetWindows specs for openWindows.
	Open    []string `json:"open"`
	Problem string   `json:"extension_problem"`
}

type goldenOutput struct {
	Plan     []map[string]any `json:"plan"`
	Warnings []string         `json:"warnings"`
}

// Plan records and warnings for each testdata input, twice, byte for byte.
// Run with -update to rewrite the golden files after a reviewed change.
func TestPlanGolden(t *testing.T) {
	inputs, _ := filepath.Glob("testdata/*.input.json")
	if len(inputs) == 0 {
		t.Fatal("no testdata/*.input.json")
	}
	for _, in := range inputs {
		name := strings.TrimSuffix(filepath.Base(in), ".input.json")
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(in)
			if err != nil {
				t.Fatal(err)
			}
			var g goldenInput
			if err := json.Unmarshal(b, &g); err != nil {
				t.Fatal(err)
			}
			rec, err := record.Load(g.Recording)
			if err != nil {
				t.Fatal(err)
			}
			l := make([]resolve.Launch, len(rec.Windows))
			for i, w := range rec.Windows {
				var ok bool
				if l[i], ok = g.Launches[strconv.Itoa(w.Order)]; !ok {
					l[i] = resolve.Launch{Reason: "no .desktop file"}
				}
			}
			run := func() []byte {
				p, warns := BuildPlan(rec, l, g.Monitors, Open{Windows: openWindows(t, g.Open...), Problem: g.Problem}, false)
				out := goldenOutput{Warnings: warns}
				for _, r := range p.Records() {
					m := map[string]any{}
					for k, v := range r {
						m[k] = v.Value()
					}
					out.Plan = append(out.Plan, m)
				}
				j, err := json.MarshalIndent(out, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				return append(j, '\n')
			}
			first, second := run(), run()
			if !bytes.Equal(first, second) {
				t.Fatalf("two runs differ:\n%s\n---\n%s", first, second)
			}
			golden := filepath.Join("testdata", name+".golden.json")
			if *update {
				if err := os.WriteFile(golden, first, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run go test -update once and review the file)", err)
			}
			if !bytes.Equal(first, want) {
				t.Errorf("output differs from %s:\n%s", golden, first)
			}
		})
	}
}

// workspaces-only-on-primary: a window going to a monitor that is not the
// primary one gets no workspace keys; one recorded there and going to the
// primary one gets on_all_workspaces false; a window recorded on the
// primary monitor keeps both, also a deliberate on_all_workspaces.
func TestPlanWorkspacesOnlyOnPrimary(t *testing.T) {
	recMons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true), mon(monB, 1280, 0, 1920, 1080, 1, false)}
	onB := win(1, 1, "b.desktop", &monB, record.Rect{X: 1330, Y: 60, Width: 400, Height: 300})
	onB.Workspace, onB.OnAllWorkspaces = nil, true
	onA := win(2, 2, "a.desktop", &monA, record.Rect{X: 10, Y: 10, Width: 400, Height: 300})
	onA.Workspace = ptr(int32(2))
	pinned := win(3, 3, "p.desktop", &monA, record.Rect{X: 10, Y: 10, Width: 400, Height: 300})
	pinned.Workspace, pinned.OnAllWorkspaces = nil, true
	rec := loaded(2, recMons, onB, onA, pinned)

	type ws struct {
		byMonitor bool
		workspace int32
		onAll     bool
	}
	got := func(p Plan) []ws {
		var out []ws
		for _, e := range p.Entries {
			out = append(out, ws{e.WorkspaceByMonitor, e.Workspace, e.OnAllWorkspaces})
		}
		return out
	}
	for _, tc := range []struct {
		name        string
		now         []record.Monitor
		onlyPrimary bool
		want        []ws
	}{
		{"setting off", recMons, false, []ws{{false, -1, true}, {false, 2, false}, {false, -1, true}}},
		{"both monitors", recMons, true, []ws{{true, -1, false}, {false, 2, false}, {false, -1, true}}},
		{"second monitor gone", recMons[:1], true, []ws{{false, -1, false}, {false, 2, false}, {false, -1, true}}},
		{"no monitors now", nil, true, []ws{{false, -1, true}, {false, 2, false}, {false, -1, true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, _ := BuildPlan(rec, launches(3), tc.now, Open{}, tc.onlyPrimary)
			if g := got(p); !reflect.DeepEqual(g, tc.want) {
				t.Errorf("got %+v, want %+v", g, tc.want)
			}
		})
	}

	// Schema 1: the recorded monitor's primary flag is unknown: kept.
	p, _ := BuildPlan(loaded(1, nil, onB), launches(1), recMons[:1], Open{}, true)
	if e := p.Entries[0]; e.WorkspaceByMonitor || !e.OnAllWorkspaces {
		t.Errorf("schema 1: %+v", e)
	}
}

// FR-302, FR-311: the second and later windows of a .desktop launched in this
// plan use its new-window action; the first one, other apps, skipped and
// already open windows do not count.
func TestPlanNewWindow(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	r := record.Rect{X: 10, Y: 10, Width: 400, Height: 300}
	rec := loaded(2, mons, win(1, 1, "ed.desktop", &monA, r), win(2, 2, "calc.desktop", &monA, r),
		win(3, 3, "ed.desktop", &monA, r), win(4, 4, "ed.desktop", &monA, r),
		win(5, 5, "plain.desktop", &monA, r), win(6, 6, "plain.desktop", &monA, r),
		win(7, 7, "open.desktop", &monA, r), win(8, 8, "skip.desktop", &monA, r), win(9, 9, "skip.desktop", &monA, r))
	dbusL := func(id string) resolve.Launch {
		return resolve.Launch{Method: resolve.MethodDBus, DesktopID: id, BusName: "b", ObjectPath: "/b", Command: "D-Bus activation: b", NewWindow: true}
	}
	plain := resolve.Launch{Method: resolve.MethodExec, DesktopID: "plain.desktop", Argv: []string{"p"}, Command: "p"}
	skip := resolve.Launch{DesktopID: "skip.desktop", Reason: "x", NewWindow: true}
	l := []resolve.Launch{dbusL("ed.desktop"), dbusL("calc.desktop"), dbusL("ed.desktop"), dbusL("ed.desktop"),
		plain, plain, dbusL("open.desktop"), skip, skip}
	p, _ := BuildPlan(rec, l, mons, Open{Windows: openWindows(t, "open.desktop")}, false)
	var got []string
	for _, e := range p.Entries {
		got = append(got, string(e.Action)+" "+e.Launch.Action+" "+e.Launch.Command)
	}
	want := []string{
		"launch  D-Bus activation: b", "launch  D-Bus activation: b",
		"launch new-window D-Bus activation: b (new-window)", "launch new-window D-Bus activation: b (new-window)",
		"launch  p", "launch  p", "already_open  D-Bus activation: b", "skip  ", "skip  ",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

// open-documents AC-502e, FR-504: windows with documents start with the main
// Exec even when an earlier window of the .desktop was launched; a window
// without documents after them uses new-window. The plan records carry the
// documents; entries that are not launched have none.
func TestPlanDocumentsNewWindow(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	r := record.Rect{X: 10, Y: 10, Width: 400, Height: 300}
	rec := loaded(2, mons, win(1, 1, "papers.desktop", &monA, r), win(2, 2, "papers.desktop", &monA, r),
		win(3, 3, "papers.desktop", &monA, r), win(4, 4, "open.desktop", &monA, r))
	withDoc := func(doc string) resolve.Launch {
		return resolve.Launch{Method: resolve.MethodExec, DesktopID: "papers.desktop", Argv: []string{"papers", "file://" + doc},
			Command: "papers file://" + doc, Documents: []string{doc}, NewWindow: true, NewWindowArgv: []string{"papers", "--new-window"}}
	}
	plain := resolve.Launch{Method: resolve.MethodExec, DesktopID: "papers.desktop", Argv: []string{"papers"}, Command: "papers",
		NewWindow: true, NewWindowArgv: []string{"papers", "--new-window"}}
	open := resolve.Launch{Method: resolve.MethodExec, DesktopID: "open.desktop", Argv: []string{"o", "/a"}, Command: "o /a", Documents: []string{"/a"}}
	p, _ := BuildPlan(rec, []resolve.Launch{withDoc("/a.pdf"), withDoc("/b.pdf"), plain, open}, mons,
		Open{Windows: openWindows(t, "open.desktop")}, false)
	var got []string
	for _, e := range p.Entries {
		got = append(got, string(e.Action)+" "+strings.Join(e.Launch.Argv, " "))
	}
	want := []string{"launch papers file:///a.pdf", "launch papers file:///b.pdf", "launch papers --new-window", "already_open o /a"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	var docs [][]string
	for _, r := range p.Records() {
		docs = append(docs, r["documents"].Value().([]string))
	}
	if wantDocs := [][]string{{"/a.pdf"}, {"/b.pdf"}, {}, {}}; !reflect.DeepEqual(docs, wantDocs) {
		t.Errorf("documents = %q, want %q", docs, wantDocs)
	}
}

// Security audit F-04: a workspace index above MaxWorkspace is not sent.
func TestPlanWorkspaceLimit(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	big := win(1, 5, "a.desktop", &monA, record.Rect{X: 0, Y: 0, Width: 800, Height: 600})
	big.Workspace = ptr(int32(2147483647))
	ok := win(2, 6, "b.desktop", &monA, record.Rect{X: 0, Y: 0, Width: 800, Height: 600})
	ok.Workspace = ptr(int32(MaxWorkspace))
	p, warns := BuildPlan(loaded(2, mons, big, ok), launches(2), mons, Open{}, false)
	if p.Entries[0].Workspace != -1 || !hasWarning(warns, "above the limit") {
		t.Errorf("big: workspace %d, warnings %q", p.Entries[0].Workspace, warns)
	}
	if p.Entries[1].Workspace != MaxWorkspace {
		t.Errorf("limit: workspace %d", p.Entries[1].Workspace)
	}
}

// AC-708 (unit, toolbox-apps FR-708): a toolbox window is already_open only
// when an open window has its wm_class and runs in its container. A VS Code
// window of another container that GNOME maps to the same shortcut
// (StartupWMClass) does not count; nor does the calling window.
func TestPlanAlreadyOpenToolbox(t *testing.T) {
	const vscode = "com.microsoft.VSCode"
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	r := record.Rect{Width: 10, Height: 10}
	tb := func(order int, app, container string) record.Window {
		w := win(order, uint32(order), app, &monA, r)
		w.Container, w.WMClass = ptr(container), ptr(vscode)
		return w
	}
	rec := loaded(4, mons,
		tb(1, "code-dev-toolbox.desktop", "dev-vscode"),
		tb(2, "window:5", "other"),
		tb(3, "window:6", "gcc"),
		tb(4, "window:7", "caller-box"))
	l := launches(4)
	for i, c := range []string{"dev-vscode", "other", "gcc", "caller-box"} {
		l[i].Container = c
	}
	open := openWindows(t,
		"code-dev-toolbox.desktop||||1|51|"+vscode, // other container, same shortcut
		"window:3||||2|61|"+vscode,                 // the calling window, in caller-box
	)
	containerOf := func(pid uint32) string { return map[uint32]string{51: "other", 61: "caller-box"}[pid] }
	p, _ := BuildPlan(rec, l, mons, Open{Windows: open, Caller: "2", ContainerOf: containerOf}, false)
	want := []Action{ActionLaunch, ActionAlreadyOpen, ActionLaunch, ActionLaunch}
	for i, e := range p.Entries {
		if e.Action != want[i] {
			t.Errorf("#%d %s in %s: %s, want %s", e.Window.Order, *e.Window.AppID, *e.Window.Container, e.Action, want[i])
		}
	}
	// Without ContainerOf no toolbox window is already open.
	p, _ = BuildPlan(rec, l, mons, Open{Windows: open}, false)
	for _, e := range p.Entries {
		if e.Action != ActionLaunch {
			t.Errorf("no ContainerOf: #%d %s", e.Window.Order, e.Action)
		}
	}
}

// docs/protocol.md §3.2 (toolbox-apps FR-705): on the toolbox path the plan
// and result records carry the chosen shortcut's id, not the recorded AppID
// that windows of several containers may share; other windows keep theirs.
func TestRecordsToolboxAppID(t *testing.T) {
	mons := []record.Monitor{mon(monA, 0, 0, 1280, 800, 1, true)}
	r := record.Rect{Width: 10, Height: 10}
	a := win(1, 1, "code-dev-toolbox.desktop", &monA, r)
	a.Container, a.WMClass = ptr("dev-vscode-for-gcc"), ptr("com.microsoft.VSCode")
	b := win(2, 2, "org.gnome.TextEditor.desktop", &monA, r)
	l := launches(2)
	l[0].Container, l[0].DesktopID = "dev-vscode-for-gcc", "code-dev-for-gcc-toolbox.desktop"
	l[1].DesktopID = "org.gnome.TextEditor.desktop"
	p, _ := BuildPlan(loaded(4, mons, a, b), l, mons, Open{}, false)
	recs := p.Records()
	if got := recs[0]["app_id"].Value(); got != "code-dev-for-gcc-toolbox.desktop" {
		t.Errorf("toolbox app_id = %v", got)
	}
	if got := recs[1]["app_id"].Value(); got != "org.gnome.TextEditor.desktop" {
		t.Errorf("host app_id = %v", got)
	}
	if got := NewResult(p.Entries[0]).AppID; got != "code-dev-for-gcc-toolbox.desktop" {
		t.Errorf("result app_id = %q", got)
	}
}
