// SPDX-License-Identifier: GPL-2.0-or-later

package service

import (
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
}

func (f fakeRecorder) Start() extproto.Result                     { return f.start }
func (f fakeRecorder) Stop() (daemon.StopResult, extproto.Result) { return f.stop, f.res }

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

type fakeRestorer struct {
	id      string
	plan    restore.Plan
	results []restore.Result
	warns   []string
	res     extproto.Result
	gotID   string
}

func (f *fakeRestorer) Plan() (string, restore.Plan, []string, extproto.Result) {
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
