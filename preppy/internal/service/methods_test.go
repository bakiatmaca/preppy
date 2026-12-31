// SPDX-License-Identifier: GPL-2.0-or-later

package service

import (
	"errors"
	"reflect"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/daemon"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/record"
	"github.com/bakiatmaca/preppy/preppy/internal/restore"
)

type fakeRecorder struct {
	start extproto.Result
	stop  daemon.StopResult
	res   extproto.Result
	// profile, if set, gets the profile of Stop.
	profile *string
	cancel  extproto.Result
	// cancelled, if set, counts the Cancel calls.
	cancelled *int
}

func (f fakeRecorder) Cancel() extproto.Result {
	if f.cancelled != nil {
		*f.cancelled++
	}
	return f.cancel
}

func (f fakeRecorder) Start() extproto.Result { return f.start }
func (f fakeRecorder) Stop(profile string) (daemon.StopResult, extproto.Result) {
	if f.profile != nil {
		*f.profile = profile
	}
	return f.stop, f.res
}

// Success: no error; RecordStop returns path, window count and warnings
// (never a nil array on the bus).
func TestMethodsSuccess(t *testing.T) {
	m := methods{rec: fakeRecorder{stop: daemon.StopResult{Path: "/c/preppy/recording.json", Windows: 2}}}
	if err := m.RecordStart(""); err != nil {
		t.Errorf("RecordStart: %v", err)
	}
	path, n, warns, err := m.RecordStop("")
	if err != nil || path != "/c/preppy/recording.json" || n != 2 || warns == nil || len(warns) != 0 {
		t.Errorf("RecordStop = %q, %d, %#v, %v", path, n, warns, err)
	}
	m = methods{rec: fakeRecorder{stop: daemon.StopResult{Path: "/p", Windows: 1, Warnings: []string{"w"}}}}
	if _, _, warns, _ := m.RecordStop(""); !reflect.DeepEqual(warns, []string{"w"}) {
		t.Errorf("warnings = %q", warns)
	}
}

// A failure is the D-Bus error io.github.bakiatmaca.Preppy1.Error.<Result>
// whose body is the detail (docs/protocol.md §3.1, §5.2).
func TestMethodsErrors(t *testing.T) {
	m := methods{rec: fakeRecorder{start: extproto.RecordingActive(), res: extproto.RecordWriteFailed("disk full")}}
	err := m.RecordStart("")
	if err == nil || err.Name != "io.github.bakiatmaca.Preppy1.Error.RecordingActive" || len(err.Body) != 1 || err.Body[0] != "" {
		t.Errorf("RecordStart error = %#v", err)
	}
	_, _, _, err = m.RecordStop("")
	if err == nil || err.Name != "io.github.bakiatmaca.Preppy1.Error.RecordWriteFailed" || err.Body[0] != "disk full" {
		t.Errorf("RecordStop error = %#v", err)
	}
}

func (f fakeRecorder) Append(profile string) (daemon.StopResult, extproto.Result) {
	if f.profile != nil {
		*f.profile = "+" + profile
	}
	return f.stop, f.res
}

type fakeRestorer struct {
	id      string
	plan    restore.Plan
	results []restore.Result
	warns   []string
	res     extproto.Result
	gotID   string
	// profile and caller are the arguments of Plan.
	profile string
	caller  uint32
	// order is the argument of RemoveWindow; deleted that of DeleteProfile.
	order     uint32
	orders    []uint32
	deleted   string
	remaining int
	err       error
	// autostart is the setting of AutostartGet and the argument of
	// AutostartSet; set reports a call of AutostartSet.
	autostart, cleared string
	set                bool
}

func (f *fakeRestorer) AutostartGet() (string, string, []string, error) {
	return f.autostart, f.cleared, nil, f.err
}

func (f *fakeRestorer) AutostartSet(profile string) (extproto.Result, error) {
	f.autostart, f.set = profile, true
	return f.res, f.err
}

func (f *fakeRestorer) RemoveWindow(id string, order uint32) (int, extproto.Result, error) {
	f.gotID, f.order = id, order
	return f.remaining, f.res, f.err
}

func (f *fakeRestorer) Reorder(id string, orders []uint32) (extproto.Result, error) {
	f.gotID, f.orders = id, orders
	return f.res, f.err
}

func (f *fakeRestorer) DeleteProfile(profile string) (extproto.Result, error) {
	f.deleted = profile
	return f.res, f.err
}

func (f *fakeRestorer) Plan(profile string, caller uint32) (string, restore.Plan, []string, extproto.Result) {
	f.profile, f.caller = profile, caller
	return f.id, f.plan, f.warns, f.res
}

func (f *fakeRestorer) Run(id string) ([]restore.Result, []string, extproto.Result) {
	f.gotID = id
	return f.results, f.warns, f.res
}

// RestorePlan and RestoreRun return the §3.2 records; the arrays are never
// nil on the bus.
func TestRestoreMethodsSuccess(t *testing.T) {
	app := "a.desktop"
	f := &fakeRestorer{id: "p1", plan: restore.Plan{Entries: []restore.Entry{{
		Window: record.Window{Order: 1, AppID: &app}, Action: restore.ActionSkip, Workspace: -1, State: []string{},
	}}}, results: []restore.Result{{Order: 1, AppID: app, Status: restore.StatusSkipped}}}
	m := methods{res: f}
	id, plan, warns, err := m.RestorePlan("")
	if err != nil || id != "p1" || len(plan) != 1 || plan[0]["action"].Value() != "skip" || warns == nil {
		t.Errorf("RestorePlan = %q %v %#v %v", id, plan, warns, err)
	}
	if got := dbus.SignatureOf(plan).String(); got != "aa{sv}" {
		t.Errorf("plan signature %s", got)
	}
	rs, warns, err := m.RestoreRun("", "p1")
	if err != nil || f.gotID != "p1" || len(rs) != 1 || rs[0]["status"].Value() != "skipped" || warns == nil {
		t.Errorf("RestoreRun = %v %#v %v", rs, warns, err)
	}
	for _, k := range []string{"order", "app_id", "status", "detail"} {
		if _, ok := rs[0][k]; !ok {
			t.Errorf("result record lacks %s", k)
		}
	}
	f.warns = []string{"w"}
	if _, _, warns, _ := m.RestorePlan(""); !reflect.DeepEqual(warns, []string{"w"}) {
		t.Errorf("warnings %q", warns)
	}
}

func TestRestoreMethodsErrors(t *testing.T) {
	m := methods{res: &fakeRestorer{res: extproto.RecordingMissing("/c/preppy/recording.json")}}
	id, plan, warns, err := m.RestorePlan("")
	if err == nil || err.Name != ErrorPrefix+"RecordingMissing" || err.Body[0] != "/c/preppy/recording.json" {
		t.Errorf("RestorePlan error = %#v", err)
	}
	if id != "" || plan == nil || warns == nil {
		t.Errorf("RestorePlan values with error: %q %v %v", id, plan, warns)
	}
	m = methods{res: &fakeRestorer{res: extproto.PlanStale("unknown plan")}}
	rs, warns, err := m.RestoreRun("", "x")
	if err == nil || err.Name != ErrorPrefix+"PlanStale" || err.Body[0] != "unknown plan" || rs == nil || warns == nil {
		t.Errorf("RestoreRun error = %#v (%v %v)", err, rs, warns)
	}
}

// specs/profiles FR-608, FR-609: the old methods mean the default profile, the
// new ones pass the name; the plan gets the caller's pid; only the connection
// that made the plan of a profile may run it.
func TestProfileMethods(t *testing.T) {
	var stopped string
	f := &fakeRestorer{id: "p1"}
	m := methods{rec: fakeRecorder{profile: &stopped}, res: f, owner: &planOwner{},
		caller: &callerCheck{fakePeer{uid: 1000, pid: 42}, 1000, statFn(nil)}}
	if _, _, _, err := m.RecordStop(":1.5"); err != nil || stopped != "default" {
		t.Errorf("RecordStop: profile %q, %v", stopped, err)
	}
	if _, _, _, err := m.RecordStopProfile(":1.5", "coding-work"); err != nil || stopped != "coding-work" {
		t.Errorf("RecordStopProfile: profile %q, %v", stopped, err)
	}
	if _, _, _, err := m.RestorePlan(":1.5"); err != nil || f.profile != "default" || f.caller != 42 {
		t.Errorf("RestorePlan: profile %q caller %d, %v", f.profile, f.caller, err)
	}
	if _, _, _, err := m.RestorePlanProfile(":1.5", "coding-work"); err != nil || f.profile != "coding-work" || f.caller != 42 {
		t.Errorf("RestorePlanProfile: profile %q caller %d, %v", f.profile, f.caller, err)
	}
	if _, _, err := m.RestoreRun(":1.6", "p1"); err == nil || err.Name != ErrorPrefix+"PlanStale" {
		t.Errorf("RestoreRun from another connection: %v", err)
	}
	m.caller.uid = 1
	stopped, f.profile = "", ""
	if _, _, _, err := m.RecordStopProfile(":1.5", "x"); err == nil || stopped != "" {
		t.Errorf("denied RecordStopProfile: %q %v", stopped, err)
	}
	if _, _, _, err := m.RestorePlanProfile(":1.5", "x"); err == nil || f.profile != "" {
		t.Errorf("denied RestorePlanProfile: %q %v", f.profile, err)
	}
}

// specs/record FR-220: RecordCancel is Cancel; its result travels as the
// D-Bus error; a denied caller cancels nothing.
func TestRecordCancel(t *testing.T) {
	n := 0
	m := methods{rec: fakeRecorder{cancelled: &n}}
	if err := m.RecordCancel(":1.5"); err != nil || n != 1 {
		t.Errorf("RecordCancel: %v, %d calls", err, n)
	}
	m = methods{rec: fakeRecorder{cancel: extproto.NoRecording(), cancelled: &n}}
	if err := m.RecordCancel(":1.5"); err == nil || err.Name != ErrorPrefix+"NoRecording" {
		t.Errorf("RecordCancel without a recording: %v", err)
	}
	n = 0
	m = methods{rec: fakeRecorder{cancelled: &n}, caller: &callerCheck{fakePeer{uid: 1001}, 1000, statFn(nil)}}
	if err := m.RecordCancel(":1.9"); err == nil || n != 0 {
		t.Errorf("denied RecordCancel: %v, %d calls", err, n)
	}
}

// specs/profile-edit FR-912: the editing methods pass their arguments and
// results on; only the connection of the plan may remove; a denied caller
// changes nothing.
func TestEditMethods(t *testing.T) {
	var stopped string
	f := &fakeRestorer{id: "p1", remaining: 2}
	m := methods{rec: fakeRecorder{profile: &stopped, stop: daemon.StopResult{Path: "/p", Windows: 1}}, res: f, owner: &planOwner{},
		caller: &callerCheck{fakePeer{uid: 1000, pid: 42}, 1000, statFn(nil)}}
	m.RestorePlanProfile(":1.5", "work")

	if n, err := m.ProfileRemoveWindow(":1.5", "p1", 3); err != nil || n != 2 || f.gotID != "p1" || f.order != 3 {
		t.Errorf("ProfileRemoveWindow = %d, %v (%q %d)", n, err, f.gotID, f.order)
	}
	f.gotID = ""
	if _, err := m.ProfileRemoveWindow(":1.6", "p1", 3); err == nil || err.Name != ErrorPrefix+"PlanStale" || f.gotID != "" {
		t.Errorf("from another connection: %v", err)
	}
	if p, n, w, err := m.RecordStopAppend(":1.5", "work"); err != nil || stopped != "+work" || p != "/p" || n != 1 || w == nil {
		t.Errorf("RecordStopAppend = %q %d %#v %v, profile %q", p, n, w, err, stopped)
	}
	if err := m.ProfileDelete(":1.5", "work"); err != nil || f.deleted != "work" {
		t.Errorf("ProfileDelete: %v, %q", err, f.deleted)
	}

	f.err = daemon.ErrNoWindow
	if _, err := m.ProfileRemoveWindow(":1.5", "p1", 9); err == nil || err.Name != "org.freedesktop.DBus.Error.InvalidArgs" {
		t.Errorf("unknown order: %v", err)
	}
	f.err = errors.New("permission denied")
	if _, err := m.ProfileRemoveWindow(":1.5", "p1", 1); err == nil || err.Name != "org.freedesktop.DBus.Error.Failed" {
		t.Errorf("failed removal: %v", err)
	}
	if err := m.ProfileDelete(":1.5", "work"); err == nil || err.Name != "org.freedesktop.DBus.Error.Failed" || err.Body[0] != "permission denied" {
		t.Errorf("failed deletion: %v", err)
	}
	f.err, f.res = nil, extproto.RestoreActive()
	if err := m.ProfileDelete(":1.5", "work"); err == nil || err.Name != ErrorPrefix+"RestoreActive" {
		t.Errorf("deletion during a restore: %v", err)
	}

	m.caller.uid = 1
	stopped, f.gotID, f.deleted = "", "", ""
	_, e1 := m.ProfileRemoveWindow(":1.5", "p1", 1)
	_, _, _, e2 := m.RecordStopAppend(":1.5", "work")
	e3 := m.ProfileDelete(":1.5", "work")
	for _, e := range []*dbus.Error{e1, e2, e3} {
		if e == nil || e.Name != AccessDenied {
			t.Errorf("denied caller: %v", e)
		}
	}
	if stopped+f.gotID+f.deleted != "" {
		t.Error("denied caller changed something")
	}
}

// specs/profile-reorder FR-1007, FR-1009: only the connection of the plan may
// reorder; a bad order is InvalidArgs; a denied caller changes nothing.
func TestProfileReorder(t *testing.T) {
	f := &fakeRestorer{id: "p1"}
	m := methods{rec: fakeRecorder{}, res: f, owner: &planOwner{},
		caller: &callerCheck{fakePeer{uid: 1000, pid: 42}, 1000, statFn(nil)}}
	m.RestorePlanProfile(":1.5", "work")
	expect := func(what string, err *dbus.Error, want string) {
		t.Helper()
		if (err == nil) != (want == "") || (err != nil && err.Name != want) {
			t.Errorf("%s: %v, want %q", what, err, want)
		}
	}

	expect("reorder", m.ProfileReorder(":1.5", "p1", []uint32{2, 1}), "")
	if f.gotID != "p1" || len(f.orders) != 2 || f.orders[0] != 2 {
		t.Errorf("arguments: %q %v", f.gotID, f.orders)
	}
	f.gotID = ""
	expect("another connection", m.ProfileReorder(":1.6", "p1", []uint32{2, 1}), ErrorPrefix+"PlanStale")
	m.caller.uid = 1
	expect("denied caller", m.ProfileReorder(":1.5", "p1", []uint32{2, 1}), AccessDenied)
	if f.gotID != "" {
		t.Error("refused call reached the restorer")
	}
	m.caller.uid = 1000
	f.err = daemon.ErrOrder
	expect("bad order", m.ProfileReorder(":1.5", "p1", nil), "org.freedesktop.DBus.Error.InvalidArgs")
	f.err, f.res = nil, extproto.RestoreActive()
	expect("during a restore", m.ProfileReorder(":1.5", "p1", []uint32{2, 1}), ErrorPrefix+"RestoreActive")
}

// specs/autostart-profile FR-1102: the setting, its errors and the caller
// check; the warnings array is never nil.
func TestAutostartMethods(t *testing.T) {
	f := &fakeRestorer{autostart: "coding-work", cleared: "old"}
	m := methods{rec: fakeRecorder{}, res: f, owner: &planOwner{},
		caller: &callerCheck{fakePeer{uid: 1000, pid: 42}, 1000, statFn(nil)}}
	p, c, w, err := m.AutostartGet(":1.5")
	if err != nil || p != "coding-work" || c != "old" || w == nil {
		t.Errorf("AutostartGet = %q %q %v %v", p, c, w, err)
	}
	if err := m.AutostartSet(":1.5", "writing"); err != nil || f.autostart != "writing" {
		t.Errorf("AutostartSet: %v, %q", err, f.autostart)
	}
	f.res = extproto.RecordingMissing("profile x: /s/preppy/profiles/x.json")
	if err := m.AutostartSet(":1.5", "x"); err == nil || err.Name != ErrorPrefix+"RecordingMissing" {
		t.Errorf("missing profile: %v", err)
	}
	f.res, f.err = extproto.Result{}, errors.New("disk full")
	if err := m.AutostartSet(":1.5", "x"); err == nil || err.Name != "org.freedesktop.DBus.Error.Failed" {
		t.Errorf("write error: %v", err)
	}
	if _, _, w, err := m.AutostartGet(":1.5"); err == nil || err.Name != "org.freedesktop.DBus.Error.Failed" || w == nil {
		t.Errorf("read error: %v %v", err, w)
	}

	f.err, f.set = nil, false
	m.caller.uid = 1
	if _, _, _, err := m.AutostartGet(":1.5"); err == nil || err.Name != AccessDenied {
		t.Errorf("denied get: %v", err)
	}
	if err := m.AutostartSet(":1.5", "a"); err == nil || err.Name != AccessDenied || f.set {
		t.Errorf("denied set: %v, reached the restorer %v", err, f.set)
	}
}
