// SPDX-License-Identifier: GPL-2.0-or-later

// Package service publishes preppyd's own D-Bus interface,
// io.github.bakiatmaca.Preppy1, for the CLI (docs/protocol.md §3, FR-110).
// v1.0 is the version handshake (Version); v1.1 adds RecordStart and
// RecordStop (specs/record); v1.2 adds RestorePlan and RestoreRun
// (specs/restore); v1.4 adds RecordStopProfile and RestorePlanProfile
// (specs/profiles); v1.5 adds ListProfiles (specs/gui); v1.6 adds
// RecordCancel (specs/record FR-220); v1.7 adds ProfileRemoveWindow,
// RecordStopAppend and ProfileDelete (specs/profile-edit); v1.8 adds
// ProfileReorder (specs/profile-reorder); v1.9 adds AutostartGet and
// AutostartSet (specs/autostart-profile).
package service

import (
	"errors"
	"fmt"
	"os"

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
// 9 in v1.9 (docs/protocol.md §4; autostart, specs/autostart-profile).
const Minor uint32 = 9

// ErrorPrefix starts the D-Bus error names of the results of
// docs/protocol.md §5.2.
const ErrorPrefix = Interface + ".Error."

const invalidArgs = "org.freedesktop.DBus.Error.InvalidArgs"

// Recorder is what the methods need from daemon.Recorder.
type Recorder interface {
	Start() extproto.Result
	Stop(profile string) (daemon.StopResult, extproto.Result)
	Append(profile string) (daemon.StopResult, extproto.Result)
	Cancel() extproto.Result
}

// Restorer is what the methods need from daemon.Restorer.
type Restorer interface {
	Plan(profile string, caller uint32) (string, restore.Plan, []string, extproto.Result)
	Run(id string) ([]restore.Result, []string, extproto.Result)
	RemoveWindow(id string, order uint32) (remaining int, res extproto.Result, err error)
	Reorder(id string, orders []uint32) (extproto.Result, error)
	DeleteProfile(profile string) (extproto.Result, error)
	AutostartGet() (profile, cleared string, warnings []string, err error)
	AutostartSet(profile string) (extproto.Result, error)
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
	// profiles lists the profiles (record.Profiles); Start sets it.
	profiles func() ([]record.Profile, error)
}

// ProfileEntry is one element of the ListProfiles reply, (stus)
// (docs/protocol.md §3.1).
type ProfileEntry struct {
	Name string
	// Modified is the mtime of the file in unix seconds.
	Modified uint64
	// Windows is the number of recorded windows; 0 if Error is set.
	Windows uint32
	// Error is why the file is not a readable recording; "" if it is.
	Error string
}

// ListProfiles lists the profiles in the order of `preppy profiles`
// (specs/gui FR-804, specs/profiles FR-606). The array is never nil. If the
// profile directory cannot be read: org.freedesktop.DBus.Error.Failed.
func (m methods) ListProfiles(sender dbus.Sender) (profiles []ProfileEntry, err *dbus.Error) {
	if e := m.denied(sender); e != nil {
		return []ProfileEntry{}, e
	}
	ps, e := m.profiles()
	if e != nil {
		return []ProfileEntry{}, dbus.MakeFailedError(e)
	}
	out := make([]ProfileEntry, 0, len(ps))
	for _, p := range ps {
		ent := ProfileEntry{Name: p.Name}
		if t := p.Modified.Unix(); t > 0 {
			ent.Modified = uint64(t)
		}
		if p.Err != nil {
			ent.Error = p.Err.Error()
		} else if p.Windows > 0 {
			ent.Windows = uint32(p.Windows)
		}
		out = append(out, ent)
	}
	return out, nil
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

// RecordCancel is Cancel (specs/record FR-220): the open recording is
// closed, nothing is read or written.
func (m methods) RecordCancel(sender dbus.Sender) *dbus.Error {
	if e := m.denied(sender); e != nil {
		return e
	}
	return asError(m.rec.Cancel())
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
	return stopReply(m.rec.Stop(profile))
}

// RecordStopAppend is Stop that adds the windows to an existing profile
// (specs/profile-edit FR-907, FR-908); windows is the number of added ones.
func (m methods) RecordStopAppend(sender dbus.Sender, profile string) (path string, windows uint32, warnings []string, err *dbus.Error) {
	if e := m.denied(sender); e != nil {
		return "", 0, []string{}, e
	}
	return stopReply(m.rec.Append(profile))
}

func stopReply(res daemon.StopResult, r extproto.Result) (string, uint32, []string, *dbus.Error) {
	if e := asError(r); e != nil {
		return "", 0, []string{}, e
	}
	return res.Path, uint32(res.Windows), nonNil(res.Warnings), nil
}

// ProfileRemoveWindow removes one window of the plan shown from its profile
// (specs/profile-edit FR-902…FR-904). Like RestoreRun it is accepted only from
// the connection that made the plan. remaining is 0 if the profile was deleted.
func (m methods) ProfileRemoveWindow(sender dbus.Sender, planID string, order uint32) (remaining uint32, err *dbus.Error) {
	if e := m.denied(sender); e != nil {
		return 0, e
	}
	if m.owner != nil && !m.owner.owns(planID, sender) {
		return 0, asError(extproto.PlanStale("unknown plan"))
	}
	n, r, e := m.res.RemoveWindow(planID, order)
	switch {
	case errors.Is(e, daemon.ErrNoWindow):
		return 0, &dbus.Error{Name: invalidArgs, Body: []any{e.Error()}}
	case e != nil:
		return 0, dbus.MakeFailedError(e)
	}
	return uint32(n), asError(r)
}

// ProfileReorder changes the launch order of the profile of the plan shown
// (specs/profile-reorder FR-1005, FR-1007, FR-1009). Like RestoreRun it is
// accepted only from the connection that made the plan.
func (m methods) ProfileReorder(sender dbus.Sender, planID string, orders []uint32) *dbus.Error {
	if e := m.denied(sender); e != nil {
		return e
	}
	if m.owner != nil && !m.owner.owns(planID, sender) {
		return asError(extproto.PlanStale("unknown plan"))
	}
	r, err := m.res.Reorder(planID, orders)
	if err != nil {
		return &dbus.Error{Name: invalidArgs, Body: []any{err.Error()}}
	}
	return asError(r)
}

// ProfileDelete deletes a profile (specs/profile-edit FR-911); one that does
// not exist is not an error.
func (m methods) ProfileDelete(sender dbus.Sender, profile string) *dbus.Error {
	if e := m.denied(sender); e != nil {
		return e
	}
	r, err := m.res.DeleteProfile(profile)
	if err != nil {
		return dbus.MakeFailedError(err)
	}
	return asError(r)
}

// AutostartGet returns the profile offered at session start, "" when off
// (specs/autostart-profile FR-1101, FR-1105; docs/protocol.md §3.5). The
// array is never nil.
func (m methods) AutostartGet(sender dbus.Sender) (profile, cleared string, warnings []string, err *dbus.Error) {
	if e := m.denied(sender); e != nil {
		return "", "", []string{}, e
	}
	p, c, w, e := m.res.AutostartGet()
	if e != nil {
		return "", "", []string{}, dbus.MakeFailedError(e)
	}
	return p, c, nonNil(w), nil
}

// AutostartSet sets the autostart profile; "" turns autostart off
// (FR-1101…FR-1103).
func (m methods) AutostartSet(sender dbus.Sender, profile string) *dbus.Error {
	if e := m.denied(sender); e != nil {
		return e
	}
	r, err := m.res.AutostartSet(profile)
	if err != nil {
		return dbus.MakeFailedError(err)
	}
	return asError(r)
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
	{Name: "RecordCancel"},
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
	{Name: "ListProfiles", Args: []introspect.Arg{
		{Name: "profiles", Type: "a(stus)", Direction: "out"},
	}},
	{Name: "ProfileRemoveWindow", Args: []introspect.Arg{
		{Name: "plan_id", Type: "s", Direction: "in"},
		{Name: "order", Type: "u", Direction: "in"},
		{Name: "remaining", Type: "u", Direction: "out"},
	}},
	{Name: "RecordStopAppend", Args: []introspect.Arg{
		{Name: "profile", Type: "s", Direction: "in"},
		{Name: "path", Type: "s", Direction: "out"},
		{Name: "windows", Type: "u", Direction: "out"},
		{Name: "warnings", Type: "as", Direction: "out"},
	}},
	{Name: "ProfileDelete", Args: []introspect.Arg{
		{Name: "profile", Type: "s", Direction: "in"},
	}},
	{Name: "ProfileReorder", Args: []introspect.Arg{
		{Name: "plan_id", Type: "s", Direction: "in"},
		{Name: "orders", Type: "au", Direction: "in"},
	}},
	{Name: "AutostartGet", Args: []introspect.Arg{
		{Name: "profile", Type: "s", Direction: "out"},
		{Name: "cleared", Type: "s", Direction: "out"},
		{Name: "warnings", Type: "as", Direction: "out"},
	}},
	{Name: "AutostartSet", Args: []introspect.Arg{
		{Name: "profile", Type: "s", Direction: "in"},
	}},
}

// Start exports io.github.bakiatmaca.Preppy1 (Version; RecordStart and
// RecordStop served by rec; RestorePlan and RestoreRun served by res) on
// conn and then takes
// BusName. It fails if the name is already owned: the daemon does not queue
// for it. The object is exported before the name is taken, so a caller that
// sees the name also sees the interface.
func Start(conn *dbus.Conn, rec Recorder, res Restorer) error {
	m := methods{rec: rec, res: res, caller: newCallerCheck(conn), owner: &planOwner{},
		profiles: func() ([]record.Profile, error) { return record.Profiles(os.Getenv) }}
	if err := conn.Export(m, Path, Interface); err != nil {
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
