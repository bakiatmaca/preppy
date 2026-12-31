// SPDX-License-Identifier: GPL-2.0-or-later

package cliclient

import (
	"bytes"
	"context"
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/resolve"
	"github.com/bakiatmaca/preppy/preppy/internal/restore"
)

// wire sends body through a real D-Bus message encode/decode: the values
// have the shape the CLI gets from the bus (structs as []any).
func wire(t *testing.T, body ...any) []any {
	t.Helper()
	msg := &dbus.Message{
		Type: dbus.TypeMethodReply,
		Headers: map[dbus.HeaderField]dbus.Variant{
			dbus.FieldReplySerial: dbus.MakeVariant(uint32(1)),
			dbus.FieldSignature:   dbus.MakeVariant(dbus.SignatureOf(body...)),
		},
		Body: body,
	}
	var buf bytes.Buffer
	if err := msg.EncodeTo(&buf, binary.LittleEndian); err != nil {
		t.Fatal(err)
	}
	out, err := dbus.DecodeMessage(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return out.Body
}

// recordingCaller records the method and its arguments.
type recordingCaller struct {
	body   []any
	err    error
	method string
	args   []any
}

func (f *recordingCaller) Call(_ context.Context, _ string, _ dbus.ObjectPath, method string, _ dbus.Flags, args ...any) ([]any, error) {
	f.method, f.args = method, args
	return f.body, f.err
}

func daemonPlan() restore.Plan {
	a, b := "org.gnome.TextEditor.desktop", "missing.desktop"
	return restore.Plan{Entries: []restore.Entry{
		{Window: record.Window{Order: 1, AppID: &a}, Action: restore.ActionLaunch,
			Launch:  resolve.Launch{Method: resolve.MethodExec, Command: "gnome-text-editor file:///a%20b.txt", Documents: []string{"/a b.txt"}},
			Monitor: "HDMI-1", Rect: record.Rect{X: 50, Y: 60, Width: 800, Height: 600}, Workspace: 1,
			State: []string{restore.StateMaximized}},
		{Window: record.Window{Order: 2, AppID: &b}, Action: restore.ActionSkip,
			Launch: resolve.Launch{Reason: "no .desktop file"}, Workspace: -1, State: []string{}},
	}}
}

// The daemon's own records (restore.Plan.Records) read back after the bus.
func TestRestorePlanRoundTrip(t *testing.T) {
	f := &recordingCaller{body: wire(t, "p1", daemonPlan().Records(), []string{"w1"})}
	id, plan, warns, r := RestorePlan(context.Background(), f, "default")
	if r.Name() != "" {
		t.Fatalf("RestorePlan: %s %s", r.Name(), r.Message())
	}
	want := []PlanEntry{
		{Order: 1, AppID: "org.gnome.TextEditor.desktop", Action: "launch", Method: "exec", Command: "gnome-text-editor file:///a%20b.txt",
			Monitor: "HDMI-1", Rect: [4]int32{50, 60, 800, 600}, Workspace: 1, State: []string{"maximized"}, Documents: []string{"/a b.txt"}},
		{Order: 2, AppID: "missing.desktop", Action: "skip", Reason: "no .desktop file", Workspace: -1, State: []string{}, Documents: []string{}},
	}
	if id != "p1" || !reflect.DeepEqual(plan, want) || !reflect.DeepEqual(warns, []string{"w1"}) {
		t.Errorf("got %q %+v %q", id, plan, warns)
	}
	if f.method != "io.github.bakiatmaca.Preppy1.RestorePlanProfile" || !reflect.DeepEqual(f.args, []any{"default"}) {
		t.Errorf("call %s %v", f.method, f.args)
	}
}

func TestRestoreRunRoundTrip(t *testing.T) {
	rs := []restore.Result{{Order: 1, AppID: "a.desktop", Status: restore.StatusPartial, Detail: "position"}}
	f := &recordingCaller{body: wire(t, restore.ResultRecords(rs), []string{})}
	got, warns, r := RestoreRun(context.Background(), f, "p1")
	if r.Name() != "" {
		t.Fatalf("RestoreRun: %s", r.Name())
	}
	if want := []RunResult{{Order: 1, AppID: "a.desktop", Status: "partial", Detail: "position"}}; !reflect.DeepEqual(got, want) || len(warns) != 0 {
		t.Errorf("got %+v %q", got, warns)
	}
	if f.method != "io.github.bakiatmaca.Preppy1.RestoreRun" || !reflect.DeepEqual(f.args, []any{"p1"}) {
		t.Errorf("call %s %v", f.method, f.args)
	}
}

// A record without a required key, or with a wrong type, is DaemonFailed;
// an unknown key is ignored (docs/protocol.md §3.2).
func TestRestorePlanStrictRecords(t *testing.T) {
	recs := daemonPlan().Records()
	recs[0]["future_key"] = dbus.MakeVariant(true)
	if _, _, _, r := RestorePlan(context.Background(), &recordingCaller{body: wire(t, "p", recs, []string{})}, "default"); r.Name() != "" {
		t.Errorf("unknown key: %s %s", r.Name(), r.Message())
	}
	for _, c := range []struct{ key, want string }{{"monitor", "no monitor"}, {"rect", "no rect"}} {
		recs := daemonPlan().Records()
		delete(recs[1], c.key)
		_, _, _, r := RestorePlan(context.Background(), &recordingCaller{body: wire(t, "p", recs, []string{})}, "default")
		if r.Name() != "DaemonFailed" || !strings.Contains(r.Message(), "record 2: "+c.want) {
			t.Errorf("missing %s: %s %q", c.key, r.Name(), r.Message())
		}
	}
	recs = daemonPlan().Records()
	recs[0]["workspace"] = dbus.MakeVariant(uint32(1))
	if _, _, _, r := RestorePlan(context.Background(), &recordingCaller{body: wire(t, "p", recs, []string{})}, "default"); r.Name() != "DaemonFailed" || !strings.Contains(r.Message(), "workspace type u") {
		t.Errorf("wrong type: %s %q", r.Name(), r.Message())
	}
	if _, _, _, r := RestorePlan(context.Background(), &recordingCaller{body: []any{"x"}}, "default"); r.Name() != "DaemonFailed" {
		t.Errorf("malformed reply: %s", r.Name())
	}
}

// Daemon results come back with their own exit codes (17–20, 5, 6, 13).
func TestRestoreDaemonResults(t *testing.T) {
	cases := []struct {
		result string
		code   int
	}{{"RecordingMissing", 17}, {"RecordingInvalid", 18}, {"PlanStale", 19}, {"RestoreActive", 20}, {"ShellRestarted", 5}, {"ShellNotRunning", 6},
		// A recording is open (specs/autostart-profile FR-1113, AC-1113).
		{"RecordingActive", 13}}
	for _, c := range cases {
		_, _, _, r := RestorePlan(context.Background(), &recordingCaller{err: daemonErr(c.result, "d")}, "default")
		if r.Name() != c.result || r.ExitCode() != c.code {
			t.Errorf("RestorePlan %s: %s/%d", c.result, r.Name(), r.ExitCode())
		}
		_, _, r = RestoreRun(context.Background(), &recordingCaller{err: daemonErr(c.result, "d")}, "p")
		if r.Name() != c.result || r.ExitCode() != c.code {
			t.Errorf("RestoreRun %s: %s/%d", c.result, r.Name(), r.ExitCode())
		}
	}
}

func TestRequireProfiles(t *testing.T) {
	for minor, want := range map[uint32]string{0: "DaemonIncompatible", 1: "DaemonIncompatible", 2: "DaemonIncompatible", 3: "DaemonIncompatible", 4: "", 5: ""} {
		if r := RequireProfiles(minor); r.Name() != want || (want != "" && r.ExitCode() != 7) {
			t.Errorf("minor %d: %s/%d", minor, r.Name(), r.ExitCode())
		}
	}
}

func TestRunTimeout(t *testing.T) {
	plan := []PlanEntry{{Action: "launch"}, {Action: "skip"}, {Action: "launch"}, {Action: "already_open"}}
	if got := RunTimeout(plan); got != 90*time.Second {
		t.Errorf("RunTimeout = %v, want 90s (2 × 30 s + 30 s)", got)
	}
	if got := RunTimeout(nil); got != 30*time.Second {
		t.Errorf("empty plan: %v", got)
	}
}
