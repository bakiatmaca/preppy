// SPDX-License-Identifier: GPL-2.0-or-later
//go:build devtools

package main

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

const (
	propGet = "org.freedesktop.DBus.Properties.Get"
	getWins = shellclient.ExtensionInterface + ".GetWindows"
	getInfo = shellclient.ShellExtensionsInterface + ".GetExtensionInfo"

	errUnknownMethod = "org.freedesktop.DBus.Error.UnknownMethod"
	errAccessDenied  = "org.freedesktop.DBus.Error.AccessDenied"
)

type reply struct {
	body []any
	err  error
}

// fakeCaller answers each method with a fixed reply; shellclient.Client runs
// over it unchanged.
type fakeCaller map[string]reply

func (f fakeCaller) Call(_ context.Context, _ dbus.ObjectPath, method string, _ ...any) ([]any, error) {
	r, ok := f[method]
	if !ok {
		return nil, fmt.Errorf("fake: no reply for %s", method)
	}
	return r.body, r.err
}

func windowRecord(id string, seq uint32) map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"id":                 dbus.MakeVariant(id),
		"stable_sequence":    dbus.MakeVariant(seq),
		"pid":                dbus.MakeVariant(uint32(46725)),
		"app_id":             dbus.MakeVariant("org.gnome.TextEditor.desktop"),
		"gtk_application_id": dbus.MakeVariant("org.gnome.TextEditor"),
		"sandboxed_app_id":   dbus.MakeVariant(""),
		"wm_class":           dbus.MakeVariant("org.gnome.TextEditor"),
		"window_type":        dbus.MakeVariant("NORMAL"),
		"transient_for":      dbus.MakeVariant(""),
		"client_type":        dbus.MakeVariant("WAYLAND"),
		"frame_rect": dbus.MakeVariantWithSignature([]any{int32(0), int32(32), int32(1536), int32(832)},
			dbus.ParseSignatureMust("(iiii)")),
		"monitor": dbus.MakeVariantWithSignature([]any{"Virtual-1", "RHT", "QEMU Monitor", "0x00000000"},
			dbus.ParseSignatureMust("(ssss)")),
		"workspace":         dbus.MakeVariant(int32(0)),
		"on_all_workspaces": dbus.MakeVariant(false),
		"maximize_flags":    dbus.MakeVariant(uint32(3)),
		"fullscreen":        dbus.MakeVariant(false),
		"minimized":         dbus.MakeVariant(false),
		"above":             dbus.MakeVariant(false),
		"stacking_index":    dbus.MakeVariant(seq - 1),
		"has_focus":         dbus.MakeVariant(false),
	}
}

func dbusErr(name, msg string) error { return dbus.Error{Name: name, Body: []any{msg}} }

func missing(info map[string]dbus.Variant) fakeCaller {
	return fakeCaller{
		propGet: {err: dbusErr(errUnknownMethod, "no such interface")},
		getWins: {err: dbusErr(errUnknownMethod, "no such interface")},
		getInfo: {body: []any{info}},
	}
}

func TestCheckExtension(t *testing.T) {
	version := reply{body: []any{dbus.MakeVariant(uint32(0))}}
	shell := []any{uint32(64052), uint64(1452566)}
	recs := []map[string]dbus.Variant{windowRecord("1", 1), windowRecord("2", 2), windowRecord("3", 3)}

	cases := []struct {
		name   string
		caller fakeCaller
		code   int
		want   string
	}{
		{"success", fakeCaller{propGet: version, getWins: {body: []any{shell, recs}}}, 0,
			"result: Success\nmessage: \nwindows: 3\nshell: 64052 1452566\n"},
		{"success no windows", fakeCaller{propGet: version, getWins: {body: []any{shell, []map[string]dbus.Variant{}}}}, 0,
			"result: Success\nmessage: \nwindows: 0\nshell: 64052 1452566\n"},
		{"a disabled", missing(map[string]dbus.Variant{"state": dbus.MakeVariant(2.0)}), 2,
			"result: ExtensionMissing\nmessage: GNOME extension is not installed or is disabled (disabled); install or enable the extension\nwindows: 0\nshell: 0 0\n"},
		{"c rejected", fakeCaller{propGet: version, getWins: {err: dbusErr(errAccessDenied, "caller not allowed")}}, 4,
			"result: CallerRejected\nmessage: GNOME extension rejected preppyd's call: daemon path /tmp/preppyd is not in the extension's allow list\nwindows: 0\nshell: 0 0\n"},
		{"f error", missing(map[string]dbus.Variant{
			"state": dbus.MakeVariant(3.0), "error": dbus.MakeVariant("PREPPY-TEST-ERROR")}), 10,
			"result: ExtensionError\nmessage: GNOME extension is in an error state: PREPPY-TEST-ERROR\nwindows: 0\nshell: 0 0\n"},
		{"g out of date", missing(map[string]dbus.Variant{"state": dbus.MakeVariant(4.0)}), 11,
			"result: ExtensionOutOfDate\nmessage: Extension does not support this GNOME version; update the extension\nwindows: 0\nshell: 0 0\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			code := checkExtension(&buf, shellclient.NewWithCaller(c.caller), "/tmp/preppyd")
			if code != c.code {
				t.Errorf("exit code = %d, want %d", code, c.code)
			}
			if got := buf.String(); got != c.want {
				t.Errorf("output = %q, want %q", got, c.want)
			}
		})
	}
}

func TestCheckExtensionRegistered(t *testing.T) {
	if devFlags["--check-extension"] == nil {
		t.Fatal("--check-extension is not in devFlags")
	}
}
