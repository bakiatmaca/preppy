// SPDX-License-Identifier: GPL-2.0-or-later

package extproto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

// requiredV0 is the v1.0 (minor 0) row of docs/protocol.md §2.3.
var requiredV0 = []string{
	"id", "stable_sequence", "pid", "app_id", "gtk_application_id",
	"sandboxed_app_id", "wm_class", "window_type", "transient_for",
	"client_type", "frame_rect", "monitor", "workspace", "on_all_workspaces",
	"maximize_flags", "fullscreen", "minimized", "above", "stacking_index",
	"has_focus",
}

type rect4 struct{ X, Y, W, H int32 }
type mon4 struct{ Connector, Vendor, Product, Serial string }

// rec is a window record before it goes over the wire.
type rec map[string]any

// editorRec is the first record of docs/protocol.md §2.5.
func editorRec() rec {
	return rec{
		"id":                 "3312616035",
		"stable_sequence":    uint32(3),
		"pid":                uint32(46725),
		"app_id":             "org.gnome.TextEditor.desktop",
		"gtk_application_id": "org.gnome.TextEditor",
		"sandboxed_app_id":   "",
		"wm_class":           "org.gnome.TextEditor",
		"window_type":        "NORMAL",
		"transient_for":      "",
		"client_type":        "WAYLAND",
		"frame_rect":         rect4{0, 32, 1536, 832},
		"monitor":            mon4{"Virtual-1", "RHT", "QEMU Monitor", "0x00000000"},
		"workspace":          int32(0),
		"on_all_workspaces":  false,
		"maximize_flags":     uint32(3),
		"fullscreen":         false,
		"minimized":          false,
		"above":              false,
		"stacking_index":     uint32(0),
		"has_focus":          false,
	}
}

// dialogRec is the second record of docs/protocol.md §2.5.
func dialogRec() rec {
	r := editorRec()
	r["id"] = "3312616036"
	r["stable_sequence"] = uint32(4)
	r["pid"] = uint32(47753)
	r["gtk_application_id"] = ""
	r["wm_class"] = "org.gnome.Nautilus"
	r["window_type"] = "MODAL_DIALOG"
	r["transient_for"] = "3312616035"
	r["frame_rect"] = rect4{428, 190, 890, 550}
	r["maximize_flags"] = uint32(0)
	r["stacking_index"] = uint32(1)
	r["has_focus"] = true
	return r
}

func (r rec) with(key string, v any) rec {
	c := rec{}
	for k, x := range r {
		c[k] = x
	}
	c[key] = v
	return c
}

func (r rec) without(key string) rec {
	c := r.with(key, nil)
	delete(c, key)
	return c
}

// wire sends the records through a real D-Bus message encode/decode, so the
// variants have the shape godbus delivers from the bus (structs as []any).
func wire(t *testing.T, recs ...rec) []map[string]dbus.Variant {
	t.Helper()
	in := make([]map[string]dbus.Variant, len(recs))
	for i, r := range recs {
		in[i] = map[string]dbus.Variant{}
		for k, v := range r {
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
		t.Fatalf("test setup: encode: %v", err)
	}
	out, err := dbus.DecodeMessage(&buf)
	if err != nil {
		t.Fatalf("test setup: decode: %v", err)
	}
	recsOut, ok := out.Body[0].([]map[string]dbus.Variant)
	if !ok {
		t.Fatalf("test setup: decoded body is %T", out.Body[0])
	}
	return recsOut
}

// parseOne parses a single record and fails the test unless it yields exactly
// one window.
func parseOne(t *testing.T, minor uint32, r rec) Window {
	t.Helper()
	ws, err := ParseWindows(minor, wire(t, r))
	if err != nil {
		t.Fatalf("ParseWindows: unexpected error: %v", err)
	}
	if len(ws) != 1 {
		t.Fatalf("ParseWindows: got %d windows, want 1", len(ws))
	}
	return ws[0]
}

// view is a Window seen only through its exported API, so tests do not depend
// on its unexported fields. A "absent" value is recorded as its zero value with
// ok false (comma-ok: the value is meaningless then).
type view struct {
	ID                 string
	StableSequence     uint32
	PID                uint32
	PIDOK              bool
	AppID              string
	AppIDOK            bool
	GtkApplicationID   string
	GtkApplicationIDOK bool
	SandboxedAppID     string
	SandboxedAppIDOK   bool
	WMClass            string
	WMClassOK          bool
	WindowType         WindowType
	TransientFor       string
	TransientForOK     bool
	ClientType         ClientType
	FrameRect          Rect
	Monitor            Monitor
	MonitorOK          bool
	Workspace          int32
	WorkspaceOK        bool
	OnAllWorkspaces    bool
	MaximizeFlags      MaximizeFlags
	Fullscreen         bool
	Minimized          bool
	Above              bool
	StackingIndex      uint32
	HasFocus           bool
}

func keep[T any](v T, ok bool) (T, bool) {
	if !ok {
		var zero T
		return zero, false
	}
	return v, true
}

func viewOf(w Window) view {
	v := view{
		ID: w.ID, StableSequence: w.StableSequence, WindowType: w.WindowType,
		ClientType: w.ClientType, FrameRect: w.FrameRect, OnAllWorkspaces: w.OnAllWorkspaces,
		MaximizeFlags: w.MaximizeFlags, Fullscreen: w.Fullscreen, Minimized: w.Minimized,
		Above: w.Above, StackingIndex: w.StackingIndex, HasFocus: w.HasFocus,
	}
	v.PID, v.PIDOK = keep(w.PID())
	v.AppID, v.AppIDOK = keep(w.AppID())
	v.GtkApplicationID, v.GtkApplicationIDOK = keep(w.GtkApplicationID())
	v.SandboxedAppID, v.SandboxedAppIDOK = keep(w.SandboxedAppID())
	v.WMClass, v.WMClassOK = keep(w.WMClass())
	v.TransientFor, v.TransientForOK = keep(w.TransientFor())
	v.Workspace, v.WorkspaceOK = keep(w.Workspace())
	v.Monitor, v.MonitorOK = keep(w.Monitor())
	return v
}

func sorted(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

func TestWindowsRequiredKeysMinor0(t *testing.T) {
	got := RequiredKeys(0)
	if len(got) != 20 {
		t.Fatalf("RequiredKeys(0) has %d keys, want 20: %q", len(got), got)
	}
	if !slices.Equal(sorted(got), sorted(requiredV0)) {
		t.Fatalf("RequiredKeys(0) = %q, want %q", sorted(got), sorted(requiredV0))
	}
}

func TestWindowsRequiredKeysMinor1SameAsMinor0(t *testing.T) {
	if got := sorted(RequiredKeys(1)); !slices.Equal(got, sorted(requiredV0)) {
		t.Fatalf("RequiredKeys(1) = %q, want the minor 0 row %q", got, sorted(requiredV0))
	}
}

func TestWindowsRequiredKeysMinor2AddsObjectPath(t *testing.T) {
	want := sorted(append(slices.Clone(requiredV0), "gtk_window_object_path"))
	if got := sorted(RequiredKeys(2)); !slices.Equal(got, want) {
		t.Fatalf("RequiredKeys(2) = %q, want %q", got, want)
	}
}

func TestWindowsRequiredKeysHigherMinorUsesHighestKnownRow(t *testing.T) {
	want := sorted(RequiredKeys(2))
	if len(want) != 21 {
		t.Fatalf("RequiredKeys(2) has %d keys, want 21", len(want))
	}
	for _, minor := range []uint32{3, 7, ^uint32(0)} {
		if got := sorted(RequiredKeys(minor)); !slices.Equal(got, want) {
			t.Errorf("RequiredKeys(%d) = %q, want highest known row %q", minor, got, want)
		}
	}
	// A record with exactly the known keys is accepted from a newer extension.
	w := parseOne(t, 7, editorRec().with("gtk_window_object_path", "/org/gnome/TextEditor/window/1"))
	if w.ID != "3312616035" {
		t.Errorf("minor 7: ID = %q, want %q", w.ID, "3312616035")
	}
}

func TestWindowsGtkWindowObjectPath(t *testing.T) {
	// Minor 2: required, carried; "" is the absent value.
	w := parseOne(t, 2, editorRec().with("gtk_window_object_path", "/org/gnome/Nautilus/window/3"))
	if p, ok := w.GtkWindowObjectPath(); !ok || p != "/org/gnome/Nautilus/window/3" {
		t.Errorf("minor 2: GtkWindowObjectPath() = %q, %v", p, ok)
	}
	w = parseOne(t, 2, editorRec().with("gtk_window_object_path", ""))
	if _, ok := w.GtkWindowObjectPath(); ok {
		t.Error(`minor 2, "": ok = true, want false`)
	}
	// Minor 2 without the key: the whole reply is rejected.
	if _, err := ParseWindows(2, wire(t, editorRec())); !errors.Is(err, ErrMissingKey) {
		t.Errorf("minor 2 without gtk_window_object_path: err = %v, want ErrMissingKey", err)
	}
	// Minor 2 with the wrong type.
	if _, err := ParseWindows(2, wire(t, editorRec().with("gtk_window_object_path", uint32(1)))); !errors.Is(err, ErrWrongType) {
		t.Errorf("minor 2, type u: err = %v, want ErrWrongType", err)
	}
	// Minor 1: not required, and not read even when sent.
	w = parseOne(t, 1, editorRec().with("gtk_window_object_path", "/org/gnome/Nautilus/window/3"))
	if _, ok := w.GtkWindowObjectPath(); ok {
		t.Error("minor 1: GtkWindowObjectPath() ok = true, want false")
	}
}

func TestWindowsParseSample(t *testing.T) {
	ws, err := ParseWindows(0, wire(t, editorRec(), dialogRec()))
	if err != nil {
		t.Fatalf("ParseWindows: unexpected error: %v", err)
	}
	want := []view{
		{
			ID: "3312616035", StableSequence: 3, PID: 46725, PIDOK: true,
			AppID: "org.gnome.TextEditor.desktop", AppIDOK: true,
			GtkApplicationID: "org.gnome.TextEditor", GtkApplicationIDOK: true,
			SandboxedAppIDOK: false, WMClass: "org.gnome.TextEditor", WMClassOK: true,
			WindowType: WindowTypeNormal, TransientForOK: false, ClientType: ClientTypeWayland,
			FrameRect: Rect{0, 32, 1536, 832},
			Monitor:   Monitor{"Virtual-1", "RHT", "QEMU Monitor", "0x00000000"}, MonitorOK: true,
			Workspace: 0, WorkspaceOK: true, OnAllWorkspaces: false,
			MaximizeFlags: MaximizeHorizontal | MaximizeVertical,
			StackingIndex: 0, HasFocus: false,
		},
		{
			ID: "3312616036", StableSequence: 4, PID: 47753, PIDOK: true,
			AppID: "org.gnome.TextEditor.desktop", AppIDOK: true,
			GtkApplicationIDOK: false,
			SandboxedAppIDOK:   false, WMClass: "org.gnome.Nautilus", WMClassOK: true,
			WindowType: WindowTypeModalDialog, TransientFor: "3312616035", TransientForOK: true,
			ClientType: ClientTypeWayland,
			FrameRect:  Rect{428, 190, 890, 550},
			Monitor:    Monitor{"Virtual-1", "RHT", "QEMU Monitor", "0x00000000"}, MonitorOK: true,
			Workspace: 0, WorkspaceOK: true, OnAllWorkspaces: false,
			MaximizeFlags: 0,
			StackingIndex: 1, HasFocus: true,
		},
	}
	if len(ws) != len(want) {
		t.Fatalf("ParseWindows: got %d windows, want %d", len(ws), len(want))
	}
	for i := range want {
		if got := viewOf(ws[i]); got != want[i] {
			t.Errorf("window %d =\n%+v\nwant\n%+v", i, got, want[i])
		}
	}
}

func TestWindowsParseBooleans(t *testing.T) {
	r := editorRec().with("on_all_workspaces", true).with("fullscreen", true).
		with("minimized", true).with("above", true).with("has_focus", true)
	w := parseOne(t, 0, r)
	if !w.OnAllWorkspaces || !w.Fullscreen || !w.Minimized || !w.Above || !w.HasFocus {
		t.Fatalf("booleans not carried: %+v", w)
	}
}

func TestWindowsMissingKey(t *testing.T) {
	for _, key := range requiredV0 {
		t.Run(key, func(t *testing.T) {
			ws, err := ParseWindows(0, wire(t, editorRec().without(key)))
			if !errors.Is(err, ErrMissingKey) {
				t.Fatalf("err = %v, want ErrMissingKey", err)
			}
			if errors.Is(err, ErrWrongType) {
				t.Errorf("err = %v also matches ErrWrongType", err)
			}
			if ws != nil {
				t.Errorf("got %d windows with an error, want none", len(ws))
			}
			msg := err.Error()
			if !strings.Contains(msg, key) {
				t.Errorf("error %q does not name key %q", msg, key)
			}
			if key != "id" && !strings.Contains(msg, "3312616035") {
				t.Errorf("error %q does not name record id 3312616035", msg)
			}
		})
	}
}

// wrongTypes gives, for each required key, values whose variant type differs
// from the table's (docs/protocol.md §2.3).
var wrongTypes = map[string][]any{
	"id":                 {uint64(3312616035), uint32(7)},
	"stable_sequence":    {uint64(3), int32(3), "3"},
	"pid":                {int32(46725), uint64(46725), "46725"},
	"app_id":             {uint32(7), dbus.ObjectPath("/a")},
	"gtk_application_id": {uint32(7), []string{"x"}},
	"sandboxed_app_id":   {uint32(7), false},
	"wm_class":           {uint32(7), []string{"a", "b"}},
	"window_type":        {uint32(0), int32(0)},
	"transient_for":      {uint64(3312616035), uint32(7)},
	"client_type":        {uint32(0), true},
	"frame_rect":         {struct{ X, Y, W, H uint32 }{0, 32, 1536, 832}, []int32{0, 32, 1536, 832}, struct{ X, Y, W int32 }{0, 32, 1536}, "x"},
	"monitor":            {struct{ A, B, C string }{"Virtual-1", "RHT", "QEMU"}, []string{"Virtual-1", "RHT", "QEMU", "0"}, "x"},
	"workspace":          {uint32(0), int64(0), "0"},
	"on_all_workspaces":  {uint32(0), "false"},
	"maximize_flags":     {int32(3), uint64(3), "3"},
	"fullscreen":         {uint32(1), "true"},
	"minimized":          {int32(0), "false"},
	"above":              {byte(0), "false"},
	"stacking_index":     {int32(0), uint64(0), "0"},
	"has_focus":          {uint32(1), "true"},
}

func TestWindowsWrongType(t *testing.T) {
	for _, key := range requiredV0 {
		vals := wrongTypes[key]
		if len(vals) == 0 {
			t.Fatalf("test table: no wrong-type value for %q", key)
		}
		for _, v := range vals {
			r := editorRec().with(key, v)
			t.Run(key+"/"+dbus.SignatureOf(v).String(), func(t *testing.T) {
				ws, err := ParseWindows(0, wire(t, r))
				if !errors.Is(err, ErrWrongType) {
					t.Fatalf("err = %v, want ErrWrongType", err)
				}
				if errors.Is(err, ErrMissingKey) {
					t.Errorf("err = %v also matches ErrMissingKey", err)
				}
				if ws != nil {
					t.Errorf("got %d windows with an error, want none", len(ws))
				}
				msg := err.Error()
				if !strings.Contains(msg, key) {
					t.Errorf("error %q does not name key %q", msg, key)
				}
				if key != "id" && !strings.Contains(msg, "3312616035") {
					t.Errorf("error %q does not name record id 3312616035", msg)
				}
			})
		}
	}
}

// An error in any record rejects the whole response: no partial data.
func TestWindowsErrorInLaterRecordRejectsAll(t *testing.T) {
	cases := []struct {
		name    string
		bad     rec
		wantErr error
		key     string
	}{
		{"missing", dialogRec().without("stacking_index"), ErrMissingKey, "stacking_index"},
		{"wrong type", dialogRec().with("pid", int32(1)), ErrWrongType, "pid"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ws, err := ParseWindows(0, wire(t, editorRec(), c.bad, editorRec().with("id", "9")))
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v, want %v", err, c.wantErr)
			}
			if ws != nil {
				t.Errorf("got %d windows with an error, want none", len(ws))
			}
			msg := err.Error()
			if !strings.Contains(msg, c.key) || !strings.Contains(msg, "3312616036") {
				t.Errorf("error %q does not name key %q and record id 3312616036", msg, c.key)
			}
		})
	}
}

func TestWindowsUnknownKeysIgnored(t *testing.T) {
	r := editorRec().with("future_key", uint32(5)).with("another_new", rect4{1, 2, 3, 4})
	w := parseOne(t, 0, r)
	want := parseOne(t, 0, editorRec())
	if viewOf(w) != viewOf(want) {
		t.Fatalf("unknown keys changed the result:\n%+v\nwant\n%+v", viewOf(w), viewOf(want))
	}
	if w.ID != "3312616035" || w.WindowType != WindowTypeNormal {
		t.Fatalf("unexpected window: %+v", w)
	}
}

// title and startup_id are outside the table (FR-104, FR-106): a record
// carrying them is accepted, and neither the field names nor any string held
// by Window (exported or not, nested included) carries them.
func TestWindowsTitleAndStartupIDNotCarried(t *testing.T) {
	r := editorRec().with("title", "secret.txt — Text Editor").with("startup_id", "gnome-shell/123")
	w := parseOne(t, 0, r)
	if w.ID != "3312616035" {
		t.Fatalf("ID = %q, want 3312616035", w.ID)
	}
	var walk func(path string, v reflect.Value)
	walk = func(path string, v reflect.Value) {
		switch v.Kind() {
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				f := v.Type().Field(i)
				name := strings.ToLower(f.Name)
				if strings.Contains(name, "title") || strings.Contains(name, "startup") {
					t.Errorf("Window has field %s.%s", path, f.Name)
				}
				walk(path+"."+f.Name, v.Field(i))
			}
		case reflect.String:
			// String() works on unexported fields, unlike Interface().
			if s := v.String(); strings.Contains(s, "secret.txt") || strings.Contains(s, "gnome-shell/123") {
				t.Errorf("%s holds %q", path, s)
			}
		}
	}
	walk("Window", reflect.ValueOf(w))
}

func TestWindowsAbsentValues(t *testing.T) {
	absent := editorRec().
		with("pid", uint32(0)).
		with("app_id", "").
		with("gtk_application_id", "").
		with("sandboxed_app_id", "").
		with("wm_class", "").
		with("transient_for", "").
		with("workspace", int32(-1)).
		with("monitor", mon4{"", "", "", ""})
	present := editorRec().
		with("sandboxed_app_id", "org.example.App").
		with("transient_for", "3312616000").
		with("workspace", int32(0)) // 0 is a real workspace, not "absent"

	a := viewOf(parseOne(t, 0, absent))
	p := viewOf(parseOne(t, 0, present))

	checks := []struct {
		name            string
		absentOK, gotOK bool
		got, want       any
	}{
		{"pid", a.PIDOK, p.PIDOK, p.PID, uint32(46725)},
		{"app_id", a.AppIDOK, p.AppIDOK, p.AppID, "org.gnome.TextEditor.desktop"},
		{"gtk_application_id", a.GtkApplicationIDOK, p.GtkApplicationIDOK, p.GtkApplicationID, "org.gnome.TextEditor"},
		{"sandboxed_app_id", a.SandboxedAppIDOK, p.SandboxedAppIDOK, p.SandboxedAppID, "org.example.App"},
		{"wm_class", a.WMClassOK, p.WMClassOK, p.WMClass, "org.gnome.TextEditor"},
		{"transient_for", a.TransientForOK, p.TransientForOK, p.TransientFor, "3312616000"},
		{"workspace", a.WorkspaceOK, p.WorkspaceOK, p.Workspace, int32(0)},
		{"monitor", a.MonitorOK, p.MonitorOK, p.Monitor, Monitor{"Virtual-1", "RHT", "QEMU Monitor", "0x00000000"}},
	}
	for _, c := range checks {
		if c.absentOK {
			t.Errorf("%s: \"absent\" value reported with ok = true", c.name)
		}
		if !c.gotOK {
			t.Errorf("%s: real value reported with ok = false", c.name)
		} else if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

// Only an empty connector means "no monitor"; empty vendor, product or serial
// do not, and they are kept as they are.
func TestWindowsMonitorPresenceByConnectorOnly(t *testing.T) {
	cases := []struct {
		m    mon4
		want bool
	}{
		{mon4{"Virtual-1", "", "", ""}, true},
		{mon4{"DP-1", "", "Some Panel", ""}, true},
		{mon4{"", "RHT", "QEMU Monitor", "0x00000000"}, false},
		{mon4{"", "", "", ""}, false},
	}
	for _, c := range cases {
		w := parseOne(t, 0, editorRec().with("monitor", c.m))
		got, ok := w.Monitor()
		if ok != c.want {
			t.Errorf("monitor %+v: ok = %v, want %v", c.m, ok, c.want)
			continue
		}
		if want := (Monitor{c.m.Connector, c.m.Vendor, c.m.Product, c.m.Serial}); ok && got != want {
			t.Errorf("Monitor() = %+v, want %+v", got, want)
		}
	}
}

func TestWindowsWindowTypeKnown(t *testing.T) {
	known := map[string]WindowType{
		"NORMAL":         WindowTypeNormal,
		"DESKTOP":        WindowTypeDesktop,
		"DOCK":           WindowTypeDock,
		"DIALOG":         WindowTypeDialog,
		"MODAL_DIALOG":   WindowTypeModalDialog,
		"TOOLBAR":        WindowTypeToolbar,
		"MENU":           WindowTypeMenu,
		"UTILITY":        WindowTypeUtility,
		"SPLASHSCREEN":   WindowTypeSplashscreen,
		"DROPDOWN_MENU":  WindowTypeDropdownMenu,
		"POPUP_MENU":     WindowTypePopupMenu,
		"TOOLTIP":        WindowTypeTooltip,
		"NOTIFICATION":   WindowTypeNotification,
		"COMBO":          WindowTypeCombo,
		"DND":            WindowTypeDND,
		"OVERRIDE_OTHER": WindowTypeOverrideOther,
	}
	if len(known) != 16 {
		t.Fatalf("test table has %d window types, want 16", len(known))
	}
	for s, want := range known {
		w := parseOne(t, 0, editorRec().with("window_type", s))
		if w.WindowType != want {
			t.Errorf("window_type %q -> %v, want %v", s, w.WindowType, want)
		}
	}
}

// An unknown window_type is WindowTypeUnknown, never NORMAL; the record and
// the response stay valid.
func TestWindowsWindowTypeUnknown(t *testing.T) {
	for _, s := range []string{"FANCY_NEW_TYPE", "normal", "META_WINDOW_NORMAL", ""} {
		ws, err := ParseWindows(0, wire(t, editorRec().with("window_type", s), dialogRec()))
		if err != nil {
			t.Fatalf("window_type %q: unexpected error: %v", s, err)
		}
		if len(ws) != 2 {
			t.Fatalf("window_type %q: got %d windows, want 2", s, len(ws))
		}
		if ws[0].WindowType != WindowTypeUnknown {
			t.Errorf("window_type %q -> %v, want WindowTypeUnknown", s, ws[0].WindowType)
		}
		if ws[0].WindowType == WindowTypeNormal {
			t.Errorf("window_type %q counted as NORMAL", s)
		}
		if ws[1].WindowType != WindowTypeModalDialog {
			t.Errorf("other record: window_type = %v, want WindowTypeModalDialog", ws[1].WindowType)
		}
	}
}

func TestWindowsClientType(t *testing.T) {
	cases := map[string]ClientType{
		"WAYLAND":  ClientTypeWayland,
		"X11":      ClientTypeX11,
		"XWAYLAND": ClientTypeUnknown,
		"wayland":  ClientTypeUnknown,
		"":         ClientTypeUnknown,
	}
	for s, want := range cases {
		w := parseOne(t, 0, editorRec().with("client_type", s))
		if w.ClientType != want {
			t.Errorf("client_type %q -> %v, want %v", s, w.ClientType, want)
		}
	}
}

// Unknown bits of maximize_flags are dropped; known bits are kept.
func TestWindowsMaximizeFlags(t *testing.T) {
	cases := []struct {
		in   uint32
		want MaximizeFlags
	}{
		{0, 0},
		{1, MaximizeHorizontal},
		{2, MaximizeVertical},
		{3, MaximizeHorizontal | MaximizeVertical},
		{4, 0},
		{1 | 8, MaximizeHorizontal},
		{0xFFFFFFFF, MaximizeHorizontal | MaximizeVertical},
	}
	for _, c := range cases {
		w := parseOne(t, 0, editorRec().with("maximize_flags", c.in))
		if w.MaximizeFlags != c.want {
			t.Errorf("maximize_flags %#x -> %#x, want %#x", c.in, uint32(w.MaximizeFlags), uint32(c.want))
		}
	}
}

// frame_rect is carried as it is (FR-113): no conversion, negative origins kept.
func TestWindowsFrameRectCarriedAsIs(t *testing.T) {
	cases := []rect4{
		{0, 32, 1536, 832},
		{-120, 1080, 2560, 1440},
		{428, 190, 890, 550},
	}
	for _, r := range cases {
		w := parseOne(t, 0, editorRec().with("frame_rect", r))
		if w.FrameRect != (Rect{r.X, r.Y, r.W, r.H}) {
			t.Errorf("frame_rect %+v -> %+v", r, w.FrameRect)
		}
		if !w.FrameRect.SizeKnown() {
			t.Errorf("frame_rect %+v: SizeKnown = false, want true", r)
		}
	}
}

// w = 0 or h = 0 means "size unknown" (Wayland before the first buffer); the
// record is still valid.
func TestWindowsFrameRectZeroSizeUnknown(t *testing.T) {
	cases := []rect4{{0, 0, 0, 0}, {10, 20, 0, 600}, {10, 20, 800, 0}}
	for _, r := range cases {
		w := parseOne(t, 0, editorRec().with("frame_rect", r))
		if w.FrameRect != (Rect{r.X, r.Y, r.W, r.H}) {
			t.Errorf("frame_rect %+v -> %+v", r, w.FrameRect)
		}
		if w.FrameRect.SizeKnown() {
			t.Errorf("frame_rect %+v: SizeKnown = true, want false", r)
		}
	}
	// Same test: a non-zero size is known.
	w := parseOne(t, 0, editorRec().with("frame_rect", rect4{10, 20, 1, 1}))
	if !w.FrameRect.SizeKnown() {
		t.Errorf("frame_rect 1x1: SizeKnown = false, want true")
	}
}

// w ≤ 0 or h ≤ 0 means "size unknown" (docs/protocol.md §2.3): a negative
// width or height is carried as it is and the record is not rejected.
func TestWindowsFrameRectNegativeSizeUnknown(t *testing.T) {
	cases := []struct {
		name string
		r    rect4
	}{
		{"negative w", rect4{10, 20, -1, 600}},
		{"negative h", rect4{10, 20, 800, -1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ws, err := ParseWindows(0, wire(t, editorRec().with("frame_rect", c.r), dialogRec()))
			if err != nil {
				t.Fatalf("frame_rect %+v: record rejected: %v", c.r, err)
			}
			if len(ws) != 2 {
				t.Fatalf("frame_rect %+v: got %d windows, want 2", c.r, len(ws))
			}
			if ws[0].FrameRect != (Rect{c.r.X, c.r.Y, c.r.W, c.r.H}) {
				t.Errorf("frame_rect %+v -> %+v", c.r, ws[0].FrameRect)
			}
			if ws[0].FrameRect.SizeKnown() {
				t.Errorf("frame_rect %+v: SizeKnown = true, want false", c.r)
			}
			if !ws[1].FrameRect.SizeKnown() {
				t.Errorf("other record %+v: SizeKnown = false, want true", ws[1].FrameRect)
			}
		})
	}
}

func TestWindowsEmptyList(t *testing.T) {
	ws, err := ParseWindows(0, wire(t))
	if err != nil {
		t.Fatalf("empty list: unexpected error: %v", err)
	}
	if len(ws) != 0 {
		t.Fatalf("empty list: got %d windows", len(ws))
	}
	// Same test: a non-empty list yields its windows.
	ws, err = ParseWindows(0, wire(t, editorRec(), dialogRec()))
	if err != nil || len(ws) != 2 {
		t.Fatalf("two records: got %d windows, err %v; want 2, nil", len(ws), err)
	}
}
