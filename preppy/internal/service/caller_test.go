// SPDX-License-Identifier: GPL-2.0-or-later

package service

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/restore"
)

type fakePeer struct {
	uid, pid uint32
	err      error
}

func (f fakePeer) UnixUser(context.Context, string) (uint32, error)  { return f.uid, f.err }
func (f fakePeer) ProcessID(context.Context, string) (uint32, error) { return f.pid, f.err }

func statFn(paths map[string]error) func(string) (fs.FileInfo, error) {
	return func(p string) (fs.FileInfo, error) {
		if err, ok := paths[p]; ok {
			return nil, err
		}
		return nil, fs.ErrNotExist
	}
}

// Security audit V-01: another uid, a Flatpak sandbox, an uninspectable
// process or a failed bus query is denied.
func TestCallerCheck(t *testing.T) {
	sandboxed := map[string]error{"/proc/42/root/.flatpak-info": nil}
	hidden := map[string]error{"/proc/42/root/.flatpak-info": os.ErrPermission}
	cases := []struct {
		name  string
		c     callerCheck
		allow bool
	}{
		{"same user", callerCheck{fakePeer{uid: 1000, pid: 42}, 1000, statFn(nil)}, true},
		{"other user", callerCheck{fakePeer{uid: 1001, pid: 42}, 1000, statFn(nil)}, false},
		{"flatpak", callerCheck{fakePeer{uid: 1000, pid: 42}, 1000, statFn(sandboxed)}, false},
		{"no access", callerCheck{fakePeer{uid: 1000, pid: 42}, 1000, statFn(hidden)}, false},
		{"bus error", callerCheck{fakePeer{err: errors.New("x")}, 1000, statFn(nil)}, false},
	}
	for _, tc := range cases {
		err := tc.c.check(":1.5")
		if (err == nil) != tc.allow {
			t.Errorf("%s: err = %v; allow %v", tc.name, err, tc.allow)
		}
		if err != nil && err.Name != AccessDenied {
			t.Errorf("%s: error name %q", tc.name, err.Name)
		}
	}
	if err := (&callerCheck{fakePeer{uid: 1000}, 1000, statFn(nil)}).check(""); err == nil {
		t.Error("empty sender allowed")
	}
}

// A denied caller gets no plan and starts nothing.
func TestMethodsDenied(t *testing.T) {
	f := &fakeRestorer{id: "p1"}
	m := methods{rec: fakeRecorder{}, res: f, owner: &planOwner{},
		caller: &callerCheck{fakePeer{uid: 1001}, 1000, statFn(nil)}}
	if id, _, _, err := m.RestorePlan(":1.9"); err == nil || id != "" {
		t.Errorf("RestorePlan = %q, %v", id, err)
	}
	if _, _, err := m.RestoreRun(":1.9", "p1"); err == nil || f.gotID != "" {
		t.Errorf("RestoreRun: err %v, ran %q", err, f.gotID)
	}
	if err := m.RecordStart(":1.9"); err == nil {
		t.Error("RecordStart allowed")
	}
	if _, _, _, err := m.RecordStop(":1.9"); err == nil {
		t.Error("RecordStop allowed")
	}
}

// Security audit V-01: only the connection that made the plan can run it.
func TestRestoreRunOwner(t *testing.T) {
	f := &fakeRestorer{id: "p1", plan: restore.Plan{}}
	m := methods{rec: fakeRecorder{}, res: f, owner: &planOwner{}}
	if _, _, _, err := m.RestorePlan(":1.5"); err != nil {
		t.Fatal(err)
	}
	_, _, err := m.RestoreRun(":1.6", "p1")
	if err == nil || err.Name != ErrorPrefix+"PlanStale" || f.gotID != "" {
		t.Errorf("other sender: err %v, ran %q", err, f.gotID)
	}
	if _, _, err := m.RestoreRun(dbus.Sender(":1.5"), "p1"); err != nil || f.gotID != "p1" {
		t.Errorf("owner: err %v, ran %q", err, f.gotID)
	}
}
