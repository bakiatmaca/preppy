// SPDX-License-Identifier: GPL-2.0-or-later

package display

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

type spec struct{ Connector, Vendor, Product, Serial string }
type mode struct {
	ID        string
	W, H      int32
	Refresh   float64
	Preferred float64
	Scales    []float64
	Props     map[string]dbus.Variant
}
type mon struct {
	Spec  spec
	Modes []mode
	Props map[string]dbus.Variant
}
type lmon struct {
	X, Y      int32
	Scale     float64
	Transform uint32
	Primary   bool
	Monitors  []spec
	Props     map[string]dbus.Variant
}

// roundTrip encodes body as a method reply and decodes it, as the daemon
// receives it from the bus.
func roundTrip(t *testing.T, body ...any) []any {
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
		t.Fatalf("encode: %v", err)
	}
	out, err := dbus.DecodeMessage(&buf)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out.Body
}

type fakeCaller struct {
	body  []any
	err   error
	calls []string
	flags []dbus.Flags
}

func (f *fakeCaller) Call(_ context.Context, dest string, path dbus.ObjectPath, method string, flags dbus.Flags, _ ...any) ([]any, error) {
	f.calls = append(f.calls, dest+" "+string(path)+" "+method)
	f.flags = append(f.flags, flags)
	return f.body, f.err
}

func state(t *testing.T, mons ...mon) []any {
	return stateWith(t, mons, []lmon{}, map[string]dbus.Variant{})
}

func stateWith(t *testing.T, mons []mon, lmons []lmon, props map[string]dbus.Variant) []any {
	if mons == nil {
		mons = []mon{}
	}
	return roundTrip(t, uint32(7), mons, lmons, props)
}

// monitorOf has two modes; the 1920x1080 one is current.
func monitorOf(connector, vendor, product, serial string) mon {
	cur := map[string]dbus.Variant{"is-current": dbus.MakeVariant(true), "is-preferred": dbus.MakeVariant(true)}
	return mon{
		Spec: spec{connector, vendor, product, serial},
		Modes: []mode{
			{"1280x800@60", 1280, 800, 60, 1, []float64{1}, map[string]dbus.Variant{}},
			{"1920x1080@60", 1920, 1080, 60, 1, []float64{1, 1.25}, cur},
		},
		Props: map[string]dbus.Variant{"display-name": dbus.MakeVariant("x")},
	}
}

func id(connector, vendor, product, serial string) record.MonitorID {
	return record.MonitorID{Connector: connector, Vendor: vendor, Product: product, Serial: serial}
}

// FR-208: connector, vendor, product and serial of every monitor, sorted by
// connector (so the recording does not depend on mutter's list order).
func TestMonitors(t *testing.T) {
	f := &fakeCaller{body: state(t,
		monitorOf("Virtual-2", "RHT", "QEMU Monitor", ""),
		monitorOf("Virtual-1", "RHT", "QEMU Monitor", "0x00000000"),
	)}
	got, warn := Monitors(context.Background(), f)
	want := []record.Monitor{
		{MonitorID: id("Virtual-1", "RHT", "QEMU Monitor", "0x00000000")},
		{MonitorID: id("Virtual-2", "RHT", "QEMU Monitor", "")},
	}
	if !reflect.DeepEqual(got, want) || warn != "" {
		t.Errorf("Monitors = %+v, %q; want %+v, \"\"", got, warn, want)
	}
	if len(f.calls) != 1 || f.calls[0] != "org.gnome.Mutter.DisplayConfig /org/gnome/Mutter/DisplayConfig org.gnome.Mutter.DisplayConfig.GetCurrentState" {
		t.Errorf("calls = %q", f.calls)
	}
}

// No monitor at all is a known, empty topology, not "absent".
func TestMonitorsNone(t *testing.T) {
	got, warn := Monitors(context.Background(), &fakeCaller{body: state(t)})
	if got == nil || len(got) != 0 || warn != "" {
		t.Errorf("Monitors(none) = %#v, %q; want empty non-nil, no warning", got, warn)
	}
}

// AC-208: an error or a malformed reply gives nil ("absent") and a warning that
// names the cause; nothing panics.
func TestMonitorsFailure(t *testing.T) {
	cases := map[string]*fakeCaller{
		"bus error":  {err: dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown", Body: []any{"no mutter"}}},
		"other err":  {err: errors.New("boom")},
		"empty body": {body: nil},
		"wrong type": {body: roundTrip(t, "x")},
	}
	for name, f := range cases {
		got, warn := Monitors(context.Background(), f)
		if got != nil || !strings.HasPrefix(warn, "Could not read monitor information") {
			t.Errorf("%s: Monitors = %+v, %q", name, got, warn)
		}
	}
	_, warn := Monitors(context.Background(), cases["bus error"])
	if !strings.Contains(warn, "ServiceUnknown") {
		t.Errorf("warning %q does not name the D-Bus error", warn)
	}
}

// AC-219: a logical monitor at (0,0), scale 1.25, primary, Virtual-1
// 1920x1080 → x 0, y 0, scale 1.25, primary, logical size 1536x864.
// A monitor in no logical monitor (disabled) has no Logical ("absent").
func TestMonitorsLogical(t *testing.T) {
	f := &fakeCaller{body: stateWith(t,
		[]mon{monitorOf("Virtual-2", "RHT", "QEMU Monitor", ""), monitorOf("Virtual-1", "RHT", "QEMU Monitor", "0x00000000")},
		[]lmon{{0, 0, 1.25, 0, true, []spec{{"Virtual-1", "RHT", "QEMU Monitor", "0x00000000"}}, map[string]dbus.Variant{}}},
		map[string]dbus.Variant{"layout-mode": dbus.MakeVariant(uint32(1))},
	)}
	got, warn := Monitors(context.Background(), f)
	want := []record.Monitor{
		{MonitorID: id("Virtual-1", "RHT", "QEMU Monitor", "0x00000000"),
			Logical: &record.Logical{X: 0, Y: 0, Width: 1536, Height: 864, Scale: 1.25, Transform: 0, Primary: true}},
		{MonitorID: id("Virtual-2", "RHT", "QEMU Monitor", "")},
	}
	if !reflect.DeepEqual(got, want) || warn != "" {
		t.Errorf("Monitors = %+v, %q; want %+v", got, warn, want)
	}
}

// Second monitor to the right, rotated 90°: width and height swap. In the
// physical layout (layout-mode 2) the size is not divided by the scale.
// Mirrored monitors share one logical monitor. A monitor without a current
// mode has no Logical.
func TestMonitorsLayout(t *testing.T) {
	noCur := monitorOf("DP-3", "", "", "")
	for i := range noCur.Modes {
		noCur.Modes[i].Props = map[string]dbus.Variant{}
	}
	mons := []mon{monitorOf("DP-1", "", "", ""), monitorOf("DP-2", "", "", ""), monitorOf("HDMI-1", "", "", ""), noCur}
	lmons := []lmon{
		{0, 0, 2, 0, true, []spec{{"DP-1", "", "", ""}, {"HDMI-1", "", "", ""}}, map[string]dbus.Variant{}},
		{960, 0, 2, 1, false, []spec{{"DP-2", "", "", ""}}, map[string]dbus.Variant{}},
		{0, 0, 1, 0, false, []spec{{"DP-3", "", "", ""}}, map[string]dbus.Variant{}},
	}
	got, _ := Monitors(context.Background(), &fakeCaller{body: stateWith(t, mons, lmons, map[string]dbus.Variant{})})
	want := map[string]*record.Logical{
		"DP-1":   {X: 0, Y: 0, Width: 960, Height: 540, Scale: 2, Primary: true},
		"HDMI-1": {X: 0, Y: 0, Width: 960, Height: 540, Scale: 2, Primary: true},
		"DP-2":   {X: 960, Y: 0, Width: 540, Height: 960, Scale: 2, Transform: 1},
		"DP-3":   nil,
	}
	for _, m := range got {
		if !reflect.DeepEqual(m.Logical, want[m.Connector]) {
			t.Errorf("%s: Logical = %+v, want %+v", m.Connector, m.Logical, want[m.Connector])
		}
	}

	phys := map[string]dbus.Variant{"layout-mode": dbus.MakeVariant(uint32(2))}
	got, _ = Monitors(context.Background(), &fakeCaller{body: stateWith(t, mons[:1], lmons[:1], phys)})
	if l := got[0].Logical; l == nil || l.Width != 1920 || l.Height != 1080 {
		t.Errorf("physical layout: Logical = %+v, want 1920x1080", l)
	}
}
