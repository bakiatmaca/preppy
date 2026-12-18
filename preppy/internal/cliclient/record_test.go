// SPDX-License-Identifier: GPL-2.0-or-later

package cliclient

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/service"
)

type fakeCaller struct {
	body  []any
	err   error
	calls []string
}

func (f *fakeCaller) Call(_ context.Context, dest string, path dbus.ObjectPath, method string, _ dbus.Flags, _ ...any) ([]any, error) {
	f.calls = append(f.calls, dest+" "+string(path)+" "+method)
	return f.body, f.err
}

func daemonErr(result, detail string) error {
	return dbus.Error{Name: service.ErrorPrefix + result, Body: []any{detail}}
}

func TestRecordStartSuccess(t *testing.T) {
	f := &fakeCaller{}
	if r := RecordStart(context.Background(), f); r.Name() != "" {
		t.Fatalf("RecordStart = %q", r.Name())
	}
	if want := service.BusName + " " + string(service.Path) + " " + service.Interface + ".RecordStart"; len(f.calls) != 1 || f.calls[0] != want {
		t.Errorf("calls = %q, want %q", f.calls, want)
	}
}

func TestRecordStopSuccess(t *testing.T) {
	f := &fakeCaller{body: []any{"/c/preppy/recording.json", uint32(2), []string{"w"}}}
	res, r := RecordStop(context.Background(), f, "default")
	if r.Name() != "" || res.Path != "/c/preppy/recording.json" || res.Windows != 2 || !reflect.DeepEqual(res.Warnings, []string{"w"}) {
		t.Errorf("RecordStop = %+v, %q", res, r.Name())
	}
	if _, r := RecordStop(context.Background(), &fakeCaller{body: []any{"x"}}, "default"); r.Name() != "DaemonFailed" {
		t.Errorf("malformed reply: %q, want DaemonFailed", r.Name())
	}
}

// AC-215: a daemon result comes back with its own name, exit code and
// message, the detail filled in.
func TestRecordDaemonResults(t *testing.T) {
	cases := []struct {
		err  error
		name string
		code int
	}{
		{daemonErr("RecordingActive", ""), "RecordingActive", 13},
		{daemonErr("NoRecording", ""), "NoRecording", 14},
		{daemonErr("NothingRecorded", ""), "NothingRecorded", 15},
		{daemonErr("RecordWriteFailed", "disk full"), "RecordWriteFailed", 16},
		{daemonErr("ShellRestarted", ""), "ShellRestarted", 5},
		{daemonErr("ExtensionMissing", "state 2"), "ExtensionMissing", 2},
		{dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown"}, "DaemonNotRunning", 9},
		{dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod"}, "DaemonIncompatible", 7},
		{daemonErr("FutureResult", "x"), "DaemonFailed", 1},
		{errors.New("connection reset"), "DaemonFailed", 1},
	}
	for _, c := range cases {
		_, r := RecordStop(context.Background(), &fakeCaller{err: c.err}, "default")
		if r.Name() != c.name || r.ExitCode() != c.code || r.Message() == "" {
			t.Errorf("%v: %q/%d/%q, want %q/%d", c.err, r.Name(), r.ExitCode(), r.Message(), c.name, c.code)
		}
	}
	_, r := RecordStop(context.Background(), &fakeCaller{err: daemonErr("RecordWriteFailed", "disk full")}, "default")
	if r.Message() != "Could not write the recording: disk full; the previous recording was kept" {
		t.Errorf("message = %q", r.Message())
	}
}

// protocol.md §4: a 1.0 daemon (no record methods) is DaemonIncompatible.
func TestRequireRecord(t *testing.T) {
	if r := RequireRecord(0); r.Name() != "DaemonIncompatible" || r.ExitCode() != 7 {
		t.Errorf("RequireRecord(0) = %q/%d", r.Name(), r.ExitCode())
	}
	for _, v := range []uint32{1, 2} {
		if r := RequireRecord(v); r.Name() != "" {
			t.Errorf("RequireRecord(%d) = %q", v, r.Name())
		}
	}
}

// specs/record FR-220: RecordCancel calls the method; a daemon result comes
// back as itself; RequireCancel needs 1.6.
func TestRecordCancel(t *testing.T) {
	f := &fakeCaller{}
	if r := RecordCancel(context.Background(), f); r.Name() != "" {
		t.Fatalf("RecordCancel = %q", r.Name())
	}
	if want := service.BusName + " " + string(service.Path) + " " + service.Interface + ".RecordCancel"; len(f.calls) != 1 || f.calls[0] != want {
		t.Errorf("calls = %q, want %q", f.calls, want)
	}
	if r := RecordCancel(context.Background(), &fakeCaller{err: daemonErr("NoRecording", "")}); r.Name() != "NoRecording" || r.ExitCode() != 14 {
		t.Errorf("no recording: %q %d", r.Name(), r.ExitCode())
	}
	if r := RequireCancel(5); r.Name() != "DaemonIncompatible" {
		t.Errorf("RequireCancel(5) = %q", r.Name())
	}
	if r := RequireCancel(6); r.Name() != "" {
		t.Errorf("RequireCancel(6) = %q", r.Name())
	}
}
