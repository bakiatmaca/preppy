// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/bakiatmaca/preppy/preppy/internal/autostart"
	"github.com/bakiatmaca/preppy/preppy/internal/version"
)

func TestRunPrintsVersion(t *testing.T) {
	var buf bytes.Buffer
	if err := run(&buf); err != nil {
		t.Fatalf("run: %v", err)
	}
	want := "preppyd " + version.Version + "\n"
	if got := buf.String(); got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

// AC-1112: at start, autostart is turned off when the GUI is not installed,
// and kept when it is.
func TestCheckAutostartGUI(t *testing.T) {
	config := t.TempDir()
	getenv := func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return config
		}
		return ""
	}
	if err := autostart.Set(getenv, "coding-work"); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	found := func(string) (string, error) { return "/usr/bin/preppy-gui", nil }
	checkAutostartGUI(&sync.Mutex{}, getenv, found, &log)
	if p, _, _ := autostart.Load(getenv); p != "coding-work" || log.Len() != 0 {
		t.Errorf("GUI installed: %q, log %q", p, log.String())
	}
	missing := func(string) (string, error) { return "", errors.New("not found") }
	checkAutostartGUI(&sync.Mutex{}, getenv, missing, &log)
	if p, _, _ := autostart.Load(getenv); p != "" || !strings.Contains(log.String(), "autostart turned off") {
		t.Errorf("GUI missing: %q, log %q", p, log.String())
	}
	_, entry, _ := autostart.Paths(getenv)
	if _, err := os.Lstat(entry); err == nil {
		t.Error("entry left")
	}
}
