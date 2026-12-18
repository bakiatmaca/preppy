// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/bus"
	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
	"github.com/bakiatmaca/preppy/preppy/internal/service"
)

// fakeSession is a connected daemon that answers the handshake with minor
// and record calls with body/err.
type fakeSession struct {
	minor  uint32
	hsRes  extproto.Result
	body   []any
	err    error
	calls  []string
	args   [][]any
	closed bool
	// replies and errs answer a method (name without the interface) when
	// set; otherwise body and err are used.
	replies map[string][]any
	errs    map[string]error
}

func (f *fakeSession) handshake(context.Context) (uint32, extproto.Result) { return f.minor, f.hsRes }
func (f *fakeSession) caller() bus.Caller                                  { return f }
func (f *fakeSession) close()                                              { f.closed = true }
func (f *fakeSession) Call(_ context.Context, _ string, _ dbus.ObjectPath, method string, _ dbus.Flags, args ...any) ([]any, error) {
	m := strings.TrimPrefix(method, service.Interface+".")
	f.calls = append(f.calls, m)
	f.args = append(f.args, args)
	if e, ok := f.errs[m]; ok {
		return nil, e
	}
	if b, ok := f.replies[m]; ok {
		return b, nil
	}
	return f.body, f.err
}

func runCLI(argv []string, s *fakeSession, connErr error) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = cli(argv, strings.NewReader(""), &o, &e, func() (session, error) {
		if connErr != nil {
			return nil, connErr
		}
		return s, nil
	})
	return code, o.String(), e.String()
}

func TestSaveStart(t *testing.T) {
	s := &fakeSession{minor: 4}
	code, out, errOut := runCLI([]string{"preppy", "save", "start"}, s, nil)
	if code != 0 || !strings.Contains(out, "ppsave stop") || errOut != "" {
		t.Errorf("code %d out %q err %q", code, out, errOut)
	}
	if strings.Join(s.calls, ",") != "RecordStart" || !s.closed {
		t.Errorf("calls %q closed %v", s.calls, s.closed)
	}
}

func TestSaveStop(t *testing.T) {
	s := &fakeSession{minor: 4, body: []any{"/c/preppy/recording.json", uint32(3), []string{"Could not read monitor information: x"}}}
	code, out, errOut := runCLI([]string{"preppy", "save", "stop"}, s, nil)
	if code != 0 || !strings.Contains(out, "/c/preppy/recording.json") || !strings.Contains(out, "3 window(s)") {
		t.Errorf("code %d out %q", code, out)
	}
	if errOut != "preppy: warning: Could not read monitor information: x\n" {
		t.Errorf("stderr %q: a warning goes to stderr, exit stays 0 (AC-208)", errOut)
	}
}

// AC-215: each result exits with its own code and a message on stderr.
func TestSaveResults(t *testing.T) {
	for name, code := range map[string]int{
		"RecordingActive": 13, "NoRecording": 14, "NothingRecorded": 15, "RecordWriteFailed": 16,
		"ShellRestarted": 5, "ExtensionMissing": 2,
	} {
		s := &fakeSession{minor: 4, err: dbus.Error{Name: service.ErrorPrefix + name, Body: []any{"d"}}}
		got, out, errOut := runCLI([]string{"preppy", "save", "stop"}, s, nil)
		if got != code || out != "" || !strings.HasPrefix(errOut, "preppy: ") || len(errOut) < 12 {
			t.Errorf("%s: code %d out %q err %q; want %d", name, got, out, errOut, code)
		}
	}
}

// Handshake first: a 1.0 daemon gives exit 7 without a record call; a
// handshake failure gives its own code; no bus gives 1.
func TestSaveHandshake(t *testing.T) {
	s := &fakeSession{minor: 0}
	if code, _, errOut := runCLI([]string{"preppy", "save", "start"}, s, nil); code != 7 || len(s.calls) != 0 || !strings.Contains(errOut, "1.1") {
		t.Errorf("1.0 daemon: code %d calls %q err %q", code, s.calls, errOut)
	}
	s = &fakeSession{hsRes: extproto.DaemonNotRunning("ServiceUnknown")}
	if code, _, _ := runCLI([]string{"preppy", "save", "start"}, s, nil); code != 9 || len(s.calls) != 0 {
		t.Errorf("not running: code %d calls %q", code, s.calls)
	}
	if code, _, errOut := runCLI([]string{"preppy", "save", "start"}, nil, errors.New("no bus")); code != 1 || !strings.Contains(errOut, "no bus") {
		t.Errorf("no bus: code %d err %q", code, errOut)
	}
}

// AC-216: ppsave <args> == preppy save <args>, output and exit code, in
// every case (the path to the binary does not matter).
func TestPpsaveSameAsPreppySave(t *testing.T) {
	sessions := func() []*fakeSession {
		return []*fakeSession{
			{minor: 4},
			{minor: 4, body: []any{"/p", uint32(1), []string{"w"}}},
			{minor: 4, err: dbus.Error{Name: service.ErrorPrefix + "NoRecording", Body: []any{""}}},
			{minor: 0},
		}
	}
	for _, sub := range [][]string{{"start"}, {"stop"}, {}, {"bogus"}, {"stop", "extra"}, {"stop", "Not Valid"}, {"stop", "x", "y"}, {"forget"}, {"forget", "x"}} {
		a, b := sessions(), sessions()
		for i := range a {
			c1, o1, e1 := runCLI(append([]string{"/usr/bin/ppsave"}, sub...), a[i], nil)
			c2, o2, e2 := runCLI(append([]string{"preppy", "save"}, sub...), b[i], nil)
			if c1 != c2 || o1 != o2 || e1 != e2 {
				t.Errorf("ppsave %q (session %d): %d %q %q; preppy save: %d %q %q", sub, i, c1, o1, e1, c2, o2, e2)
			}
		}
	}
}

// Usage errors exit 64 (EX_USAGE), a code no result uses, without connecting.
func TestUsage(t *testing.T) {
	for _, argv := range [][]string{
		{"preppy", "save"}, {"preppy", "save", "bogus"}, {"preppy", "bogus"}, {"ppsave"}, {"preppy", "save", "stop", "x", "y"}, {"ppsave", "stop", "-a"}, {"ppsave", "stop", "--yes", "--yes"},
		{"ppsave", "forget", "x", "y"}, {"preppy", "profiles", "x"},
	} {
		connected := false
		var o, e bytes.Buffer
		code := cli(argv, strings.NewReader(""), &o, &e, func() (session, error) { connected = true; return &fakeSession{}, nil })
		if code != 64 || connected || !strings.Contains(e.String(), "ppsave start") {
			t.Errorf("%q: code %d connected %v err %q", argv, code, connected, e.String())
		}
	}
}

// The existing behaviour stays: --version and the bare handshake.
func TestVersionAndHandshake(t *testing.T) {
	if code, out, _ := runCLI([]string{"preppy", "--version"}, nil, nil); code != 0 || !strings.HasPrefix(out, "preppy ") {
		t.Errorf("--version: %d %q", code, out)
	}
	s := &fakeSession{minor: 4}
	if code, out, errOut := runCLI([]string{"preppy"}, s, nil); code != 0 || out != "" || errOut != "" || len(s.calls) != 0 {
		t.Errorf("handshake: %d %q %q %q", code, out, errOut, s.calls)
	}
	s = &fakeSession{hsRes: extproto.DaemonNotRunning("x")}
	if code, _, _ := runCLI([]string{"preppy"}, s, nil); code != 9 {
		t.Errorf("handshake failure: %d", code)
	}
}

// Security audit P-04: ppsave forget removes the recording without a daemon,
// at the new and at the old place, and says so.
func TestForget(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_STATE_HOME", d+"/st")
	t.Setenv("XDG_CONFIG_HOME", d+"/cfg")
	for _, p := range []string{d + "/st/preppy/recording.json", d + "/cfg/preppy/recording.json"} {
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte("{}"), 0o600)
	}
	connected := false
	conn := func() (session, error) { connected = true; return &fakeSession{}, nil }
	var o, e bytes.Buffer
	if code := cli([]string{"ppsave", "forget"}, strings.NewReader(""), &o, &e, conn); code != 0 || connected ||
		strings.Count(o.String(), "Recording removed:") != 2 {
		t.Errorf("forget: code %d connected %v out %q err %q", code, connected, o.String(), e.String())
	}
	o.Reset()
	if code := cli([]string{"preppy", "save", "forget"}, strings.NewReader(""), &o, &e, conn); code != 0 || o.String() != "No recording to remove.\n" {
		t.Errorf("second forget: code %d out %q", code, o.String())
	}
}

// AC-220 (CLI): ppsave cancel calls RecordCancel and prints the result;
// NoRecording exits 14; a daemon older than 1.6 exits 7 without a call.
func TestSaveCancel(t *testing.T) {
	s := &fakeSession{minor: 6}
	code, out, errOut := runCLI([]string{"ppsave", "cancel"}, s, nil)
	if code != 0 || out != "Recording discarded.\n" || errOut != "" || strings.Join(s.calls, ",") != "RecordCancel" {
		t.Errorf("code %d out %q err %q calls %q", code, out, errOut, s.calls)
	}
	s = &fakeSession{minor: 6, err: dbus.Error{Name: service.ErrorPrefix + "NoRecording", Body: []any{""}}}
	if code, out, errOut := runCLI([]string{"preppy", "save", "cancel"}, s, nil); code != 14 || out != "" || !strings.Contains(errOut, "No open recording") {
		t.Errorf("no recording: code %d out %q err %q", code, out, errOut)
	}
	s = &fakeSession{minor: 5}
	if code, _, errOut := runCLI([]string{"ppsave", "cancel"}, s, nil); code != 7 || len(s.calls) != 0 || !strings.Contains(errOut, "1.6") {
		t.Errorf("1.5 daemon: code %d calls %q err %q", code, s.calls, errOut)
	}
}
