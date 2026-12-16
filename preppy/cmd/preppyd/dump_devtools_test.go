// SPDX-License-Identifier: GPL-2.0-or-later
//go:build devtools

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
)

type fakeWindowsShell struct {
	recs []map[string]dbus.Variant
	err  *extproto.CallError
}

func (f fakeWindowsShell) Version(context.Context) (uint32, *extproto.CallError) { return 1, nil }

func (f fakeWindowsShell) GetWindows(context.Context) (extproto.ShellID, []map[string]dbus.Variant, *extproto.CallError) {
	return extproto.ShellID{}, f.recs, f.err
}

func TestDumpWindows(t *testing.T) {
	var b bytes.Buffer
	if err := dumpWindows(&b, fakeWindowsShell{recs: []map[string]dbus.Variant{windowRecord("7", 3)}}); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err, b.String())
	}
	want := []map[string]any{{
		"id": "7", "stable_sequence": 3.0, "app_id": "org.gnome.TextEditor.desktop", "normal": true,
		"transient_for": "", "frame_rect": []any{0.0, 32.0, 1536.0, 832.0}, "monitor": "Virtual-1",
		"workspace": 0.0, "on_all_workspaces": false, "maximize_flags": 3.0, "fullscreen": false,
		"minimized": false, "above": false, "stacking_index": 2.0, "has_focus": false,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}

	if err := dumpWindows(&b, fakeWindowsShell{err: &extproto.CallError{Name: "x.AccessDenied", Message: "no"}}); err == nil {
		t.Error("GetWindows error: no error")
	}
}
