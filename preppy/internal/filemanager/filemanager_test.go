// SPDX-License-Identifier: GPL-2.0-or-later

package filemanager

import (
	"bytes"
	"context"
	"encoding/binary"
	"reflect"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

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
		t.Fatal(err)
	}
	out, err := dbus.DecodeMessage(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return out.Body
}

type fakeCaller struct {
	body  []any
	err   error
	calls []string
	flags []dbus.Flags
	args  [][]any
}

func (f *fakeCaller) Call(_ context.Context, dest string, path dbus.ObjectPath, method string, flags dbus.Flags, args ...any) ([]any, error) {
	f.calls = append(f.calls, dest+" "+string(path)+" "+method)
	f.flags = append(f.flags, flags)
	f.args = append(f.args, args)
	return f.body, f.err
}

// AC-218a: the property is read with Properties.Get, without activating
// Nautilus (NoAutoStart).
func TestLocations(t *testing.T) {
	v := map[string][]string{"/org/gnome/Nautilus/window/1": {"file:///home/u/Documents"}}
	f := &fakeCaller{body: roundTrip(t, dbus.MakeVariant(v))}
	got, warn := Locations(context.Background(), f)
	if !reflect.DeepEqual(got, v) || warn != "" {
		t.Errorf("Locations = %v, %q", got, warn)
	}
	if len(f.calls) != 1 || f.calls[0] != "org.freedesktop.FileManager1 /org/freedesktop/FileManager1 org.freedesktop.DBus.Properties.Get" {
		t.Errorf("calls = %q", f.calls)
	}
	if f.flags[0]&dbus.FlagNoAutoStart == 0 {
		t.Error("call may activate Nautilus: FlagNoAutoStart not set")
	}
	if !reflect.DeepEqual(f.args[0], []any{"org.freedesktop.FileManager1", "OpenWindowsWithLocations"}) {
		t.Errorf("args = %v", f.args[0])
	}
}

// AC-218b: errors and malformed replies give nil and a warning.
func TestLocationsFailure(t *testing.T) {
	cases := map[string]*fakeCaller{
		"no owner":   {err: dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown", Body: []any{"x"}}},
		"no prop":    {err: dbus.Error{Name: "org.freedesktop.DBus.Error.InvalidArgs", Body: []any{"No such property"}}},
		"wrong type": {body: roundTrip(t, dbus.MakeVariant("x"))},
		"empty":      {body: nil},
	}
	for name, f := range cases {
		got, warn := Locations(context.Background(), f)
		if got != nil || !strings.HasPrefix(warn, "Could not read Files locations") {
			t.Errorf("%s: Locations = %v, %q", name, got, warn)
		}
	}
}

func TestIsNautilus(t *testing.T) {
	for _, c := range []struct {
		app, gtk string
		want     bool
	}{
		{"org.gnome.Nautilus.desktop", "", true},
		{"", "org.gnome.Nautilus", true},
		{"org.gnome.NautilusPreviewer.desktop", "org.gnome.NautilusPreviewer", false},
		{"", "", false},
	} {
		if got := IsNautilus(c.app, c.gtk); got != c.want {
			t.Errorf("IsNautilus(%q, %q) = %v", c.app, c.gtk, got)
		}
	}
}
