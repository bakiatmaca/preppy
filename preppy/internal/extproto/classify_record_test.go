// SPDX-License-Identifier: GPL-2.0-or-later

package extproto

import (
	"strings"
	"testing"
)

// The recording results of docs/protocol.md §5.2 (specs/record FR-202,
// FR-203, FR-213b, FR-214, FR-214a) have their final names, exit codes and
// messages.
func TestRecordResults(t *testing.T) {
	cases := []struct {
		r        Result
		name     string
		code     int
		msgParts []string
	}{
		{RecordingActive(), "RecordingActive", 13, []string{"A recording is already open", "ppsave stop"}},
		{NoRecording(), "NoRecording", 14, []string{"No open recording", "ppsave start"}},
		{NothingRecorded(), "NothingRecorded", 15, []string{"No new windows", "the previous recording was kept"}},
		{RecordWriteFailed("open /x: read-only file system"), "RecordWriteFailed", 16,
			[]string{"Could not write the recording", "open /x: read-only file system", "the previous recording was kept"}},
	}
	for _, c := range cases {
		if c.r.Name() != c.name {
			t.Errorf("Name() = %q, want %q", c.r.Name(), c.name)
			continue
		}
		if c.r.ExitCode() != c.code {
			t.Errorf("%s: ExitCode() = %d, want %d", c.name, c.r.ExitCode(), c.code)
		}
		for _, p := range c.msgParts {
			if !strings.Contains(c.r.Message(), p) {
				t.Errorf("%s: Message() = %q, does not contain %q", c.name, c.r.Message(), p)
			}
		}
		if strings.Contains(c.r.Message(), "%s") {
			t.Errorf("%s: Message() = %q has an unfilled %%s", c.name, c.r.Message())
		}
	}
}

// Every result of the table (extension, CLI handshake and recording results)
// has its own exit code, none is 0, and every non-success result has a name
// and a message (specs/record FR-215, AC-215).
func TestAllExitCodesDistinct(t *testing.T) {
	seen := map[int]string{}
	for k, row := range results {
		if k == kindSuccess {
			if row.code != 0 || row.name != "" || row.msg != "" {
				t.Errorf("success row = %+v, want zero", row)
			}
			continue
		}
		if row.name == "" || row.msg == "" {
			t.Errorf("kind %d: empty name or message: %+v", k, row)
		}
		if row.code == 0 {
			t.Errorf("%s: exit code 0", row.name)
		}
		if other, dup := seen[row.code]; dup {
			t.Errorf("%s: exit code %d already used by %s", row.name, row.code, other)
		}
		seen[row.code] = row.name
	}
	for _, name := range []string{"RecordingActive", "NoRecording", "NothingRecorded", "RecordWriteFailed", "DaemonFailed",
		"RecordingMissing", "RecordingInvalid", "PlanStale", "RestoreActive"} {
		found := false
		for _, n := range seen {
			found = found || n == name
		}
		if !found {
			t.Errorf("result %s missing from the table", name)
		}
	}
}

// A result sent as a D-Bus error (name + detail, docs/protocol.md §3.1)
// comes back as the same result on the CLI side: same name, exit code and
// message.
func TestResultFromName(t *testing.T) {
	for _, r := range []Result{
		RecordingActive(), NoRecording(), NothingRecorded(), RecordWriteFailed("disk full"),
		CompareShell(ShellID{1, 1}, ShellID{2, 2}),
		Classify(Input{Preppy1Err: &CallError{Name: "org.freedesktop.DBus.Error.ServiceUnknown", Message: "no shell"}}),
	} {
		got, ok := ResultFromName(r.Name(), r.Detail())
		if !ok || got.Name() != r.Name() || got.ExitCode() != r.ExitCode() || got.Message() != r.Message() {
			t.Errorf("ResultFromName(%q, %q) = %q/%d/%q, %v; want %q/%d/%q",
				r.Name(), r.Detail(), got.Name(), got.ExitCode(), got.Message(), ok, r.Name(), r.ExitCode(), r.Message())
		}
	}
	if r := RecordWriteFailed("disk full"); r.Detail() != "disk full" {
		t.Errorf("Detail() = %q", r.Detail())
	}
	for _, name := range []string{"", "NoSuchResult", "DaemonFailed", "DaemonNotRunning", "DaemonIncompatible"} {
		if _, ok := ResultFromName(name, "x"); ok {
			t.Errorf("ResultFromName(%q) accepted: not a daemon result", name)
		}
	}
}
