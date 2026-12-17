// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/service"
)

var rectSig = dbus.ParseSignatureMust("(iiii)")

// planRec is a §3.2 plan record as the CLI gets it from the bus.
func planRec(order uint32, app, action, command, reason, monitor string, rect [4]int32, ws int32, state ...string) map[string]dbus.Variant {
	method := ""
	if action == "launch" {
		method = "exec"
	}
	if state == nil {
		state = []string{}
	}
	return map[string]dbus.Variant{
		"order": dbus.MakeVariant(order), "app_id": dbus.MakeVariant(app), "action": dbus.MakeVariant(action),
		"method": dbus.MakeVariant(method), "command": dbus.MakeVariant(command), "reason": dbus.MakeVariant(reason),
		"monitor":   dbus.MakeVariant(monitor),
		"rect":      dbus.MakeVariantWithSignature([]any{rect[0], rect[1], rect[2], rect[3]}, rectSig),
		"workspace": dbus.MakeVariant(ws), "state": dbus.MakeVariant(state),
		"documents": dbus.MakeVariant([]string{}),
	}
}

func resRec(order uint32, app, status, detail string) map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"order": dbus.MakeVariant(order), "app_id": dbus.MakeVariant(app),
		"status": dbus.MakeVariant(status), "detail": dbus.MakeVariant(detail),
	}
}

// restoreSession answers RestorePlan with three windows (one launch) and
// RestoreRun with results and a warning.
func restoreSession() *fakeSession {
	return &fakeSession{minor: 4, replies: map[string][]any{
		"RestorePlanProfile": {"plan-7", []map[string]dbus.Variant{
			planRec(1, "org.gnome.TextEditor.desktop", "launch", "gnome-text-editor", "", "HDMI-1", [4]int32{50, 60, 800, 600}, 0, "maximized"),
			planRec(2, "org.gnome.Nautilus.desktop", "already_open", "", "", "", [4]int32{}, -1),
			planRec(3, "missing.desktop", "skip", "", "no .desktop file: missing.desktop", "", [4]int32{}, -1),
		}, []string{"Monitor HDMI-1 is not connected"}},
		"RestoreRun": {[]map[string]dbus.Variant{
			resRec(1, "org.gnome.TextEditor.desktop", "partial", "maximized false (wanted true)"),
			resRec(2, "org.gnome.Nautilus.desktop", "already_open", ""),
			resRec(3, "missing.desktop", "skipped", "no .desktop file: missing.desktop"),
		}, []string{"#1 org.gnome.TextEditor.desktop: could not be raised"}},
	}}
}

const wantPlan = `Profile: default
Restore plan (3 window(s), 1 to launch):
  1. org.gnome.TextEditor.desktop: will launch (gnome-text-editor)
       place: HDMI-1, (50, 60) 800×600, workspace 1, maximized
  2. org.gnome.Nautilus.desktop: already open, will be skipped
  3. missing.desktop: will be skipped: no .desktop file: missing.desktop
Pre-check warnings:
  - Monitor HDMI-1 is not connected
`

const wantResult = `Result:
  1. org.gnome.TextEditor.desktop: partially placed (maximized false (wanted true))
  2. org.gnome.Nautilus.desktop: already open, skipped
  3. missing.desktop: skipped (no .desktop file: missing.desktop)
`

func runRestore(argv []string, stdin string, s *fakeSession) (int, string, string) {
	var o, e bytes.Buffer
	code := cli(argv, strings.NewReader(stdin), &o, &e, func() (session, error) { return s, nil })
	return code, o.String(), e.String()
}

// AC-302 (CLI side): --dry-run shows the plan and the report and does not
// call RestoreRun.
func TestRestoreDryRun(t *testing.T) {
	s := restoreSession()
	code, out, errOut := runRestore([]string{"preppy", "restore", "--dry-run"}, "y\n", s)
	if code != 0 || out != wantPlan || errOut != "" {
		t.Errorf("code %d\nout:\n%s\nerr %q", code, out, errOut)
	}
	if !reflect.DeepEqual(s.calls, []string{"RestorePlanProfile"}) {
		t.Errorf("calls %q", s.calls)
	}
}

// AC-304, AC-304b: every answer but "y" or "yes" (any case) cancels with
// exit 0; RestoreRun is not called.
func TestRestoreCancel(t *testing.T) {
	for _, in := range []string{"n\n", "", "\n", "ye\n", "yess\n", "y y\n", "no", "e\n"} {
		s := restoreSession()
		code, out, errOut := runRestore([]string{"preppy", "restore"}, in, s)
		want := wantPlan + "Continue? [y/N] "
		if !strings.HasSuffix(in, "\n") {
			want += "\n"
		}
		want += "Cancelled\n"
		if code != 0 || out != want || errOut != "" {
			t.Errorf("answer %q: code %d\nout:\n%s\nerr %q", in, code, out, errOut)
		}
		if !reflect.DeepEqual(s.calls, []string{"RestorePlanProfile"}) {
			t.Errorf("answer %q: calls %q", in, s.calls)
		}
	}
}

// "y" or "yes" runs the shown plan (its id) and prints the results; run warnings go
// to stderr; exit 0 even with per-window failures (FR-307).
func TestRestoreConfirmed(t *testing.T) {
	for _, in := range []string{"y\n", " y \n", "y", "Y\n", "yes\n", "YES\n", " Yes "} {
		s := restoreSession()
		code, out, errOut := runRestore([]string{"preppy", "restore"}, in, s)
		if code != 0 || out != wantPlan+"Continue? [y/N] "+wantResult {
			t.Errorf("answer %q: code %d\nout:\n%s", in, code, out)
		}
		if errOut != "preppy: warning: #1 org.gnome.TextEditor.desktop: could not be raised\n" {
			t.Errorf("stderr %q", errOut)
		}
		if !reflect.DeepEqual(s.calls, []string{"RestorePlanProfile", "RestoreRun"}) || !reflect.DeepEqual(s.args[1], []any{"plan-7"}) {
			t.Errorf("calls %q args %v", s.calls, s.args)
		}
	}
}

// --yes does not ask (and does not read stdin).
func TestRestoreYes(t *testing.T) {
	s := restoreSession()
	code, out, _ := runRestore([]string{"preppy", "restore", "--yes"}, "", s)
	if code != 0 || out != wantPlan+wantResult {
		t.Errorf("code %d\nout:\n%s", code, out)
	}
	// --dry-run wins over --yes.
	s = restoreSession()
	if code, out, _ := runRestore([]string{"preppy", "restore", "--yes", "--dry-run"}, "", s); code != 0 || out != wantPlan || len(s.calls) != 1 {
		t.Errorf("--yes --dry-run: %d %q %q", code, out, s.calls)
	}
}

// Nothing to launch: no question, no RestoreRun.
func TestRestoreNothingToLaunch(t *testing.T) {
	s := &fakeSession{minor: 4, replies: map[string][]any{"RestorePlanProfile": {"p", []map[string]dbus.Variant{
		planRec(1, "a.desktop", "already_open", "", "", "", [4]int32{}, -1),
	}, []string{}}}}
	code, out, _ := runRestore([]string{"preppy", "restore"}, "y\n", s)
	if code != 0 || !strings.HasSuffix(out, "No applications to launch.\n") || strings.Contains(out, "Continue?") || len(s.calls) != 1 {
		t.Errorf("code %d out %q calls %q", code, out, s.calls)
	}
}

// Daemon results keep their exit codes; an old daemon is 7 with no call.
func TestRestoreResults(t *testing.T) {
	cases := []struct {
		method, result string
		code           int
	}{
		{"RestorePlanProfile", "RecordingMissing", 17}, {"RestorePlanProfile", "RecordingInvalid", 18},
		{"RestorePlanProfile", "RestoreActive", 20}, {"RestorePlanProfile", "ShellNotRunning", 6},
		{"RestoreRun", "PlanStale", 19}, {"RestoreRun", "RestoreActive", 20}, {"RestoreRun", "ShellRestarted", 5},
	}
	for _, c := range cases {
		s := restoreSession()
		s.errs = map[string]error{c.method: dbus.Error{Name: service.ErrorPrefix + c.result, Body: []any{"d"}}}
		code, _, errOut := runRestore([]string{"preppy", "restore"}, "y\n", s)
		if code != c.code || !strings.HasPrefix(errOut, "preppy: ") {
			t.Errorf("%s %s: code %d err %q, want %d", c.method, c.result, code, errOut, c.code)
		}
	}
	// specs/profiles FR-608: restore needs 1.4 (RestorePlanProfile).
	for _, minor := range []uint32{1, 2, 3} {
		s := restoreSession()
		s.minor = minor
		if code, _, errOut := runRestore([]string{"preppy", "restore"}, "y\n", s); code != 7 || len(s.calls) != 0 || !strings.Contains(errOut, "1.4") {
			t.Errorf("1.%d daemon: %d %q %q", minor, code, s.calls, errOut)
		}
	}
}

// Bad flags are usage errors (64) without connecting.
func TestRestoreUsage(t *testing.T) {
	for _, argv := range [][]string{
		{"preppy", "restore", "--bogus"}, {"preppy", "restore", "--yes", "--yes"}, {"preppy", "restore", "x", "y"},
		{"pprestore", "-y"}, {"pprestore", "--dry-run", "--dry-run"},
	} {
		connected := false
		var o, e bytes.Buffer
		code := cli(argv, strings.NewReader(""), &o, &e, func() (session, error) { connected = true; return &fakeSession{}, nil })
		if code != 64 || connected || !strings.Contains(e.String(), "preppy restore") {
			t.Errorf("%q: code %d connected %v", argv, code, connected)
		}
	}
}

// AC-309: pprestore <args> == preppy restore <args>: stdout, stderr and exit
// code, for every case.
func TestPprestoreSameAsPreppyRestore(t *testing.T) {
	type tc struct {
		args  []string
		stdin string
		setup func(*fakeSession)
	}
	cases := []tc{
		{nil, "y\n", nil}, {nil, "n\n", nil}, {nil, "", nil},
		{[]string{"--dry-run"}, "", nil}, {[]string{"--yes"}, "", nil}, {[]string{"--bogus"}, "", nil},
		{nil, "y\n", func(s *fakeSession) {
			s.errs = map[string]error{"RestorePlanProfile": dbus.Error{Name: service.ErrorPrefix + "RecordingMissing", Body: []any{"/c/preppy/recording.json"}}}
		}},
		{nil, "y\n", func(s *fakeSession) {
			s.errs = map[string]error{"RestoreRun": dbus.Error{Name: service.ErrorPrefix + "PlanStale", Body: []any{"x"}}}
		}},
		{nil, "y\n", func(s *fakeSession) { s.minor = 1 }},
	}
	for _, c := range cases {
		a, b := restoreSession(), restoreSession()
		if c.setup != nil {
			c.setup(a)
			c.setup(b)
		}
		c1, o1, e1 := runRestore(append([]string{"/usr/local/bin/pprestore"}, c.args...), c.stdin, a)
		c2, o2, e2 := runRestore(append([]string{"preppy", "restore"}, c.args...), c.stdin, b)
		if c1 != c2 || o1 != o2 || e1 != e2 {
			t.Errorf("%q %q: pprestore %d %q %q; preppy restore %d %q %q", c.args, c.stdin, c1, o1, e1, c2, o2, e2)
		}
	}
}

// open-documents AC-504: each document on its own line under the window,
// the command shows the form given to the application; --dry-run starts
// nothing.
func TestRestoreDocuments(t *testing.T) {
	s := restoreSession()
	r := planRec(1, "org.gnome.Papers.desktop", "launch", "papers file:///home/u/doc.pdf file:///tmp/b.pdf", "", "HDMI-1", [4]int32{0, 0, 800, 600}, 0)
	r["documents"] = dbus.MakeVariant([]string{"/home/u/doc.pdf", "/tmp/b.pdf"})
	s.replies["RestorePlanProfile"] = []any{"plan-8", []map[string]dbus.Variant{r}, []string{}}
	code, out, _ := runRestore([]string{"preppy", "restore", "--dry-run"}, "", s)
	if code != 0 {
		t.Fatalf("code %d out %q", code, out)
	}
	for _, want := range []string{
		"will launch (papers file:///home/u/doc.pdf file:///tmp/b.pdf)\n",
		"       document: /home/u/doc.pdf\n       document: /tmp/b.pdf\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("out %q\nwant it to contain %q", out, want)
		}
	}
	for _, c := range s.calls {
		if c == "RestoreRun" {
			t.Errorf("--dry-run called RestoreRun: %q", s.calls)
		}
	}
}
