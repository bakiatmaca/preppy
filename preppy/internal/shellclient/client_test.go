// SPDX-License-Identifier: GPL-2.0-or-later

package shellclient

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
)

// call is one call recorded by fakeCaller.
type call struct {
	path   dbus.ObjectPath
	method string
	args   []any
}

// fakeCaller records calls and answers each method with a fixed reply.
type fakeCaller struct {
	calls   []call
	replies map[string]reply
}

type reply struct {
	body []any
	err  error
}

func (f *fakeCaller) Call(_ context.Context, path dbus.ObjectPath, method string, args ...any) ([]any, error) {
	f.calls = append(f.calls, call{path, method, args})
	r, ok := f.replies[method]
	if !ok {
		return nil, fmt.Errorf("fake: no reply for %s", method)
	}
	return r.body, r.err
}

func fake(method string, r reply) (*Client, *fakeCaller) {
	f := &fakeCaller{replies: map[string]reply{method: r}}
	return NewWithCaller(f), f
}

// wire sends body through a real D-Bus message encode/decode, so the values
// have the shape godbus delivers from the bus (structs as []any).
func wire(t *testing.T, body ...any) []any {
	t.Helper()
	msg := &dbus.Message{
		Type: dbus.TypeMethodReply,
		Headers: map[dbus.HeaderField]dbus.Variant{
			dbus.FieldReplySerial: dbus.MakeVariant(uint32(1)),
		},
		Body: body,
	}
	if len(body) > 0 {
		msg.Headers[dbus.FieldSignature] = dbus.MakeVariant(dbus.SignatureOf(body...))
	}
	var buf bytes.Buffer
	if err := msg.EncodeTo(&buf, binary.LittleEndian); err != nil {
		t.Fatalf("test setup: encode: %v", err)
	}
	out, err := dbus.DecodeMessage(&buf)
	if err != nil {
		t.Fatalf("test setup: decode: %v", err)
	}
	return out.Body
}

const (
	propGet = "org.freedesktop.DBus.Properties.Get"
	getWins = "org.gnome.Shell.Extensions.Preppy1.GetWindows"
	getInfo = "org.gnome.Shell.Extensions.GetExtensionInfo"
)

func dbusErr(name, msg string) error { return dbus.Error{Name: name, Body: []any{msg}} }

func expectCall(t *testing.T, f *fakeCaller, want call) {
	t.Helper()
	if len(f.calls) != 1 {
		t.Fatalf("got %d calls, want 1: %+v", len(f.calls), f.calls)
	}
	if !reflect.DeepEqual(f.calls[0], want) {
		t.Fatalf("call = %+v, want %+v", f.calls[0], want)
	}
}

func expectErr(t *testing.T, got *extproto.CallError, name string, msgParts ...string) {
	t.Helper()
	if got == nil {
		t.Fatalf("error = nil, want %s", name)
	}
	if got.Name != name {
		t.Fatalf("error name = %q, want %q (message %q)", got.Name, name, got.Message)
	}
	for _, p := range msgParts {
		if !strings.Contains(got.Message, p) {
			t.Errorf("error message %q does not contain %q", got.Message, p)
		}
	}
}

// ---- Version ----

func TestVersionCall(t *testing.T) {
	cl, f := fake(propGet, reply{body: wire(t, dbus.MakeVariant(uint32(7)))})
	v, err := cl.Version(context.Background())
	if err != nil || v != 7 {
		t.Fatalf("Version() = %d, %v; want 7, nil", v, err)
	}
	expectCall(t, f, call{
		path:   "/org/gnome/Shell/Extensions/Preppy",
		method: propGet,
		args:   []any{"org.gnome.Shell.Extensions.Preppy1", "Version"},
	})
}

func TestVersionBadReply(t *testing.T) {
	cases := map[string][]any{
		"no body":         nil,
		"int32 in v":      wire(t, dbus.MakeVariant(int32(0))),
		"string in v":     wire(t, dbus.MakeVariant("0")),
		"u not in v":      wire(t, uint32(0)),
		"two values":      wire(t, dbus.MakeVariant(uint32(0)), dbus.MakeVariant(uint32(1))),
		"nested variant":  wire(t, dbus.MakeVariant(dbus.MakeVariant(uint32(0)))),
		"uint64 in v":     wire(t, dbus.MakeVariant(uint64(0))),
		"zero dbus value": {dbus.Variant{}},
	}
	for desc, body := range cases {
		t.Run(desc, func(t *testing.T) {
			cl, _ := fake(propGet, reply{body: body})
			v, err := cl.Version(context.Background())
			expectErr(t, err, ErrNameBadReply, "Version")
			if v != 0 {
				t.Errorf("Version() = %d with an error, want 0", v)
			}
			r := extproto.Classify(extproto.Input{Preppy1Err: err})
			if r.Name() != "ExtensionFailed" {
				t.Errorf("Classify: %q, want ExtensionFailed", r.Name())
			}
		})
	}
}

// D-Bus error replies keep their name and message, value or pointer.
func TestVersionDBusErrorKept(t *testing.T) {
	names := []string{
		"org.freedesktop.DBus.Error.UnknownMethod",
		"org.freedesktop.DBus.Error.UnknownObject",
		"org.freedesktop.DBus.Error.UnknownInterface",
		"org.freedesktop.DBus.Error.AccessDenied",
		"org.freedesktop.DBus.Error.ServiceUnknown",
		"org.freedesktop.DBus.Error.NameHasNoOwner",
		"org.freedesktop.DBus.Error.Failed",
		"com.example.Weird",
	}
	for _, name := range names {
		for _, e := range []error{
			dbusErr(name, "PREPPY-TEST-MSG"),
			&dbus.Error{Name: name, Body: []any{"PREPPY-TEST-MSG"}},
			fmt.Errorf("wrapped: %w", dbusErr(name, "PREPPY-TEST-MSG")),
		} {
			cl, _ := fake(propGet, reply{err: e})
			_, err := cl.Version(context.Background())
			expectErr(t, err, name)
			if err.Message != "PREPPY-TEST-MSG" {
				t.Errorf("%s (%T): message = %q, want PREPPY-TEST-MSG", name, e, err.Message)
			}
		}
	}
	// An error reply with no body or a non-string first value has no message.
	for _, body := range [][]any{nil, {uint32(5)}} {
		cl, _ := fake(propGet, reply{err: dbus.Error{Name: "org.freedesktop.DBus.Error.Failed", Body: body}})
		_, err := cl.Version(context.Background())
		expectErr(t, err, "org.freedesktop.DBus.Error.Failed")
		if err.Message != "" {
			t.Errorf("body %v: message = %q, want empty", body, err.Message)
		}
	}
}

// A failure without an error reply (closed connection, ended context) is a
// call failure carrying the Go error text; Classify gives ExtensionFailed.
func TestVersionTransportError(t *testing.T) {
	for _, e := range []error{dbus.ErrClosed, context.DeadlineExceeded, errors.New("PREPPY-TEST-TRANSPORT")} {
		cl, _ := fake(propGet, reply{err: e})
		_, err := cl.Version(context.Background())
		expectErr(t, err, ErrNameCallFailed, e.Error())
		r := extproto.Classify(extproto.Input{Preppy1Err: err})
		if r.Name() != "ExtensionFailed" || !strings.Contains(r.Message(), e.Error()) {
			t.Errorf("%v: Classify = %q %q, want ExtensionFailed with the error text", e, r.Name(), r.Message())
		}
	}
}

// ---- GetWindows ----

type shellID struct {
	PID       uint32
	StartTime uint64
}

func sampleRecs() []map[string]dbus.Variant {
	return []map[string]dbus.Variant{
		{"id": dbus.MakeVariant("3312616035"), "pid": dbus.MakeVariant(uint32(46725))},
		{"id": dbus.MakeVariant("3312616036"), "frame_rect": dbus.MakeVariant(struct{ X, Y, W, H int32 }{1, 2, 3, 4})},
	}
}

func TestGetWindowsCall(t *testing.T) {
	cl, f := fake(getWins, reply{body: wire(t, shellID{64052, 1452566}, sampleRecs())})
	shell, recs, err := cl.GetWindows(context.Background())
	if err != nil {
		t.Fatalf("GetWindows: unexpected error %+v", err)
	}
	expectCall(t, f, call{path: "/org/gnome/Shell/Extensions/Preppy", method: getWins})
	if shell != (extproto.ShellID{PID: 64052, StartTime: 1452566}) {
		t.Errorf("shell = %+v, want {64052 1452566}", shell)
	}
	if len(recs) != 2 {
		t.Fatalf("got %d records, want 2", len(recs))
	}
	// Records are passed on raw: values as godbus decoded them, unknown keys kept.
	if got := recs[0]["id"].Value(); got != "3312616035" {
		t.Errorf("recs[0].id = %v", got)
	}
	if got := recs[1]["frame_rect"].Value(); !reflect.DeepEqual(got, []any{int32(1), int32(2), int32(3), int32(4)}) {
		t.Errorf("recs[1].frame_rect = %#v, want raw []any", got)
	}
}

func TestGetWindowsEmptyList(t *testing.T) {
	cl, _ := fake(getWins, reply{body: wire(t, shellID{1, 2}, []map[string]dbus.Variant{})})
	shell, recs, err := cl.GetWindows(context.Background())
	if err != nil || len(recs) != 0 || shell != (extproto.ShellID{PID: 1, StartTime: 2}) {
		t.Fatalf("GetWindows = %+v, %d records, %v; want {1 2}, 0, nil", shell, len(recs), err)
	}
}

func TestGetWindowsBadReply(t *testing.T) {
	recs := sampleRecs()
	cases := map[string][]any{
		"no body":    nil,
		"list only":  wire(t, recs),
		"shell only": wire(t, shellID{1, 2}),
		"(uu) shell": wire(t, struct{ A, B uint32 }{1, 2}, recs),
		"(tu) shell": wire(t, struct {
			A uint64
			B uint32
		}{1, 2}, recs),
		"(utu) shell": wire(t, struct {
			A uint32
			B uint64
			C uint32
		}{1, 2, 3}, recs),
		"swapped":      wire(t, recs, shellID{1, 2}),
		"a{ss} list":   wire(t, shellID{1, 2}, []map[string]string{{"id": "1"}}),
		"a{sv} single": wire(t, shellID{1, 2}, recs[0]),
		"extra value":  wire(t, shellID{1, 2}, recs, uint32(0)),
		"wrapped in a struct": wire(t, struct {
			S shellID
			W []map[string]dbus.Variant
		}{shellID{1, 2}, recs}),
	}
	for desc, body := range cases {
		t.Run(desc, func(t *testing.T) {
			cl, _ := fake(getWins, reply{body: body})
			shell, got, err := cl.GetWindows(context.Background())
			expectErr(t, err, ErrNameBadReply, "GetWindows")
			if got != nil || shell != (extproto.ShellID{}) {
				t.Errorf("data returned with an error: %+v, %d records", shell, len(got))
			}
		})
	}
}

func TestGetWindowsDBusError(t *testing.T) {
	cl, _ := fake(getWins, reply{err: dbusErr("org.freedesktop.DBus.Error.AccessDenied", "caller not allowed")})
	_, recs, err := cl.GetWindows(context.Background())
	expectErr(t, err, "org.freedesktop.DBus.Error.AccessDenied", "caller not allowed")
	if recs != nil {
		t.Errorf("records returned with an error")
	}
}

// ---- GetExtensionInfo ----

func TestExtensionInfoCall(t *testing.T) {
	info := map[string]dbus.Variant{"state": dbus.MakeVariant(2.0), "enabled": dbus.MakeVariant(true)}
	cl, f := fake(getInfo, reply{body: wire(t, info)})
	got, err := cl.ExtensionInfo(context.Background())
	if err != nil {
		t.Fatalf("ExtensionInfo: unexpected error %+v", err)
	}
	expectCall(t, f, call{path: "/org/gnome/Shell", method: getInfo, args: []any{"preppy@bakiatmaca.github.io"}})
	if got["state"].Value() != 2.0 || len(got) != 2 {
		t.Errorf("info = %v", got)
	}
}

// An unknown uuid gives an empty a{sv}: not an error (§5.3).
func TestExtensionInfoEmpty(t *testing.T) {
	cl, _ := fake(getInfo, reply{body: wire(t, map[string]dbus.Variant{})})
	got, err := cl.ExtensionInfo(context.Background())
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("ExtensionInfo = %v, %+v; want empty map, nil", got, err)
	}
}

func TestExtensionInfoBadReply(t *testing.T) {
	cases := map[string][]any{
		"no body":  nil,
		"a{ss}":    wire(t, map[string]string{"state": "2"}),
		"two maps": wire(t, map[string]dbus.Variant{}, map[string]dbus.Variant{}),
		"v":        wire(t, dbus.MakeVariant(map[string]dbus.Variant{})),
		"aa{sv}":   wire(t, []map[string]dbus.Variant{{}}),
		"plain d":  wire(t, 2.0),
	}
	for desc, body := range cases {
		cl, _ := fake(getInfo, reply{body: body})
		got, err := cl.ExtensionInfo(context.Background())
		expectErr(t, err, ErrNameBadReply, "GetExtensionInfo")
		if got != nil {
			t.Errorf("%s: info returned with an error: %v", desc, got)
		}
	}
}

// FillExtInfo always sets ExtInfoErr when the query fails, so Classify never
// takes a failed query for "not installed" (§5.3), and leaves ExtInfo nil then.
func TestFillExtInfo(t *testing.T) {
	missing := &extproto.CallError{Name: "org.freedesktop.DBus.Error.UnknownMethod", Message: "No such interface"}
	cases := []struct {
		desc     string
		r        reply
		wantName string
		wantMsg  []string
	}{
		{"INACTIVE", reply{body: wire(t, map[string]dbus.Variant{"state": dbus.MakeVariant(2.0)})}, "ExtensionMissing", nil},
		{"unknown uuid", reply{body: wire(t, map[string]dbus.Variant{})}, "ExtensionMissing", nil},
		{"ACTIVE", reply{body: wire(t, map[string]dbus.Variant{"state": dbus.MakeVariant(1.0)})}, "ExtensionIncompatible", nil},
		{"query Failed", reply{err: dbusErr("org.freedesktop.DBus.Error.Failed", "PREPPY-TEST-QUERY-ERROR")},
			"ExtensionFailed", []string{"org.freedesktop.DBus.Error.Failed", "PREPPY-TEST-QUERY-ERROR"}},
		{"query ServiceUnknown", reply{err: dbusErr("org.freedesktop.DBus.Error.ServiceUnknown", "gone")}, "ShellNotRunning", nil},
		{"bad reply", reply{body: wire(t, map[string]string{"state": "2"})}, "ExtensionFailed", []string{ErrNameBadReply}},
		{"no body", reply{}, "ExtensionFailed", []string{ErrNameBadReply}},
		{"transport", reply{err: dbus.ErrClosed}, "ExtensionFailed", []string{ErrNameCallFailed}},
	}
	for _, c := range cases {
		t.Run(c.desc, func(t *testing.T) {
			cl, f := fake(getInfo, c.r)
			in := extproto.Input{
				Preppy1Err: missing,
				// Stale values must not survive.
				ExtInfo:    map[string]dbus.Variant{"state": dbus.MakeVariant(3.0)},
				ExtInfoErr: &extproto.CallError{Name: "stale"},
			}
			cl.FillExtInfo(context.Background(), &in)
			if len(f.calls) != 1 || f.calls[0].method != getInfo {
				t.Fatalf("calls = %+v, want one GetExtensionInfo", f.calls)
			}
			failed := c.r.err != nil || c.wantName == "ExtensionFailed"
			if failed && (in.ExtInfoErr == nil || in.ExtInfo != nil) {
				t.Errorf("failed query: ExtInfoErr = %+v, ExtInfo = %v; want error set, info nil", in.ExtInfoErr, in.ExtInfo)
			}
			if !failed && (in.ExtInfoErr != nil || in.ExtInfo == nil) {
				t.Errorf("good query: ExtInfoErr = %+v, ExtInfo = %v; want nil error, info set", in.ExtInfoErr, in.ExtInfo)
			}
			r := extproto.Classify(in)
			if r.Name() != c.wantName {
				t.Fatalf("Classify = %q (%s), want %q", r.Name(), r.Message(), c.wantName)
			}
			for _, p := range c.wantMsg {
				if !strings.Contains(r.Message(), p) {
					t.Errorf("message %q does not contain %q", r.Message(), p)
				}
			}
		})
	}
}

// ---- PlaceWindow ----

const placeWin = "org.gnome.Shell.Extensions.Preppy1.PlaceWindow"

func TestPlaceWindowCall(t *testing.T) {
	cl, f := fake(placeWin, reply{body: wire(t, []string{"maximized"})})
	placement := map[string]dbus.Variant{"workspace": dbus.MakeVariant(int32(1))}
	na, err := cl.PlaceWindow(context.Background(), extproto.ShellID{PID: 64052, StartTime: 1452566}, "3312616035", placement)
	if err != nil {
		t.Fatalf("PlaceWindow: %+v", err)
	}
	expectCall(t, f, call{path: "/org/gnome/Shell/Extensions/Preppy", method: placeWin,
		args: []any{shellArg{64052, 1452566}, "3312616035", placement}})
	if got := dbus.SignatureOf(f.calls[0].args...).String(); got != "(ut)sa{sv}" {
		t.Errorf("argument signature %s, want (ut)sa{sv}", got)
	}
	if !reflect.DeepEqual(na, []string{"maximized"}) {
		t.Errorf("not_applied = %v", na)
	}
}

func TestPlaceWindowErrors(t *testing.T) {
	cl, _ := fake(placeWin, reply{err: dbusErr("org.gnome.Shell.Extensions.Preppy1.Error.ShellChanged", "other shell")})
	_, err := cl.PlaceWindow(context.Background(), extproto.ShellID{}, "1", nil)
	expectErr(t, err, "org.gnome.Shell.Extensions.Preppy1.Error.ShellChanged", "other shell")

	cl, _ = fake(placeWin, reply{body: wire(t, "x")})
	_, err = cl.PlaceWindow(context.Background(), extproto.ShellID{}, "1", nil)
	expectErr(t, err, ErrNameBadReply, `"s"`, `"as"`)
}
