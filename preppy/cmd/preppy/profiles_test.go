// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bakiatmaca/preppy/preppy/internal/autostart"
	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

// TestMain keeps every test of the command away from the user's recordings.
func TestMain(m *testing.M) {
	d, err := os.MkdirTemp("", "preppy-cli-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("XDG_STATE_HOME", d)
	os.Setenv("XDG_CONFIG_HOME", d)
	code := m.Run()
	os.RemoveAll(d)
	os.Exit(code)
}

// withProfiles makes a state directory with the given profiles, each an hour
// older than the one before. It returns the path function.
func withProfiles(t *testing.T, names ...string) func(string) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("XDG_STATE_HOME", d)
	t.Setenv("XDG_CONFIG_HOME", d+"/cfg")
	path := func(name string) string {
		if name == "default" {
			return filepath.Join(d, "preppy", "recording.json")
		}
		return filepath.Join(d, "preppy", "profiles", name+".json")
	}
	app := "a.desktop"
	for i, n := range names {
		data := record.Encode(record.Recording{Windows: []record.Window{{Order: 1, AppID: &app}}}, time.Unix(0, 0))
		if err := record.Write(path(n), data); err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 12, 17, 12-i, 30, 0, 0, time.Local)
		os.Chtimes(path(n), at, at)
	}
	return path
}

const wantList = `Profiles:
  1. default      2026-12-17 12:30  1 window(s)
  2. coding-work  2026-12-17 11:30  1 window(s)
  3. writing      2026-12-17 10:30  1 window(s)
`

// planned is the profile RestorePlanProfile was called with, "" if it was not.
func planned(s *fakeSession) string {
	for i, c := range s.calls {
		if c == "RestorePlanProfile" {
			return s.args[i][0].(string)
		}
	}
	return ""
}

// AC-606: the list needs no daemon.
func TestProfilesCommand(t *testing.T) {
	path := withProfiles(t, "default", "coding-work", "writing")
	os.WriteFile(path("writing"), []byte("{"), 0o600)
	at := time.Date(2026, 12, 17, 10, 30, 0, 0, time.Local)
	os.Chtimes(path("writing"), at, at)
	want := strings.NewReplacer("1. ", "", "2. ", "", "3. ", "", "10:30  1 window(s)", "10:30  unreadable").Replace(wantList)
	if code, out, errOut := runCLI([]string{"preppy", "profiles"}, nil, fmt.Errorf("connected")); code != 0 || out != want || errOut != "" {
		t.Errorf("code %d\n%s\nwant\n%s%s", code, out, want, errOut)
	}
	withProfiles(t)
	if code, out, _ := runCLI([]string{"preppy", "profiles"}, nil, fmt.Errorf("connected")); code != 0 || out != "No profiles.\n" {
		t.Errorf("none: code %d %q", code, out)
	}
}

// AC-605: the choice by number, by name and by Enter; the next line answers
// "Continue?"; a wrong answer asks again; EOF cancels.
func TestRestoreChoose(t *testing.T) {
	withProfiles(t, "default", "coding-work", "writing")
	const q = "Select a profile [1-3 or name, Enter = default]: "
	for in, want := range map[string]string{
		"2\ny\n": "coding-work", "writing\ny\n": "writing", "\ny\n": "default", "9\nx y\n0\n 3 \ny\n": "writing",
	} {
		s := restoreSession()
		code, out, errOut := runRestore([]string{"pprestore"}, in, s)
		if code != 0 || planned(s) != want || !strings.HasPrefix(out, wantList+q) || !strings.Contains(out, "Profile: "+want+"\nRestore plan") ||
			!strings.HasSuffix(out, wantResult) || strings.Count(out, q) != strings.Count(in, "\n")-1 {
			t.Errorf("%q: code %d profile %q\n%s%s", in, code, planned(s), out, errOut)
		}
	}
	for _, in := range []string{"", "9"} {
		s := restoreSession()
		if code, out, _ := runRestore([]string{"pprestore"}, in, s); code != 0 || out != wantList+q+"\nCancelled\n" || len(s.calls) != 0 {
			t.Errorf("EOF after %q: code %d calls %q\n%s", in, code, s.calls, out)
		}
	}
	// Without a default profile Enter cancels.
	withProfiles(t, "coding-work", "writing")
	s := restoreSession()
	if code, out, _ := runRestore([]string{"pprestore"}, "\n", s); code != 0 || !strings.HasSuffix(out, "Enter = cancel]: Cancelled\n") || len(s.calls) != 0 {
		t.Errorf("Enter without default: code %d calls %q\n%s", code, s.calls, out)
	}
}

// AC-604, AC-605b, AC-605c: a named profile, a single profile and --yes ask
// nothing about the profile.
func TestRestoreProfileWithoutQuestion(t *testing.T) {
	for _, c := range []struct {
		have []string
		args []string
		want string
	}{
		{[]string{"default", "coding-work"}, []string{"coding-work", "--dry-run"}, "coding-work"},
		{[]string{"default", "coding-work"}, []string{"--dry-run", "writing"}, "writing"}, // the daemon reports it missing
		{[]string{"default", "coding-work"}, []string{"--yes"}, "default"},
		{[]string{"coding-work"}, []string{"--dry-run"}, "coding-work"},
		{nil, []string{"--dry-run"}, "default"},
	} {
		withProfiles(t, c.have...)
		s := restoreSession()
		code, out, _ := runRestore(append([]string{"pprestore"}, c.args...), "", s)
		if code != 0 || planned(s) != c.want || !strings.HasPrefix(out, "Profile: "+c.want+"\n") {
			t.Errorf("%q with %q: code %d profile %q\n%s", c.args, c.have, code, planned(s), out)
		}
	}
	withProfiles(t, "coding-work", "writing")
	s := restoreSession()
	code, out, errOut := runRestore([]string{"pprestore", "--yes"}, "", s)
	if code != 17 || out != "" || len(s.calls) != 0 || !strings.Contains(errOut, "coding-work, writing") {
		t.Errorf("--yes without default: code %d calls %q out %q err %q", code, s.calls, out, errOut)
	}
}

// AC-603, AC-603b, AC-603c: what is asked before the daemon is called.
func TestSaveStopProfile(t *testing.T) {
	const q = "Profile coding-work already exists. Overwrite? [y/N] "
	for _, c := range []struct {
		args  []string
		in    string
		want  string // the profile written, "" if none
		asked bool
	}{
		{nil, "", "default", false},
		{[]string{"default"}, "", "default", false},
		{[]string{"new-one"}, "", "new-one", false},
		{[]string{"coding-work"}, "y\n", "coding-work", true},
		{[]string{"coding-work"}, "n\n", "", true},
		{[]string{"coding-work"}, "\n", "", true},
		{[]string{"coding-work"}, "", "", true},
		{[]string{"coding-work", "--yes"}, "", "coding-work", false},
		{[]string{"--yes", "coding-work"}, "", "coding-work", false},
	} {
		withProfiles(t, "default", "coding-work")
		s := &fakeSession{minor: 4, body: []any{"/p", uint32(1), []string{}}}
		code, out, errOut := runRestore(append([]string{"ppsave", "stop"}, c.args...), c.in, s)
		got := ""
		if len(s.calls) > 0 {
			got = s.args[0][0].(string)
		}
		if code != 0 || got != c.want || strings.Contains(out, q) != c.asked || strings.HasSuffix(out, "Cancelled\n") != (c.want == "") || errOut != "" {
			t.Errorf("%q answer %q: code %d wrote %q out %q err %q", c.args, c.in, code, got, out, errOut)
		}
	}
}

// AC-601, AC-608: an invalid name ends with 21 before the daemon is
// connected; an older daemon is 7 without a call.
func TestProfileRefused(t *testing.T) {
	withProfiles(t, "default")
	for _, argv := range [][]string{{"ppsave", "stop"}, {"pprestore"}, {"ppsave", "forget"}} {
		for _, name := range []string{"Coding Work", "../x", "a--b", "a-", "iş", "", strings.Repeat("a", 65)} {
			code, out, errOut := runCLI(append(argv[:len(argv):len(argv)], name), nil, fmt.Errorf("connected"))
			if code != 21 || out != "" || !strings.HasPrefix(errOut, "preppy: Invalid profile name: ") {
				t.Errorf("%q %q: code %d out %q err %q", argv, name, code, out, errOut)
			}
		}
	}
	for _, argv := range [][]string{{"ppsave", "stop", "x"}, {"ppsave", "stop"}, {"pprestore", "x"}, {"pprestore"}} {
		s := &fakeSession{minor: 3}
		if code, _, errOut := runCLI(argv, s, nil); code != 7 || len(s.calls) != 0 || !strings.Contains(errOut, "1.4") {
			t.Errorf("%q with a 1.3 daemon: code %d calls %q err %q", argv, code, s.calls, errOut)
		}
	}
}

// AC-607: only the given profile is removed.
func TestForgetProfile(t *testing.T) {
	path := withProfiles(t, "default", "coding-work", "writing")
	left := func() (names []string) {
		for _, n := range []string{"default", "coding-work", "writing"} {
			if _, err := os.Stat(path(n)); err == nil {
				names = append(names, n)
			}
		}
		return names
	}
	for _, c := range []struct {
		args []string
		left []string
	}{
		{[]string{"ppsave", "forget", "coding-work"}, []string{"default", "writing"}},
		{[]string{"ppsave", "forget"}, []string{"writing"}},
	} {
		if code, out, _ := runCLI(c.args, nil, fmt.Errorf("connected")); code != 0 || !strings.HasPrefix(out, "Recording removed: ") || !reflect.DeepEqual(left(), c.left) {
			t.Errorf("%q: code %d out %q left %q", c.args, code, out, left())
		}
	}
}

// specs/autostart-profile AC-1110: the autostart profile is marked; an
// unreadable setting adds no mark and does not change the list.
func TestProfilesAutostartMark(t *testing.T) {
	withProfiles(t, "default", "coding-work", "writing")
	if err := autostart.Set(os.Getenv, "coding-work"); err != nil {
		t.Fatal(err)
	}
	plain := strings.NewReplacer("1. ", "", "2. ", "", "3. ", "").Replace(wantList)
	want := strings.Replace(plain, "11:30  1 window(s)", "11:30  1 window(s)  (autostart)", 1)
	if code, out, errOut := runCLI([]string{"preppy", "profiles"}, nil, fmt.Errorf("connected")); code != 0 || out != want || errOut != "" {
		t.Errorf("code %d\n%s\nwant\n%s%s", code, out, want, errOut)
	}
	setting, _, _ := autostart.Paths(os.Getenv)
	os.WriteFile(setting, []byte("{"), 0o600)
	if code, out, errOut := runCLI([]string{"preppy", "profiles"}, nil, fmt.Errorf("connected")); code != 0 || out != plain || errOut != "" {
		t.Errorf("unreadable setting: code %d\n%s%s", code, out, errOut)
	}
}

// specs/autostart-profile AC-1104 (CLI path): ppsave forget of the autostart
// profile turns autostart off, also when its file is already gone; another
// profile leaves it on; saving the profile again does not turn it on.
func TestForgetAutostart(t *testing.T) {
	path := withProfiles(t, "default", "coding-work", "writing")
	autostart.Set(os.Getenv, "coding-work")
	setting, entry, _ := autostart.Paths(os.Getenv)

	if code, out, _ := runCLI([]string{"ppsave", "forget", "writing"}, nil, fmt.Errorf("connected")); code != 0 || strings.Contains(out, "Autostart turned off") {
		t.Errorf("another profile: code %d %q", code, out)
	}
	if p, _, _ := autostart.Load(os.Getenv); p != "coding-work" {
		t.Errorf("another profile changed the setting: %q", p)
	}
	code, out, _ := runCLI([]string{"ppsave", "forget", "coding-work"}, nil, fmt.Errorf("connected"))
	if code != 0 || !strings.HasSuffix(out, "Autostart turned off.\n") {
		t.Errorf("autostart profile: code %d %q", code, out)
	}
	for _, p := range []string{setting, entry} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s left", p)
		}
	}
	app := "a.desktop"
	record.Write(path("coding-work"), record.Encode(record.Recording{Windows: []record.Window{{Order: 1, AppID: &app}}}, time.Unix(0, 0)))
	if p, _, _ := autostart.Load(os.Getenv); p != "" {
		t.Errorf("a new profile of the same name: %q", p)
	}

	// The file was removed by hand before ppsave forget.
	autostart.Set(os.Getenv, "coding-work")
	os.Remove(path("coding-work"))
	code, out, _ = runCLI([]string{"ppsave", "forget", "coding-work"}, nil, fmt.Errorf("connected"))
	if code != 0 || out != "No recording to remove.\nAutostart turned off.\n" {
		t.Errorf("no file: code %d %q", code, out)
	}
}
