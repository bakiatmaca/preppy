// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	recording "github.com/bakiatmaca/preppy/preppy/internal/record"
)

func mustLoad(t *testing.T, path string) recording.Loaded {
	t.Helper()
	l, err := recording.Load(mustRead(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

// AC-902, AC-903: one window goes, the rest and recorded_at stay; the plan is
// stale afterwards; removing the last window deletes the file.
func TestRemoveWindow(t *testing.T) {
	e := newRestEnv(t)
	e.writeProfile(t, "profiles/work.json", rw(1, "edit.desktop", "Virtual-1", 0, 0, 0), rw(2, "files.desktop", "Virtual-1", 9, 9, 1))
	path := filepath.Join(e.cfg, "preppy", "profiles", "work.json")
	before := mustLoad(t, path)

	id, _, _, r := e.r.Plan("work", 0)
	expectName(t, "Plan", r, "")
	if _, _, err := e.r.RemoveWindow(id, 7); !errors.Is(err, ErrNoWindow) {
		t.Errorf("unknown order: %v", err)
	}
	n, r, err := e.r.RemoveWindow(id, 1)
	expectName(t, "RemoveWindow", r, "")
	after := mustLoad(t, path)
	if err != nil || n != 1 || len(after.Windows) != 1 || *after.Windows[0].AppID != "files.desktop" || after.Windows[0].Order != 1 ||
		after.Windows[0].FrameRect != before.Windows[1].FrameRect || !after.RecordedAt.Equal(before.RecordedAt) {
		t.Errorf("after removal: %d, %v, %+v", n, err, after)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	_, r, _ = e.r.RemoveWindow(id, 1)
	expectName(t, "same plan again", r, "PlanStale")

	id, _, _, _ = e.r.Plan("work", 0)
	n, r, err = e.r.RemoveWindow(id, 1)
	expectName(t, "last window", r, "")
	if n != 0 || err != nil || exists(path) {
		t.Errorf("last window: %d, %v, file exists %v", n, err, exists(path))
	}
}

// AC-904, FR-902 (write error), AC-912: nothing is written.
func TestRemoveWindowRefused(t *testing.T) {
	e := newRestEnv(t)
	a, b := rw(1, "a.desktop", "Virtual-1", 0, 0, 0), rw(2, "b.desktop", "Virtual-1", 0, 0, 1)
	e.write(t, a, b)
	path := filepath.Join(e.cfg, "preppy", "recording.json")
	id, _, _, _ := e.r.Plan("default", 0)

	release, ok := e.r.Exclusive()
	if !ok {
		t.Fatal("not free")
	}
	_, r, _ := e.r.RemoveWindow(id, 1)
	expectName(t, "during a restore", r, "RestoreActive")
	r, _ = e.r.DeleteProfile("default")
	expectName(t, "delete during a restore", r, "RestoreActive")
	release()

	good := e.r.deps.Write
	e.r.deps.Write = func(string, []byte) error { return errors.New("disk full") }
	before := mustRead(t, path)
	_, r, _ = e.r.RemoveWindow(id, 1)
	expectName(t, "write error", r, "RecordWriteFailed")
	e.r.deps.Write = good

	e.clock.Sleep(PlanTTL + 1)
	_, r, _ = e.r.RemoveWindow(id, 1)
	expectName(t, "expired", r, "PlanStale")
	if !bytes.Equal(before, mustRead(t, path)) {
		t.Error("file changed")
	}

	id, _, _, _ = e.r.Plan("default", 0)
	e.write(t, b)
	_ = os.WriteFile(path, append(mustRead(t, path), '\n'), 0o600)
	before = mustRead(t, path)
	_, r, _ = e.r.RemoveWindow(id, 1)
	expectName(t, "file changed", r, "PlanStale")
	if !bytes.Equal(before, mustRead(t, path)) {
		t.Error("changed file written")
	}
}

// specs/profile-reorder AC-1005: the next plan has the new order; the rest,
// recorded_at included, stays; the plan is stale afterwards.
func TestReorder(t *testing.T) {
	e := newRestEnv(t)
	e.writeProfile(t, "profiles/work.json", rw(1, "a.desktop", "Virtual-1", 1, 1, 0), rw(2, "b.desktop", "Virtual-1", 2, 2, 1),
		rw(3, "c.desktop", "Virtual-1", 3, 3, 2))
	path := filepath.Join(e.cfg, "preppy", "profiles", "work.json")
	before := mustLoad(t, path)

	id, _, _, _ := e.r.Plan("work", 0)
	r, err := e.r.Reorder(id, []uint32{2, 3, 1})
	expectName(t, "Reorder", r, "")
	after := mustLoad(t, path)
	if err != nil || len(after.Windows) != 3 || !after.RecordedAt.Equal(before.RecordedAt) {
		t.Fatalf("after: %v, %+v", err, after)
	}
	for i, was := range []int{1, 2, 0} {
		w := before.Windows[was]
		w.Order, w.StableSequence = i+1, before.Windows[i].StableSequence
		if !reflect.DeepEqual(after.Windows[i], w) {
			t.Errorf("window %d = %+v; want %+v", i+1, after.Windows[i], w)
		}
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	r, _ = e.r.Reorder(id, []uint32{1, 2, 3})
	expectName(t, "same plan again", r, "PlanStale")

	_, plan, _, _ := e.r.Plan("work", 0)
	var apps string
	for _, en := range plan.Entries {
		apps += en.AppID() + " "
	}
	if apps != "b.desktop c.desktop a.desktop " {
		t.Errorf("new plan: %s", apps)
	}
}

// specs/profile-reorder AC-1007…AC-1009: nothing is written.
func TestReorderRefused(t *testing.T) {
	e := newRestEnv(t)
	a, b := rw(1, "a.desktop", "Virtual-1", 0, 0, 0), rw(2, "b.desktop", "Virtual-1", 0, 0, 1)
	e.write(t, a, b)
	path := filepath.Join(e.cfg, "preppy", "recording.json")
	before := mustRead(t, path)
	id, _, _, _ := e.r.Plan("default", 0)
	swap := []uint32{2, 1}

	release, ok := e.r.Exclusive()
	if !ok {
		t.Fatal("not free")
	}
	r, _ := e.r.Reorder(id, swap)
	expectName(t, "during a restore", r, "RestoreActive")
	release()

	for _, bad := range [][]uint32{nil, {1}, {1, 1}, {1, 3}} {
		if _, err := e.r.Reorder(id, bad); !errors.Is(err, ErrOrder) {
			t.Errorf("Reorder(%v): %v", bad, err)
		}
	}

	good := e.r.deps.Write
	e.r.deps.Write = func(string, []byte) error { return errors.New("disk full") }
	r, _ = e.r.Reorder(id, swap)
	expectName(t, "write error", r, "RecordWriteFailed")
	e.r.deps.Write = good

	r, _ = e.r.Reorder("nope", swap)
	expectName(t, "unknown plan", r, "PlanStale")
	e.clock.Sleep(PlanTTL + 1)
	r, _ = e.r.Reorder(id, swap)
	expectName(t, "expired", r, "PlanStale")

	id, _, _, _ = e.r.Plan("default", 0)
	before = append(before, '\n')
	_ = os.WriteFile(path, before, 0o600)
	r, _ = e.r.Reorder(id, swap)
	expectName(t, "file changed", r, "PlanStale")
	if !bytes.Equal(before, mustRead(t, path)) {
		t.Error("file changed by a refused call")
	}

	id, _, _, _ = e.r.Plan("default", 0)
	_ = os.Remove(path)
	r, _ = e.r.Reorder(id, swap)
	expectName(t, "file removed", r, "PlanStale")
	if exists(path) {
		t.Error("file created")
	}
}

// AC-911, AC-912: only the given profile; a missing one is fine; default also
// at the old place.
func TestDeleteProfile(t *testing.T) {
	e := newRestEnv(t)
	old := t.TempDir()
	getenv := e.r.deps.Getenv
	e.r.deps.Getenv = func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return old
		}
		return getenv(k)
	}
	e.writeProfile(t, "profiles/work.json", rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	work, legacy := filepath.Join(e.cfg, "preppy", "profiles", "work.json"), filepath.Join(old, "preppy", "recording.json")
	os.MkdirAll(filepath.Dir(legacy), 0o700)
	os.WriteFile(legacy, []byte("{}"), 0o600)

	if r, err := e.r.DeleteProfile("default"); r.Name() != "" || err != nil || exists(legacy) || !exists(work) {
		t.Errorf("default: %s, %v", r.Name(), err)
	}
	for range 2 {
		if r, err := e.r.DeleteProfile("work"); r.Name() != "" || err != nil || exists(work) {
			t.Errorf("work: %s, %v", r.Name(), err)
		}
	}
	r, _ := e.r.DeleteProfile("../x")
	expectName(t, "invalid name", r, "ProfileInvalid")
	os.MkdirAll(filepath.Join(work, "x"), 0o700) // a non-empty directory cannot be removed
	if _, err := e.r.DeleteProfile("work"); err == nil {
		t.Error("failed deletion: no error")
	}
}

// AC-907, AC-907b: the new window goes after the stored ones, which stay as
// they are, also if they have higher sequence numbers.
func TestRecorderAppend(t *testing.T) {
	e := newRecEnv(t)
	e.recorder.Start()
	e.openWindow("3312616037", 900)
	if _, r := e.recorder.Stop("work"); r.Name() != "" {
		t.Fatal(r.Message())
	}
	path := filepath.Join(e.cfg, "preppy", "profiles", "work.json")
	before := mustLoad(t, path)

	e.recorder.Start()
	e.openWindow("3312616038", 5)
	res, r := e.recorder.Append("work")
	expectName(t, "Append", r, "")
	after := mustLoad(t, path)
	if res.Windows != 1 || res.Path != path || len(after.Windows) != 2 || after.Windows[1].StableSequence <= 900 ||
		!after.RecordedAt.Equal(before.RecordedAt) || e.recorder.Open() {
		t.Errorf("result %+v, file %+v", res, after)
	}
	after.Windows = after.Windows[:1]
	if !bytes.Equal(recording.Encode(after.Recording, after.RecordedAt), recording.Encode(before.Recording, before.RecordedAt)) {
		t.Error("stored window or monitors changed")
	}
	if exists(e.file()) {
		t.Error("default profile written")
	}
}

// AC-908, AC-912: what keeps the recording open and what closes it; the file
// never changes.
func TestRecorderAppendRefused(t *testing.T) {
	e := newRecEnv(t)
	_, r := e.recorder.Append("work")
	expectName(t, "no recording", r, "NoRecording")
	_, r = e.recorder.Append("../x")
	expectName(t, "invalid name", r, "ProfileInvalid")

	e.recorder.Start()
	_, r = e.recorder.Append("work")
	expectName(t, "missing profile", r, "RecordingMissing")
	path := filepath.Join(e.cfg, "preppy", "profiles", "work.json")
	if exists(path) || !e.recorder.Open() {
		t.Error("missing profile: file created or recording closed")
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	os.WriteFile(path, []byte("{"), 0o600)
	_, r = e.recorder.Append("work")
	expectName(t, "unreadable profile", r, "RecordingInvalid")
	e.recorder.deps.Exclusive = func() (func(), bool) { return nil, false }
	_, r = e.recorder.Append("work")
	expectName(t, "during a restore", r, "RestoreActive")
	if !e.recorder.Open() {
		t.Error("recording closed")
	}

	released := 0
	e.recorder.deps.Exclusive = func() (func(), bool) { return func() { released++ }, true }
	e.openWindow("3312616037", 3)
	if _, r = e.recorder.Stop("work"); r.Name() != "" {
		t.Fatal(r.Message())
	}
	before := mustRead(t, path)
	e.recorder.Start()
	_, r = e.recorder.Append("work")
	expectName(t, "no new window", r, extproto.NothingRecorded().Name())
	if e.recorder.Open() {
		t.Error("open after NothingRecorded")
	}
	e.recorder.Start()
	e.openWindow("3312616038", 4)
	e.writeErr = errors.New("disk full")
	_, r = e.recorder.Append("work")
	expectName(t, "write error", r, "RecordWriteFailed")
	if e.recorder.Open() || released != 2 || !bytes.Equal(before, mustRead(t, path)) {
		t.Errorf("after a write error: open %v, released %d", e.recorder.Open(), released)
	}
}
