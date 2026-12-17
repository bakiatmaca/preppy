// SPDX-License-Identifier: GPL-2.0-or-later

package extproto

import (
	"strings"
	"testing"
)

// The restore results of docs/protocol.md §5.2 (specs/restore FR-301, FR-304,
// FR-308) have their names, exit codes and messages, and survive the D-Bus
// round trip (name + detail).
func TestRestoreResults(t *testing.T) {
	cases := []struct {
		r        Result
		name     string
		code     int
		msgParts []string
	}{
		{RecordingMissing("/h/.config/preppy/recording.json"), "RecordingMissing", 17,
			[]string{"No recording", "/h/.config/preppy/recording.json", "ppsave"}},
		{RecordingInvalid("schema_version 9 not supported"), "RecordingInvalid", 18,
			[]string{"Could not read the recording", "schema_version 9"}},
		{PlanStale("recording file changed"), "PlanStale", 19, []string{"Plan is out of date", "recording file changed", "pprestore"}},
		{ProfileInvalid(`"A b"; try a-b`), "ProfileInvalid", 21, []string{"Invalid profile name", "try a-b"}},
		{RestoreActive(), "RestoreActive", 20, []string{"A restore is already running"}},
		{ShellRestartedDuringRestore(), "ShellRestarted", 5, []string{"GNOME Shell restarted", "restore stopped"}},
		{CompareShell(ShellID{1, 1}, ShellID{2, 2}), "ShellRestarted", 5, []string{"GNOME Shell restarted", "recording is invalid"}},
	}
	for _, c := range cases {
		if c.r.Name() != c.name || c.r.ExitCode() != c.code {
			t.Errorf("%s: Name, ExitCode = %q, %d; want %q, %d", c.name, c.r.Name(), c.r.ExitCode(), c.name, c.code)
		}
		for _, p := range c.msgParts {
			if !strings.Contains(c.r.Message(), p) {
				t.Errorf("%s: Message() = %q, does not contain %q", c.name, c.r.Message(), p)
			}
		}
		if strings.Contains(c.r.Message(), "%s") {
			t.Errorf("%s: Message() = %q has an unfilled %%s", c.name, c.r.Message())
		}
		back, ok := ResultFromName(c.r.Name(), c.r.Detail())
		if !ok || back != c.r {
			t.Errorf("%s: ResultFromName = %+v, %v; want %+v", c.name, back, ok, c.r)
		}
	}
}

// PlaceWindow errors (docs/protocol.md §5.1): ShellChanged, AccessDenied and
// a missing shell stop the restore; everything else costs only the window.
func TestClassifyPlaceError(t *testing.T) {
	fatal := []struct {
		name, result string
		code         int
		msgPart      string
	}{
		{"org.gnome.Shell.Extensions.Preppy1.Error.ShellChanged", "ShellRestarted", 5, "restore stopped"},
		{"org.freedesktop.DBus.Error.AccessDenied", "CallerRejected", 4, "/usr/bin/preppyd"},
		{"org.freedesktop.DBus.Error.ServiceUnknown", "ShellNotRunning", 6, "ServiceUnknown"},
		{"org.freedesktop.DBus.Error.NameHasNoOwner", "ShellNotRunning", 6, "NameHasNoOwner"},
	}
	for _, c := range fatal {
		r, w := ClassifyPlaceError(CallError{c.name, "m"}, "/usr/bin/preppyd")
		if r.Name() != c.result || r.ExitCode() != c.code || w != "" || !strings.Contains(r.Message(), c.msgPart) {
			t.Errorf("%s: = %q (%d, %q), %q; want %s, %d, ...%q", c.name, r.Name(), r.ExitCode(), r.Message(), w, c.result, c.code, c.msgPart)
		}
	}
	window := map[string]string{
		"org.gnome.Shell.Extensions.Preppy1.Error.WindowNotFound": "window closed",
		"org.gnome.Shell.Extensions.Preppy1.Error.NotShown":       "was not shown",
		"org.freedesktop.DBus.Error.InvalidArgs":                  "InvalidArgs: m",
		"org.freedesktop.DBus.Error.UnknownMethod":                "no PlaceWindow",
		"org.freedesktop.DBus.Error.Failed":                       "Failed: m",
	}
	for name, part := range window {
		r, w := ClassifyPlaceError(CallError{name, "m"}, "/usr/bin/preppyd")
		if r.Name() != "" || !strings.Contains(w, part) {
			t.Errorf("%s: = %q, %q; want success and a window detail containing %q", name, r.Name(), w, part)
		}
	}
}
