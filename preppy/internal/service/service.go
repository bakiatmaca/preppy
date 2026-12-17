// SPDX-License-Identifier: GPL-2.0-or-later

// Package service publishes preppyd's own D-Bus interface,
// io.github.bakiatmaca.Preppy1, for the CLI (docs/protocol.md §3, FR-110).
// v1.0 is the version handshake (Version); v1.1 adds RecordStart and
// RecordStop (specs/record); v1.2 adds RestorePlan and RestoreRun
// (specs/restore); v1.4 adds RecordStopProfile and RestorePlanProfile
// (specs/profiles).
package service

import (
	"fmt"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"

	"github.com/bakiatmaca/preppy/preppy/internal/daemon"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/restore"
)

// Bus name, object path and interface of docs/protocol.md §1, §3.1.
const (
	BusName                   = "io.github.bakiatmaca.Preppy"
	Path      dbus.ObjectPath = "/io/github/bakiatmaca/Preppy"
	Interface                 = "io.github.bakiatmaca.Preppy1"
)

// Minor is the minor version of io.github.bakiatmaca.Preppy1 (Version, u):
// 4 in v1.4 (docs/protocol.md §4; the profile methods, specs/profiles).
const Minor uint32 = 4

// ErrorPrefix starts the D-Bus error names of the results of
// docs/protocol.md §5.2.
const ErrorPrefix = Interface + ".Error."

// Recorder is what the methods need from daemon.Recorder.
type Recorder interface {
	Start() extproto.Result
	Stop(profile string) (daemon.StopResult, extproto.Result)
}

// Restorer is what the methods need from daemon.Restorer.
type Restorer interface {
	Plan(profile string, caller uint32) (string, restore.Plan, []string, extproto.Result)
	Run(id string) ([]restore.Result, []string, extproto.Result)
}

// methods holds the exported D-Bus methods of Interface; godbus exports
// every exported method of it. godbus serves each call in its own
// goroutine: a long RestoreRun does not block the other methods.
type methods struct {
	rec Recorder
	res Restorer
	// caller decides who may call; nil allows every caller (tests only:
	// Start always sets it).
	caller *callerCheck
	owner  *planOwner
}

func (m methods) denied(sender dbus.Sender) *dbus.Error {
	if m.caller == nil {
		return nil
	}
	return m.caller.check(sender)
}

// RestorePlan is RestorePlanProfile for the default profile.
func (m methods) RestorePlan(sender dbus.Sender) (planID string, plan []map[string]dbus.Variant, warnings []string, err *dbus.Error) {
	return m.RestorePlanProfile(sender, record.DefaultProfile)
}

// RestorePlanProfile reads the recording of profile and makes the plan; it
// starts nothing (specs/restore FR-301…FR-304, FR-310; specs/profiles FR-604;
// docs/protocol.md §3.2). The arrays are never nil.
func (m methods) RestorePlanProfile(sender dbus.Sender, profile string) (planID string, plan []map[string]dbus.Variant, warnings []string, err *dbus.Error) {
	var pid uint32
	if m.caller != nil {
		var e *dbus.Error
		if pid, e = m.caller.allow(sender); e != nil {
			return "", []map[string]dbus.Variant{}, []string{}, e
		}
	}
	id, p, warns, r := m.res.Plan(profile, pid)
	if e := asError(r); e != nil {
		return "", []map[string]dbus.Variant{}, []string{}, e
	}
	if m.owner != nil {
		m.owner.set(id, sender)
	}
	return id, p.Records(), nonNil(warns), nil
}

// RestoreRun runs the plan the user confirmed (FR-305…FR-311). Only the
// connection that made the plan may run it (docs/protocol.md §3.3). The
// arrays are never nil.
func (m methods) RestoreRun(sender dbus.Sender, planID string) (results []map[string]dbus.Variant, warnings []string, err *dbus.Error) {
	if e := m.denied(sender); e != nil {
		return []map[string]dbus.Variant{}, []string{}, e
	}
	if m.owner != nil && !m.owner.owns(planID, sender) {
		return []map[string]dbus.Variant{}, []string{}, asError(extproto.PlanStale("unknown plan"))
	}
	rs, warns, r := m.res.Run(planID)
	if e := asError(r); e != nil {
		return []map[string]dbus.Variant{}, []string{}, e
	}
	return restore.ResultRecords(rs), nonNil(warns), nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// RecordStart is Start (specs/record FR-201, FR-202).
func (m methods) RecordStart(sender dbus.Sender) *dbus.Error {
	if e := m.denied(sender); e != nil {
		return e
	}
	return asError(m.rec.Start())
}

// RecordStop is RecordStopProfile for the default profile.
func (m methods) RecordStop(sender dbus.Sender) (path string, windows uint32, warnings []string, err *dbus.Error) {
	return m.RecordStopProfile(sender, record.DefaultProfile)
}

// RecordStopProfile is Stop (FR-203…FR-206, FR-213b, FR-214a) into profile
// (specs/profiles FR-603). warnings is never nil, so the reply always has its
// as argument.
func (m methods) RecordStopProfile(sender dbus.Sender, profile string) (path string, windows uint32, warnings []string, err *dbus.Error) {
	if e := m.denied(sender); e != nil {
		return "", 0, []string{}, e
	}
	res, r := m.rec.Stop(profile)
	if e := asError(r); e != nil {
		return "", 0, []string{}, e
	}
	warnings = res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return res.Path, uint32(res.Windows), warnings, nil
}

// asError is nil for success, otherwise the result's D-Bus error: its name
// and, as the only body value, its detail (docs/protocol.md §3.1).
func asError(r extproto.Result) *dbus.Error {
	if r.Name() == "" {
		return nil
	}
	return &dbus.Error{Name: ErrorPrefix + r.Name(), Body: []any{r.Detail()}}
}

// methodsIntrospection is the methods part of docs/protocol.md §3.1.
var methodsIntrospection = []introspect.Method{
	{Name: "RecordStart"},
	{Name: "RecordStop", Args: []introspect.Arg{
		{Name: "path", Type: "s", Direction: "out"},
		{Name: "windows", Type: "u", Direction: "out"},
		{Name: "warnings", Type: "as", Direction: "out"},
	}},
	{Name: "RecordStopProfile", Args: []introspect.Arg{
		{Name: "profile", Type: "s", Direction: "in"},
		{Name: "path", Type: "s", Direction: "out"},
		{Name: "windows", Type: "u", Direction: "out"},
		{Name: "warnings", Type: "as", Direction: "out"},
	}},
	{Name: "RestorePlan", Args: []introspect.Arg{
		{Name: "plan_id", Type: "s", Direction: "out"},
		{Name: "plan", Type: "aa{sv}", Direction: "out"},
		{Name: "warnings", Type: "as", Direction: "out"},
	}},
	{Name: "RestorePlanProfile", Args: []introspect.Arg{
		{Name: "profile", Type: "s", Direction: "in"},
		{Name: "plan_id", Type: "s", Direction: "out"},
		{Name: "plan", Type: "aa{sv}", Direction: "out"},
		{Name: "warnings", Type: "as", Direction: "out"},
	}},
	{Name: "RestoreRun", Args: []introspect.Arg{
		{Name: "plan_id", Type: "s", Direction: "in"},
		{Name: "results", Type: "aa{sv}", Direction: "out"},
		{Name: "warnings", Type: "as", Direction: "out"},
	}},
}

// Start exports io.github.bakiatmaca.Preppy1 (Version; RecordStart and
// RecordStop served by rec; RestorePlan and RestoreRun served by res) on
// conn and then takes
// BusName. It fails if the name is already owned: the daemon does not queue
// for it. The object is exported before the name is taken, so a caller that
// sees the name also sees the interface.
func Start(conn *dbus.Conn, rec Recorder, res Restorer) error {
	if err := conn.Export(methods{rec: rec, res: res, caller: newCallerCheck(conn), owner: &planOwner{}}, Path, Interface); err != nil {
		return fmt.Errorf("export %s methods: %w", Interface, err)
	}
	props, err := prop.Export(conn, Path, prop.Map{
		Interface: {
			// Version never changes in a process: no PropertiesChanged.
			"Version": {Value: Minor, Writable: false, Emit: prop.EmitFalse},
		},
	})
	if err != nil {
		return fmt.Errorf("export %s: %w", Interface, err)
	}

	node := &introspect.Node{
		Name: string(Path),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{
				Name:       Interface,
				Properties: props.Introspection(Interface),
				Methods:    methodsIntrospection,
			},
		},
	}
	if err := conn.Export(introspect.NewIntrospectable(node), Path, "org.freedesktop.DBus.Introspectable"); err != nil {
		return fmt.Errorf("export introspection: %w", err)
	}

	reply, err := conn.RequestName(BusName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return fmt.Errorf("request name %s: %w", BusName, err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("request name %s: not primary owner (reply %d); is another preppyd running?", BusName, reply)
	}
	return nil
}
