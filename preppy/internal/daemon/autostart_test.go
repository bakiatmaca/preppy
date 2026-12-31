// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bakiatmaca/preppy/preppy/internal/autostart"
)

// autoEnv is a restEnv with a temporary XDG_CONFIG_HOME for the setting.
func autoEnv(t *testing.T) (*restEnv, string, string) {
	t.Helper()
	e := newRestEnv(t)
	config := t.TempDir()
	getenv := e.r.deps.Getenv
	e.r.deps.Getenv = func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return config
		}
		return getenv(k)
	}
	setting, entry, err := autostart.Paths(e.r.deps.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	return e, setting, entry
}

func autostartGet(t *testing.T, r *Restorer) (string, string, []string) {
	t.Helper()
	p, c, w, err := r.AutostartGet()
	if err != nil {
		t.Fatal(err)
	}
	return p, c, w
}

// AC-1102: set and get; a missing profile is RecordingMissing and an invalid
// name ProfileInvalid, nothing written; "" turns it off.
func TestAutostartSetGet(t *testing.T) {
	e, setting, entry := autoEnv(t)
	e.writeProfile(t, "profiles/coding-work.json", rw(1, "a.desktop", "Virtual-1", 0, 0, 0))

	if p, c, w := autostartGet(t, e.r); p != "" || c != "" || len(w) != 0 {
		t.Errorf("off: %q %q %v", p, c, w)
	}
	r, err := e.r.AutostartSet("coding-work")
	expectName(t, "set", r, "")
	if err != nil {
		t.Fatal(err)
	}
	if p, c, _ := autostartGet(t, e.r); p != "coding-work" || c != "" {
		t.Errorf("after set: %q %q", p, c)
	}
	if !exists(entry) {
		t.Error("no autostart entry")
	}

	r, _ = e.r.AutostartSet("writing")
	expectName(t, "missing profile", r, "RecordingMissing")
	if !strings.Contains(r.Message(), "writing") {
		t.Errorf("message %q does not name the profile", r.Message())
	}
	r, _ = e.r.AutostartSet("Coding Work")
	expectName(t, "invalid name", r, "ProfileInvalid")
	if p, _, _ := autostartGet(t, e.r); p != "coding-work" {
		t.Errorf("a refused set changed the setting: %q", p)
	}

	r, err = e.r.AutostartSet("")
	expectName(t, "off", r, "")
	if err != nil || exists(setting) || exists(entry) {
		t.Errorf("off: %v; files %v %v", err, exists(setting), exists(entry))
	}
}

// The default profile also counts at the old place (record FR-213).
func TestAutostartSetDefault(t *testing.T) {
	e, _, _ := autoEnv(t)
	r, _ := e.r.AutostartSet("default")
	expectName(t, "no default", r, "RecordingMissing")
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	r, err := e.r.AutostartSet("default")
	expectName(t, "default", r, "")
	if err != nil {
		t.Fatal(err)
	}
}

// AutostartSet during a restore changes nothing (protocol §3.5).
func TestAutostartSetRestoreActive(t *testing.T) {
	e, setting, _ := autoEnv(t)
	e.writeProfile(t, "profiles/a.json", rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	release, ok := e.r.Exclusive()
	if !ok {
		t.Fatal("Exclusive")
	}
	r, _ := e.r.AutostartSet("a")
	expectName(t, "during a restore", r, "RestoreActive")
	if exists(setting) {
		t.Error("written during a restore")
	}
	if _, _, _, err := e.r.AutostartGet(); err != nil {
		t.Errorf("get during a restore: %v", err)
	}
	release()
}

// AC-1105 (setting part): a profile file removed by hand clears the setting
// at the next AutostartGet and names it once.
func TestAutostartGetClearsMissing(t *testing.T) {
	e, setting, entry := autoEnv(t)
	e.writeProfile(t, "profiles/coding-work.json", rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	e.r.AutostartSet("coding-work")
	os.Remove(filepath.Join(e.cfg, "preppy", "profiles", "coding-work.json"))

	if p, c, _ := autostartGet(t, e.r); p != "" || c != "coding-work" {
		t.Errorf("first get: %q %q", p, c)
	}
	if exists(setting) || exists(entry) {
		t.Error("files left")
	}
	if p, c, _ := autostartGet(t, e.r); p != "" || c != "" {
		t.Errorf("second get: %q %q", p, c)
	}
}

// AC-1101: an unreadable setting is off with a warning and is kept.
func TestAutostartGetUnreadable(t *testing.T) {
	e, setting, _ := autoEnv(t)
	os.MkdirAll(filepath.Dir(setting), 0o700)
	os.WriteFile(setting, []byte("{"), 0o600)
	p, c, w := autostartGet(t, e.r)
	if p != "" || c != "" || len(w) != 1 {
		t.Errorf("get: %q %q %v", p, c, w)
	}
	if got, _ := os.ReadFile(setting); string(got) != "{" {
		t.Error("file changed")
	}
}

// AC-1104 (GUI path): deleting the autostart profile turns autostart off;
// deleting another one does not; a new profile of the same name does not
// turn it on again.
func TestDeleteProfileClearsAutostart(t *testing.T) {
	e, setting, entry := autoEnv(t)
	e.writeProfile(t, "profiles/coding-work.json", rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	e.writeProfile(t, "profiles/writing.json", rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	e.r.AutostartSet("coding-work")

	if r, err := e.r.DeleteProfile("writing"); r.Name() != "" || err != nil {
		t.Fatalf("delete writing: %s %v", r.Name(), err)
	}
	if p, _, _ := autostartGet(t, e.r); p != "coding-work" {
		t.Errorf("another profile changed the setting: %q", p)
	}
	if r, err := e.r.DeleteProfile("coding-work"); r.Name() != "" || err != nil {
		t.Fatalf("delete coding-work: %s %v", r.Name(), err)
	}
	if exists(setting) || exists(entry) {
		t.Error("autostart still on")
	}
	e.writeProfile(t, "profiles/coding-work.json", rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	if p, c, _ := autostartGet(t, e.r); p != "" || c != "" {
		t.Errorf("a new profile of the same name: %q %q", p, c)
	}
}

// AC-1113: no plan while a recording is open, for every profile.
func TestPlanWhileRecording(t *testing.T) {
	e := newRestEnv(t)
	e.write(t, rw(1, "a.desktop", "Virtual-1", 0, 0, 0))
	open := true
	e.r.deps.RecordingOpen = func() bool { return open }
	_, _, _, r := e.r.Plan("default", 0)
	expectName(t, "recording open", r, "RecordingActive")
	if len(e.launcher.launched) != 0 {
		t.Errorf("launched %v", e.launcher.launched)
	}
	open = false
	id, _, _, r := e.r.Plan("default", 0)
	expectName(t, "recording closed", r, "")
	if id == "" {
		t.Error("no plan id")
	}
}
