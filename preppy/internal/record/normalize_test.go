// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/procctx"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden.json")

// goldenInput is testdata/<case>.input.json: a Begin + End snapshot pair
// (FR-212). End records use the docs/protocol.md §2.3 key names; keys left
// out take the values of baseRecord.
type goldenInput struct {
	Comment  string                     `json:"comment"`
	BeginIDs []string                   `json:"begin_ids"`
	End      []map[string]any           `json:"end"`
	Procs    map[string]procctx.Process `json:"procs"`
	Monitors []Monitor                  `json:"monitors"`
}

type rect4 struct{ X, Y, W, H int32 }
type mon4 struct{ Connector, Vendor, Product, Serial string }

func baseRecord() map[string]any {
	return map[string]any{
		"id": "0", "stable_sequence": uint32(1), "pid": uint32(0),
		"app_id": "x.desktop", "gtk_application_id": "", "sandboxed_app_id": "", "wm_class": "",
		"window_type": "NORMAL", "transient_for": "", "client_type": "WAYLAND",
		"frame_rect": rect4{0, 32, 800, 600},
		"monitor":    mon4{"Virtual-1", "RHT", "QEMU Monitor", "0x00000000"},
		"workspace":  int32(0), "on_all_workspaces": false, "maximize_flags": uint32(0),
		"fullscreen": false, "minimized": false, "above": false,
		"stacking_index": uint32(0), "has_focus": false,
		"gtk_window_object_path": "",
	}
}

// typed converts a JSON value to the Go type of key's D-Bus signature.
func typed(t *testing.T, key string, v any) any {
	t.Helper()
	switch key {
	case "stable_sequence", "pid", "maximize_flags", "stacking_index":
		return uint32(v.(float64))
	case "workspace":
		return int32(v.(float64))
	case "frame_rect":
		a := v.([]any)
		return rect4{int32(a[0].(float64)), int32(a[1].(float64)), int32(a[2].(float64)), int32(a[3].(float64))}
	case "monitor":
		a := v.([]any)
		return mon4{a[0].(string), a[1].(string), a[2].(string), a[3].(string)}
	}
	return v
}

// windows turns input records into validated windows through the real
// parser, after a D-Bus wire round trip (as the daemon receives them).
func windows(t *testing.T, recs []map[string]any) []extproto.Window {
	t.Helper()
	return windowsMinor(t, 0, recs)
}

// windowsMinor is windows for an extension of minor version minor.
func windowsMinor(t *testing.T, minor uint32, recs []map[string]any) []extproto.Window {
	t.Helper()
	in := make([]map[string]dbus.Variant, len(recs))
	for i, r := range recs {
		full := baseRecord()
		for k, v := range r {
			full[k] = typed(t, k, v)
		}
		in[i] = map[string]dbus.Variant{}
		for k, v := range full {
			in[i][k] = dbus.MakeVariant(v)
		}
	}
	msg := &dbus.Message{
		Type: dbus.TypeMethodReply,
		Headers: map[dbus.HeaderField]dbus.Variant{
			dbus.FieldReplySerial: dbus.MakeVariant(uint32(1)),
			dbus.FieldSignature:   dbus.MakeVariant(dbus.SignatureOf(in)),
		},
		Body: []any{in},
	}
	var buf bytes.Buffer
	if err := msg.EncodeTo(&buf, binary.LittleEndian); err != nil {
		t.Fatalf("encode: %v", err)
	}
	out, err := dbus.DecodeMessage(&buf)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	ws, err := extproto.ParseWindows(minor, out.Body[0].([]map[string]dbus.Variant))
	if err != nil {
		t.Fatalf("ParseWindows: %v", err)
	}
	return ws
}

func loadInput(t *testing.T, path string) (beginIDs []string, end []extproto.Window, procs map[uint32]procctx.Process, monitors []Monitor) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var in goldenInput
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	procs = map[uint32]procctx.Process{}
	for _, p := range in.Procs {
		procs[p.PID] = p
	}
	return in.BeginIDs, windows(t, in.End), procs, in.Monitors
}

// AC-212: every golden input normalizes to its golden output, twice, byte for
// byte. Run with -update to rewrite the golden files after a reviewed change.
func TestNormalizeGolden(t *testing.T) {
	inputs, _ := filepath.Glob("testdata/*.input.json")
	if len(inputs) == 0 {
		t.Fatal("no testdata/*.input.json")
	}
	for _, in := range inputs {
		name := strings.TrimSuffix(filepath.Base(in), ".input.json")
		t.Run(name, func(t *testing.T) {
			b, e, p, m := loadInput(t, in)
			first := marshal(t, Normalize(b, e, p, m))
			second := marshal(t, Normalize(b, e, p, m))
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

func marshal(t *testing.T, r Recording) []byte {
	t.Helper()
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// AC-204a/b at the struct level, independent of the golden files.
func TestNormalizeFilter(t *testing.T) {
	_, end, procs, _ := loadInput(t, "testdata/filter.input.json")
	r := Normalize([]string{"1", "2"}, end, procs, nil)
	if len(r.Windows) != 1 || r.Windows[0].StableSequence != 3 {
		t.Fatalf("windows = %+v, want only seq 3", r.Windows)
	}
	w := r.Windows[0]
	if w.Process == nil || w.Process.PID != 30 || w.Process.Cwd == nil {
		t.Errorf("process = %+v, want pid 30 context", w.Process)
	}
	if w.AppID == nil || *w.AppID != "org.gnome.TextEditor.desktop" || !w.HasFocus {
		t.Errorf("window fields = %+v", w)
	}
}

// AC-205 at the struct level.
func TestNormalizeOrder(t *testing.T) {
	_, end, _, _ := loadInput(t, "testdata/order.input.json")
	r := Normalize(nil, end, nil, nil)
	var seq, stack, order []uint32
	for _, w := range r.Windows {
		seq = append(seq, w.StableSequence)
		stack = append(stack, w.StackingIndex)
		order = append(order, uint32(w.Order))
	}
	if !reflect.DeepEqual(seq, []uint32{5, 7, 9}) || !reflect.DeepEqual(stack, []uint32{2, 1, 0}) || !reflect.DeepEqual(order, []uint32{1, 2, 3}) {
		t.Errorf("seq %v stack %v order %v; want [5 7 9] [2 1 0] [1 2 3]", seq, stack, order)
	}
}

// PIDs lists the pids whose /proc the daemon may read (FR-207): those of
// kept windows only, sorted, without 0 and duplicates.
func TestPIDs(t *testing.T) {
	_, end, _, _ := loadInput(t, "testdata/filter.input.json")
	if got := PIDs([]string{"1", "2"}, end); !reflect.DeepEqual(got, []uint32{30}) {
		t.Errorf("PIDs = %v, want [30]", got)
	}
	_, end, _, _ = loadInput(t, "testdata/order.input.json")
	if got := PIDs(nil, end); got != nil {
		t.Errorf("PIDs (all pid 0) = %v, want nil", got)
	}
}

// Empty inputs give an empty, non-nil window list (FR-214a is decided by the
// caller on len(Windows) == 0).
func TestNormalizeEmpty(t *testing.T) {
	r := Normalize(nil, nil, nil, nil)
	if r.Windows == nil || len(r.Windows) != 0 || r.Monitors != nil {
		t.Errorf("Normalize(empty) = %+v", r)
	}
	if got := string(marshal(t, r)); got != "{\n  \"windows\": [],\n  \"monitors\": null\n}\n" {
		t.Errorf("JSON = %q", got)
	}
}

// Normalize does not keep references into its inputs: changing the input
// process afterwards does not change the result.
func TestNormalizeCopies(t *testing.T) {
	_, end, procs, mons := loadInput(t, "testdata/filter.input.json")
	r := Normalize([]string{"1", "2"}, end, procs, mons)
	procs[30].Argv[0] = "changed"
	mons[0].Connector = "changed"
	mons[0].Logical.X = 99
	if r.Windows[0].Process.Argv[0] != "gnome-text-editor" || r.Monitors[0].Connector != "Virtual-1" || r.Monitors[0].Logical.X != 0 {
		t.Errorf("result aliases its input: %+v %+v", r.Windows[0].Process.Argv, r.Monitors)
	}
}

// AC-217a: a terminal window carries its shell's context.
// AC-217b: one process with two recorded windows and two terminals is
// marked ambiguous; with one window it is not.
func TestNormalizeTerminals(t *testing.T) {
	two := []procctx.Terminal{
		{ShellPID: 102, TTY: "pts/0", Cwd: "/x", TPGID: 103},
		{ShellPID: 104, TTY: "pts/1", Cwd: "/y", TPGID: 104},
	}
	procs := map[uint32]procctx.Process{40: {PID: 40, TPGID: -1, Terminals: two}}
	one := windows(t, []map[string]any{{"id": "1", "stable_sequence": 1.0, "pid": 40.0}})
	r := Normalize(nil, one, procs, nil)
	p := r.Windows[0].Process
	if len(p.Terminals) != 2 || *p.Terminals[0].Cwd != "/x" || p.Terminals[0].ShellPID != 102 || *p.Terminals[1].Cwd != "/y" {
		t.Errorf("terminals = %+v", p.Terminals)
	}
	if p.TerminalsAmbiguous {
		t.Error("one window: marked ambiguous")
	}
	twoWins := windows(t, []map[string]any{
		{"id": "1", "stable_sequence": 1.0, "pid": 40.0},
		{"id": "2", "stable_sequence": 2.0, "pid": 40.0},
	})
	r = Normalize(nil, twoWins, procs, nil)
	for _, w := range r.Windows {
		if !w.Process.TerminalsAmbiguous {
			t.Errorf("window %d: not marked ambiguous", w.Order)
		}
	}
	procs[40] = procctx.Process{PID: 40, TPGID: -1, Terminals: two[:1]}
	r = Normalize(nil, twoWins, procs, nil)
	if r.Windows[0].Process.TerminalsAmbiguous {
		t.Error("two windows, one terminal: marked ambiguous")
	}
}

// Security audit F-05: the process context of a password manager or a
// private browser window is not recorded; the window is.
func TestNormalizePrivate(t *testing.T) {
	end := windows(t, []map[string]any{
		{"id": "1", "stable_sequence": float64(1), "pid": float64(10), "app_id": "org.keepassxc.KeePassXC.desktop"},
		{"id": "2", "stable_sequence": float64(2), "pid": float64(20), "app_id": "org.mozilla.firefox.desktop"},
		{"id": "3", "stable_sequence": float64(3), "pid": float64(30), "app_id": "org.gnome.TextEditor.desktop"},
	})
	procs := map[uint32]procctx.Process{
		10: {PID: 10, Argv: []string{"keepassxc", "/home/u/vault.kdbx"}, Cwd: "/home/u"},
		20: {PID: 20, Argv: []string{"firefox", "--private-window", "https://example.org/"}},
		30: {PID: 30, Argv: []string{"gnome-text-editor", "/home/u/a.txt"}},
	}
	r := Normalize(nil, end, procs, nil)
	if len(r.Windows) != 3 {
		t.Fatalf("windows = %d", len(r.Windows))
	}
	if r.Windows[0].Process != nil || r.Windows[1].Process != nil {
		t.Errorf("private process recorded: %+v, %+v", r.Windows[0].Process, r.Windows[1].Process)
	}
	if r.Windows[2].Process == nil || r.Windows[2].Process.Argv[1] != "/home/u/a.txt" {
		t.Errorf("ordinary process: %+v", r.Windows[2].Process)
	}
}

// specs/gui FR-813, AC-813: a window of the preppy GUI opened during the
// recording (the Stop dialog) is not recorded, by either id.
func TestNormalizeDropsGUI(t *testing.T) {
	end := windows(t, []map[string]any{
		{"id": "1", "stable_sequence": float64(1), "app_id": "io.github.bakiatmaca.Preppy.Gui.desktop"},
		{"id": "2", "stable_sequence": float64(2), "app_id": "", "gtk_application_id": "io.github.bakiatmaca.Preppy.Gui"},
		{"id": "3", "stable_sequence": float64(3), "app_id": "org.gnome.TextEditor.desktop"},
	})
	r := Normalize(nil, end, nil, nil)
	if len(r.Windows) != 1 || r.Windows[0].StableSequence != 3 {
		t.Fatalf("windows = %+v, want only seq 3", r.Windows)
	}
}
