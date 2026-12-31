// SPDX-License-Identifier: GPL-2.0-or-later

//go:build vmbus

// Real-bus tests. Run on the test VM with tools/vm-bus-test.sh, which starts
// a private session bus (dbus-run-session).
package service

import (
	"encoding/xml"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/daemon"
	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

// NewTestRestorer is the real restorer on conn whose recording file is in a
// temporary XDG_STATE_HOME (and XDG_CONFIG_HOME, the old place): the test
// never reads the user's own recording.
func NewTestRestorer(t *testing.T, conn *dbus.Conn) *daemon.Restorer {
	cfg := t.TempDir()
	shell := shellclient.New(conn)
	return daemon.NewRestorer(daemon.New(shell, "/test/preppyd"), shell, daemon.RestorerDeps{
		Getenv: func(k string) string {
			if k == "XDG_STATE_HOME" || k == "XDG_CONFIG_HOME" {
				return cfg
			}
			return ""
		},
	})
}

// requireIsolatedBus stops the test unless tools/vm-bus-test.sh started it,
// so that a stray run never takes the name on the main session bus.
func requireIsolatedBus(t *testing.T) {
	t.Helper()
	if os.Getenv("PREPPY_BUSTEST") == "" {
		t.Fatal("PREPPY_BUSTEST is not set: run through tools/vm-bus-test.sh")
	}
}

func connect(t *testing.T) *dbus.Conn {
	t.Helper()
	conn, err := bus.ConnectSession()
	if err != nil {
		t.Fatalf("ConnectSession: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// AC-110a / FR-110: the service started in this process owns the name, the
// object publishes Preppy1 with Version (u) = 0 and nothing else, and a second
// Start fails instead of queueing.
func TestService(t *testing.T) {
	requireIsolatedBus(t)
	// ListProfiles reads the profiles through os.Getenv (Start): never the
	// user's recordings (specs/gui T-811).
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", state)

	daemonConn := connect(t)
	// The real recorder on a bus without gnome-shell: every Start fails
	// with ShellNotRunning (T-002), which exercises the error path.
	rec := daemon.NewRecorder(daemon.New(shellclient.New(daemonConn), "/test/preppyd"), daemon.RecorderDeps{})
	res := NewTestRestorer(t, daemonConn)
	if err := Start(daemonConn, rec, res); err != nil {
		t.Fatalf("Start: %v", err)
	}
	client := connect(t)
	dbusObj := client.BusObject()

	t.Run("name owner is this process", func(t *testing.T) {
		var owner string
		if err := dbusObj.Call("org.freedesktop.DBus.GetNameOwner", 0, BusName).Store(&owner); err != nil {
			t.Fatalf("GetNameOwner: %v", err)
		}
		if owner != daemonConn.Names()[0] {
			t.Errorf("owner = %q, want the daemon connection %q", owner, daemonConn.Names()[0])
		}
		var pid uint32
		if err := dbusObj.Call("org.freedesktop.DBus.GetConnectionUnixProcessID", 0, owner).Store(&pid); err != nil {
			t.Fatalf("GetConnectionUnixProcessID: %v", err)
		}
		if int(pid) != os.Getpid() {
			t.Errorf("owner pid = %d, want test process %d", pid, os.Getpid())
		}
		t.Logf("owner %s, pid %d", owner, pid)
	})

	t.Run("introspection", func(t *testing.T) {
		var data string
		obj := client.Object(BusName, Path)
		if err := obj.Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&data); err != nil {
			t.Fatalf("Introspect: %v", err)
		}
		t.Logf("introspection:\n%s", data)
		var node introspect.Node
		if err := xml.Unmarshal([]byte(data), &node); err != nil {
			t.Fatalf("parse introspection: %v", err)
		}
		var found *introspect.Interface
		for i := range node.Interfaces {
			if node.Interfaces[i].Name == Interface {
				found = &node.Interfaces[i]
			}
		}
		if found == nil {
			t.Fatalf("no %s in introspection", Interface)
		}
		if len(found.Signals) != 0 {
			t.Errorf("%s has signals %v; want none", Interface, found.Signals)
		}
		var sigs []string
		for _, m := range found.Methods {
			sig := m.Name + "("
			for _, a := range m.Args {
				sig += a.Direction + " " + a.Type + " " + a.Name + ";"
			}
			sigs = append(sigs, sig+")")
		}
		want := "RecordStart() RecordStop(out s path;out u windows;out as warnings;) RecordCancel() " +
			"RecordStopProfile(in s profile;out s path;out u windows;out as warnings;) " +
			"RestorePlan(out s plan_id;out aa{sv} plan;out as warnings;) " +
			"RestorePlanProfile(in s profile;out s plan_id;out aa{sv} plan;out as warnings;) " +
			"RestoreRun(in s plan_id;out aa{sv} results;out as warnings;) " +
			"ListProfiles(out a(stus) profiles;) " +
			"ProfileRemoveWindow(in s plan_id;in u order;out u remaining;) " +
			"RecordStopAppend(in s profile;out s path;out u windows;out as warnings;) " +
			"ProfileDelete(in s profile;) " +
			"ProfileReorder(in s plan_id;in au orders;) " +
			"AutostartGet(out s profile;out s cleared;out as warnings;) " +
			"AutostartSet(in s profile;)"
		if strings.Join(sigs, " ") != want {
			t.Errorf("methods = %q, want %q (docs/protocol.md §3.1)", strings.Join(sigs, " "), want)
		}
		if len(found.Properties) != 1 {
			t.Fatalf("%s properties = %+v; want only Version", Interface, found.Properties)
		}
		p := found.Properties[0]
		if p.Name != "Version" || p.Type != "u" || p.Access != "read" {
			t.Errorf("property = %+v; want Version, u, read", p)
		}
	})

	t.Run("Version is 9", func(t *testing.T) {
		v, err := client.Object(BusName, Path).GetProperty(Interface + ".Version")
		if err != nil {
			t.Fatalf("Get Version: %v", err)
		}
		if n, ok := v.Value().(uint32); !ok || n != Minor || Minor != 9 {
			t.Errorf("Version = %v (%s), want uint32 9", v.Value(), v.Signature())
		}
	})

	// specs/gui AC-804 on the bus: the reply type is a(stus).
	t.Run("ListProfiles", func(t *testing.T) {
		call := client.Object(BusName, Path).Call(Interface+".ListProfiles", 0)
		if call.Err != nil {
			t.Fatalf("ListProfiles: %v", call.Err)
		}
		// godbus decodes a struct as []interface{}; storing into
		// []ProfileEntry succeeds only for a(stus). The introspection
		// subtest checks the declared type.
		var ps []ProfileEntry
		if err := call.Store(&ps); err != nil || len(call.Body) != 1 {
			t.Fatalf("ListProfiles body = %#v: %v; want one a(stus)", call.Body, err)
		}
		if len(ps) != 0 {
			t.Errorf("ListProfiles = %+v; want no profiles on the test bus", ps)
		}
		t.Logf("ListProfiles: %+v", ps)
	})

	// specs/autostart-profile AC-1102 on the bus: (ssas), off on the test
	// config directory; a profile without a file is RecordingMissing.
	t.Run("Autostart", func(t *testing.T) {
		obj := client.Object(BusName, Path)
		var profile, cleared string
		var warnings []string
		if err := obj.Call(Interface+".AutostartGet", 0).Store(&profile, &cleared, &warnings); err != nil {
			t.Fatalf("AutostartGet: %v", err)
		}
		if profile != "" || cleared != "" || len(warnings) != 0 {
			t.Errorf("AutostartGet = %q %q %v; want off", profile, cleared, warnings)
		}
		err := obj.Call(Interface+".AutostartSet", 0, "writing").Err
		var e dbus.Error
		if !errors.As(err, &e) || e.Name != ErrorPrefix+"RecordingMissing" {
			t.Fatalf("AutostartSet(writing) error = %#v, want %sRecordingMissing", err, ErrorPrefix)
		}
		if err := obj.Call(Interface+".AutostartSet", 0, "").Err; err != nil {
			t.Errorf("AutostartSet(\"\"): %v", err)
		}
	})

	// FR-215 on the bus: a result travels as
	// io.github.bakiatmaca.Preppy1.Error.<Result> with its detail.
	t.Run("RecordStart without gnome-shell", func(t *testing.T) {
		err := client.Object(BusName, Path).Call(Interface+".RecordStart", 0).Err
		var e dbus.Error
		if !errors.As(err, &e) || e.Name != ErrorPrefix+"ShellNotRunning" || len(e.Body) != 1 {
			t.Fatalf("RecordStart error = %#v, want %sShellNotRunning with one body value", err, ErrorPrefix)
		}
		t.Logf("RecordStart: %s %v", e.Name, e.Body)
	})

	// specs/record FR-220 on the bus.
	t.Run("RecordCancel without a recording", func(t *testing.T) {
		err := client.Object(BusName, Path).Call(Interface+".RecordCancel", 0).Err
		var e dbus.Error
		if !errors.As(err, &e) || e.Name != ErrorPrefix+"NoRecording" {
			t.Fatalf("RecordCancel error = %#v, want %sNoRecording", err, ErrorPrefix)
		}
	})

	t.Run("RecordStop without a recording", func(t *testing.T) {
		err := client.Object(BusName, Path).Call(Interface+".RecordStop", 0).Err
		var e dbus.Error
		if !errors.As(err, &e) || e.Name != ErrorPrefix+"NoRecording" {
			t.Fatalf("RecordStop error = %#v, want %sNoRecording", err, ErrorPrefix)
		}
	})

	// specs/restore T-310: no recording file → RecordingMissing with its path.
	t.Run("RestorePlan without a recording", func(t *testing.T) {
		err := client.Object(BusName, Path).Call(Interface+".RestorePlan", 0).Err
		var e dbus.Error
		if !errors.As(err, &e) || e.Name != ErrorPrefix+"RecordingMissing" || len(e.Body) != 1 ||
			!strings.HasSuffix(e.Body[0].(string), "/preppy/recording.json") {
			t.Fatalf("RestorePlan error = %#v, want %sRecordingMissing with the path", err, ErrorPrefix)
		}
		t.Logf("RestorePlan: %s %v", e.Name, e.Body)
	})

	// specs/profiles AC-601, AC-604: the daemon checks the name itself.
	t.Run("profiles", func(t *testing.T) {
		for _, c := range []struct{ method, profile, result, detail string }{
			{"RecordStopProfile", "../x", "ProfileInvalid", "../x"},
			{"RestorePlanProfile", "../x", "ProfileInvalid", "../x"},
			{"RecordStopProfile", "coding-work", "NoRecording", ""},
			{"RecordStopAppend", "../x", "ProfileInvalid", "../x"},
			{"RecordStopAppend", "coding-work", "NoRecording", ""},
			{"ProfileDelete", "../x", "ProfileInvalid", "../x"},
			{"RestorePlanProfile", "coding-work", "RecordingMissing", "/preppy/profiles/coding-work.json"},
		} {
			err := client.Object(BusName, Path).Call(Interface+"."+c.method, 0, c.profile).Err
			var e dbus.Error
			if !errors.As(err, &e) || e.Name != ErrorPrefix+c.result || len(e.Body) != 1 || !strings.Contains(e.Body[0].(string), c.detail) {
				t.Errorf("%s(%q) error = %#v, want %s with %q", c.method, c.profile, err, c.result, c.detail)
			}
		}
	})

	t.Run("RestoreRun with an unknown plan", func(t *testing.T) {
		err := client.Object(BusName, Path).Call(Interface+".RestoreRun", 0, "nope").Err
		var e dbus.Error
		if !errors.As(err, &e) || e.Name != ErrorPrefix+"PlanStale" {
			t.Fatalf("RestoreRun error = %#v, want %sPlanStale", err, ErrorPrefix)
		}
	})

	// specs/profile-edit AC-911, AC-912 on the bus.
	t.Run("editing profiles", func(t *testing.T) {
		obj := client.Object(BusName, Path)
		err := obj.Call(Interface+".ProfileRemoveWindow", 0, "nope", uint32(1)).Err
		var e dbus.Error
		if !errors.As(err, &e) || e.Name != ErrorPrefix+"PlanStale" {
			t.Errorf("ProfileRemoveWindow error = %#v, want %sPlanStale", err, ErrorPrefix)
		}
		err = obj.Call(Interface+".ProfileReorder", 0, "nope", []uint32{2, 1}).Err
		if !errors.As(err, &e) || e.Name != ErrorPrefix+"PlanStale" {
			t.Errorf("ProfileReorder error = %#v, want %sPlanStale", err, ErrorPrefix)
		}
		if err := obj.Call(Interface+".ProfileDelete", 0, "coding-work").Err; err != nil {
			t.Errorf("ProfileDelete of a missing profile: %v", err)
		}
	})

	t.Run("second Start fails", func(t *testing.T) {
		other := connect(t)
		if err := Start(other, rec, res); err == nil {
			t.Fatal("second Start succeeded; want an error (name already owned)")
		} else {
			t.Logf("second Start: %v", err)
		}
	})
}
