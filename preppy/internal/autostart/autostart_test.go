// SPDX-License-Identifier: GPL-2.0-or-later

package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// env is a getenv with temporary config and state directories; nothing
// touches the user's files.
func env(t *testing.T) (getenv func(string) string, config, state string) {
	t.Helper()
	root := t.TempDir()
	config = filepath.Join(root, "config")
	state = filepath.Join(root, "state")
	vars := map[string]string{"XDG_CONFIG_HOME": config, "XDG_STATE_HOME": state, "HOME": filepath.Join(root, "home")}
	return func(k string) string { return vars[k] }, config, state
}

// profile writes a (dummy) profile file.
func profile(t *testing.T, state, name string) string {
	t.Helper()
	p := filepath.Join(state, "preppy", "profiles", name+".json")
	if name == "default" {
		p = filepath.Join(state, "preppy", "recording.json")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func load(t *testing.T, getenv func(string) string) (string, string) {
	t.Helper()
	p, warn, err := Load(getenv)
	if err != nil {
		t.Fatal(err)
	}
	return p, warn
}

func TestPaths(t *testing.T) {
	getenv, config, _ := env(t)
	s, e, err := Paths(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if s != filepath.Join(config, "preppy", "autostart.json") || e != filepath.Join(config, "autostart", EntryName) {
		t.Errorf("paths = %s, %s", s, e)
	}
	home := func(k string) string { return map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": "rel"}[k] }
	if s, _, _ := Paths(home); s != "/h/.config/preppy/autostart.json" {
		t.Errorf("relative XDG_CONFIG_HOME: %s", s)
	}
	if _, _, err := Paths(func(string) string { return "" }); err == nil {
		t.Error("no HOME: want an error")
	}
}

// AC-1101: no file is off, without a warning.
func TestLoadMissing(t *testing.T) {
	getenv, _, _ := env(t)
	if p, warn := load(t, getenv); p != "" || warn != "" {
		t.Errorf("Load = %q, %q", p, warn)
	}
}

// AC-1101: an unreadable file is off with a warning and stays unchanged.
func TestLoadUnreadable(t *testing.T) {
	for name, content := range map[string]string{
		"invalid JSON":    "{",
		"unknown version": `{"version":2,"profile":"a"}`,
		"unknown field":   `{"version":1,"profile":"a","x":1}`,
		"invalid name":    `{"version":1,"profile":"Coding Work"}`,
		"empty name":      `{"version":1,"profile":""}`,
		"too large":       `{"version":1,"profile":"a"}` + strings.Repeat(" ", maxFileSize),
	} {
		t.Run(name, func(t *testing.T) {
			getenv, _, _ := env(t)
			s, _, _ := Paths(getenv)
			os.MkdirAll(filepath.Dir(s), 0o700)
			if err := os.WriteFile(s, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			p, warn := load(t, getenv)
			if p != "" || !strings.Contains(warn, "Autostart is off") {
				t.Errorf("Load = %q, %q", p, warn)
			}
			if got, _ := os.ReadFile(s); string(got) != content {
				t.Error("file changed")
			}
		})
	}
	t.Run("directory", func(t *testing.T) {
		getenv, _, _ := env(t)
		s, _, _ := Paths(getenv)
		os.MkdirAll(s, 0o700)
		if p, warn := load(t, getenv); p != "" || warn == "" {
			t.Errorf("Load = %q, %q", p, warn)
		}
	})
}

// AC-1101, AC-1103: Set writes a 0600 file in a 0700 directory and the entry;
// a 0755 autostart directory and its other files are not changed; Set("")
// removes both.
func TestSetAndClear(t *testing.T) {
	getenv, config, _ := env(t)
	auto := filepath.Join(config, "autostart")
	if err := os.MkdirAll(auto, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(auto, "other.desktop")
	os.WriteFile(other, []byte("other\n"), 0o644)

	if err := Set(getenv, "coding-work"); err != nil {
		t.Fatal(err)
	}
	if p, warn := load(t, getenv); p != "coding-work" || warn != "" {
		t.Errorf("Load = %q, %q", p, warn)
	}
	s, e, _ := Paths(getenv)
	if fi, _ := os.Stat(s); fi.Mode().Perm() != 0o600 {
		t.Errorf("setting mode = %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Dir(s)); fi.Mode().Perm() != 0o700 {
		t.Errorf("setting dir mode = %v", fi.Mode().Perm())
	}
	data, err := os.ReadFile(e)
	if err != nil || string(data) != Entry {
		t.Fatalf("entry = %q, %v", data, err)
	}
	for _, line := range []string{"Exec=preppy-gui --autostart", "TryExec=preppy-gui"} {
		if !strings.Contains(string(data), line+"\n") {
			t.Errorf("entry has no %q", line)
		}
	}
	if fi, _ := os.Stat(auto); fi.Mode().Perm() != 0o755 {
		t.Errorf("autostart dir mode = %v; want 0755", fi.Mode().Perm())
	}

	if err := Set(getenv, "writing"); err != nil {
		t.Fatal(err)
	}
	if p, _ := load(t, getenv); p != "writing" {
		t.Errorf("after a second Set: %q", p)
	}

	if err := Set(getenv, ""); err != nil {
		t.Fatal(err)
	}
	if exists(s) || exists(e) {
		t.Error("Set(\"\") left a file")
	}
	if got, _ := os.ReadFile(other); string(got) != "other\n" {
		t.Error("other file changed")
	}
	entries, _ := os.ReadDir(auto)
	if len(entries) != 1 {
		t.Errorf("autostart dir = %v; want only other.desktop", entries)
	}
	if err := Clear(getenv); err != nil {
		t.Errorf("Clear when off: %v", err)
	}
}

func TestSetInvalid(t *testing.T) {
	getenv, _, _ := env(t)
	for _, name := range []string{"Coding Work", "../x", "a--b"} {
		if err := Set(getenv, name); err == nil {
			t.Errorf("Set(%q): want an error", name)
		}
	}
	s, e, _ := Paths(getenv)
	if exists(s) || exists(e) {
		t.Error("an invalid name wrote a file")
	}
}

// An entry that cannot be written leaves the setting, never the entry alone
// (design D-3).
func TestSetEntryFails(t *testing.T) {
	getenv, config, _ := env(t)
	// A file where the autostart directory should be.
	os.MkdirAll(config, 0o700)
	os.WriteFile(filepath.Join(config, "autostart"), nil, 0o600)
	if err := Set(getenv, "a"); err == nil {
		t.Fatal("want an error")
	}
	if p, _ := load(t, getenv); p != "a" {
		t.Errorf("setting = %q; want it written before the entry", p)
	}
}

// AC-1104 (function): only the autostart profile clears the setting; an
// unreadable setting is not changed.
func TestClearFor(t *testing.T) {
	getenv, _, _ := env(t)
	if c, err := ClearFor(getenv, "a"); c || err != nil {
		t.Errorf("off: %v, %v", c, err)
	}
	Set(getenv, "coding-work")
	if c, err := ClearFor(getenv, "writing"); c || err != nil {
		t.Errorf("other profile: %v, %v", c, err)
	}
	if p, _ := load(t, getenv); p != "coding-work" {
		t.Errorf("other profile changed the setting: %q", p)
	}
	if c, err := ClearFor(getenv, "coding-work"); !c || err != nil {
		t.Errorf("own profile: %v, %v", c, err)
	}
	s, e, _ := Paths(getenv)
	if exists(s) || exists(e) {
		t.Error("files left")
	}

	os.WriteFile(s, []byte("{"), 0o600)
	if c, _ := ClearFor(getenv, "coding-work"); c || !exists(s) {
		t.Error("an unreadable setting was cleared")
	}
}

func TestExists(t *testing.T) {
	getenv, config, state := env(t)
	for _, name := range []string{"default", "coding-work"} {
		if ok, err := Exists(getenv, name); ok || err != nil {
			t.Errorf("%s before: %v, %v", name, ok, err)
		}
		profile(t, state, name)
		if ok, err := Exists(getenv, name); !ok || err != nil {
			t.Errorf("%s after: %v, %v", name, ok, err)
		}
	}
	// default at the old place (record FR-213).
	getenv, config, _ = env(t)
	legacy := filepath.Join(config, "preppy", "recording.json")
	os.MkdirAll(filepath.Dir(legacy), 0o700)
	os.WriteFile(legacy, []byte("{}"), 0o600)
	if ok, _ := Exists(getenv, "default"); !ok {
		t.Error("legacy default: want true")
	}
	if _, err := Exists(getenv, "Bad Name"); err == nil {
		t.Error("invalid name: want an error")
	}
}

// AC-1105 (setting part): a missing profile file clears the setting and
// names it; an existing one, even if it is not a recording, keeps it.
func TestCheckProfile(t *testing.T) {
	getenv, _, state := env(t)
	if c, err := CheckProfile(getenv); c != "" || err != nil {
		t.Errorf("off: %q, %v", c, err)
	}
	Set(getenv, "coding-work")
	p := profile(t, state, "coding-work")
	os.WriteFile(p, []byte("not json"), 0o600)
	if c, err := CheckProfile(getenv); c != "" || err != nil {
		t.Errorf("corrupt file: %q, %v", c, err)
	}
	if cur, _ := load(t, getenv); cur != "coding-work" {
		t.Errorf("corrupt file changed the setting: %q", cur)
	}
	os.Remove(p)
	if c, err := CheckProfile(getenv); c != "coding-work" || err != nil {
		t.Errorf("missing file: %q, %v", c, err)
	}
	s, e, _ := Paths(getenv)
	if exists(s) || exists(e) {
		t.Error("files left")
	}
}

// AC-1112 (function).
func TestCheckGUI(t *testing.T) {
	getenv, _, _ := env(t)
	found := func(string) (string, error) { return "/usr/bin/preppy-gui", nil }
	missing := func(string) (string, error) { return "", errors.New("not found") }
	if c, err := CheckGUI(getenv, missing); c || err != nil {
		t.Errorf("off: %v, %v", c, err)
	}
	Set(getenv, "a")
	var asked string
	if c, err := CheckGUI(getenv, func(n string) (string, error) { asked = n; return found(n) }); c || err != nil {
		t.Errorf("GUI found: %v, %v", c, err)
	}
	if asked != GUIBinary {
		t.Errorf("looked for %q", asked)
	}
	if c, err := CheckGUI(getenv, missing); !c || err != nil {
		t.Errorf("GUI missing: %v, %v", c, err)
	}
	if p, _ := load(t, getenv); p != "" {
		t.Errorf("setting = %q; want off", p)
	}
}
