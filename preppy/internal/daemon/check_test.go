// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extproto"
)

const (
	errUnknownMethod    = "org.freedesktop.DBus.Error.UnknownMethod"
	errUnknownObject    = "org.freedesktop.DBus.Error.UnknownObject"
	errUnknownInterface = "org.freedesktop.DBus.Error.UnknownInterface"
	errAccessDenied     = "org.freedesktop.DBus.Error.AccessDenied"
	errServiceUnknown   = "org.freedesktop.DBus.Error.ServiceUnknown"
	errNameHasNoOwner   = "org.freedesktop.DBus.Error.NameHasNoOwner"
	errFailed           = "org.freedesktop.DBus.Error.Failed"

	selfExe = "/usr/libexec/preppyd"
)

// fakeShell answers like shellclient.Client and records the calls it gets.
// Tests change its fields between Begin and End.
type fakeShell struct {
	calls []string

	version    uint32
	versionErr *extproto.CallError

	shell   extproto.ShellID
	recs    []map[string]dbus.Variant
	winsErr *extproto.CallError

	info    map[string]dbus.Variant
	infoErr *extproto.CallError

	panicIn   string
	deadlines []time.Duration
}

func (f *fakeShell) record(name string, ctx context.Context) {
	f.calls = append(f.calls, name)
	if d, ok := ctx.Deadline(); ok {
		f.deadlines = append(f.deadlines, time.Until(d))
	} else {
		f.deadlines = append(f.deadlines, -1)
	}
	if f.panicIn == name {
		panic("PREPPY-TEST-PANIC")
	}
}

func (f *fakeShell) Version(ctx context.Context) (uint32, *extproto.CallError) {
	f.record("Version", ctx)
	return f.version, f.versionErr
}

func (f *fakeShell) GetWindows(ctx context.Context) (extproto.ShellID, []map[string]dbus.Variant, *extproto.CallError) {
	f.record("GetWindows", ctx)
	if f.winsErr != nil {
		return extproto.ShellID{}, nil, f.winsErr
	}
	return f.shell, f.recs, nil
}

// FillExtInfo follows shellclient.Client.FillExtInfo: ExtInfo on success,
// ExtInfoErr (and nil ExtInfo) on failure.
func (f *fakeShell) FillExtInfo(ctx context.Context, in *extproto.Input) {
	f.record("GetExtensionInfo", ctx)
	in.ExtInfo, in.ExtInfoErr = f.info, f.infoErr
	if f.infoErr != nil {
		in.ExtInfo = nil
	}
}

func (f *fakeShell) take() []string {
	c := f.calls
	f.calls = nil
	return c
}

func record(id string, seq uint32) map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"id":                 dbus.MakeVariant(id),
		"stable_sequence":    dbus.MakeVariant(seq),
		"pid":                dbus.MakeVariant(uint32(46725)),
		"app_id":             dbus.MakeVariant("org.gnome.TextEditor.desktop"),
		"gtk_application_id": dbus.MakeVariant("org.gnome.TextEditor"),
		"sandboxed_app_id":   dbus.MakeVariant(""),
		"wm_class":           dbus.MakeVariant("org.gnome.TextEditor"),
		"window_type":        dbus.MakeVariant("NORMAL"),
		"transient_for":      dbus.MakeVariant(""),
		"client_type":        dbus.MakeVariant("WAYLAND"),
		"frame_rect": dbus.MakeVariantWithSignature([]any{int32(0), int32(32), int32(1536), int32(832)},
			dbus.ParseSignatureMust("(iiii)")),
		"monitor": dbus.MakeVariantWithSignature([]any{"Virtual-1", "RHT", "QEMU Monitor", "0x00000000"},
			dbus.ParseSignatureMust("(ssss)")),
		"workspace":         dbus.MakeVariant(int32(0)),
		"on_all_workspaces": dbus.MakeVariant(false),
		"maximize_flags":    dbus.MakeVariant(uint32(3)),
		"fullscreen":        dbus.MakeVariant(false),
		"minimized":         dbus.MakeVariant(false),
		"above":             dbus.MakeVariant(false),
		"stacking_index":    dbus.MakeVariant(seq - 1),
		"has_focus":         dbus.MakeVariant(false),
	}
}

var shellA = extproto.ShellID{PID: 64052, StartTime: 1452566}

// healthy is a compatible extension with two windows.
func healthy() *fakeShell {
	return &fakeShell{
		version: 0,
		shell:   shellA,
		recs:    []map[string]dbus.Variant{record("3312616035", 1), record("3312616036", 2)},
	}
}

func newChecker(f *fakeShell) *Checker { return New(f, selfExe) }

func state(v float64) map[string]dbus.Variant {
	return map[string]dbus.Variant{"state": dbus.MakeVariant(v)}
}

func callErr(name, msg string) *extproto.CallError {
	return &extproto.CallError{Name: name, Message: msg}
}

func expectCalls(t *testing.T, what string, f *fakeShell, want ...string) {
	t.Helper()
	if got := f.take(); !slices.Equal(got, want) {
		t.Errorf("%s: calls = %q, want %q", what, got, want)
	}
}

func expectResult(t *testing.T, what string, r extproto.Result, name string, msgParts ...string) {
	t.Helper()
	if r.Name() != name {
		t.Fatalf("%s: result %q (%s), want %q", what, r.Name(), r.Message(), name)
	}
	for _, p := range msgParts {
		if !strings.Contains(r.Message(), p) {
			t.Errorf("%s: message %q does not contain %q", what, r.Message(), p)
		}
	}
}

func expectNoData(t *testing.T, what string, s Snapshot) {
	t.Helper()
	if s.Shell != (extproto.ShellID{}) || s.Windows != nil {
		t.Errorf("%s: snapshot carries data with a failed result: %+v", what, s)
	}
}

// ---- happy path ----

func TestBeginEndOK(t *testing.T) {
	f := healthy()
	c := newChecker(f)

	begin, r := c.Begin()
	expectResult(t, "Begin", r, "")
	expectCalls(t, "Begin", f, "Version", "GetWindows")
	if begin.Shell != shellA {
		t.Errorf("Begin shell = %+v, want %+v", begin.Shell, shellA)
	}
	if len(begin.Windows) != 2 || begin.Windows[0].ID != "3312616035" || begin.Windows[1].ID != "3312616036" {
		t.Fatalf("Begin windows = %+v", begin.Windows)
	}

	f.recs = append(f.recs, record("3312616040", 3))
	end, r := c.End(begin)
	expectResult(t, "End", r, "")
	expectCalls(t, "End", f, "Version", "GetWindows")
	if end.Shell != shellA || len(end.Windows) != 3 || end.Windows[2].ID != "3312616040" {
		t.Errorf("End snapshot = %+v", end)
	}
}

// AC-105: the identity compared at End is the one of the GetWindows reply.
func TestEndComparesShellOfGetWindowsReply(t *testing.T) {
	f := healthy()
	c := newChecker(f)
	begin, r := c.Begin()
	expectResult(t, "Begin", r, "")

	for _, other := range []extproto.ShellID{
		{PID: shellA.PID + 1, StartTime: shellA.StartTime},
		{PID: shellA.PID, StartTime: shellA.StartTime + 1},
	} {
		f.shell = other
		end, r := c.End(begin)
		expectResult(t, fmt.Sprintf("End with shell %+v", other), r, "ShellRestarted", "recording is invalid")
		expectNoData(t, "End after restart", end)
	}

	f.shell = shellA
	end, r := c.End(begin)
	expectResult(t, "End same shell", r, "")
	if end.Shell != shellA {
		t.Errorf("End shell = %+v", end.Shell)
	}
}

// ---- FR-108 ----

// AC-108a: Version below the minimum → b, GetWindows is not called, no data.
func TestBeginIncompatibleVersionSkipsGetWindows(t *testing.T) {
	f := healthy()
	c := newChecker(f)
	c.MinMinor = 1
	snap, r := c.Begin()
	expectResult(t, "Begin", r, "ExtensionIncompatible", "log out and log back in")
	expectCalls(t, "Begin", f, "Version")
	expectNoData(t, "Begin", snap)

	// The daemon keeps working: a compatible extension later succeeds.
	f.version = 1
	_, r = c.Begin()
	expectResult(t, "Begin after update", r, "")
}

func TestNewUsesMinExtensionMinor(t *testing.T) {
	c := newChecker(healthy())
	if c.MinMinor != extproto.MinExtensionMinor || c.Timeout != DefaultCallTimeout {
		t.Fatalf("New: MinMinor %d, Timeout %v", c.MinMinor, c.Timeout)
	}
}

// AC-108b: Begin compatible; before End the extension only publishes Preppy2
// (Preppy1 calls → UnknownMethod, state ACTIVE) → b, recording invalid.
func TestEndExtensionReplacedByPreppy2(t *testing.T) {
	f := healthy()
	c := newChecker(f)
	begin, r := c.Begin()
	expectResult(t, "Begin", r, "")
	f.take()

	f.versionErr = callErr(errUnknownMethod, "No such interface “org.gnome.Shell.Extensions.Preppy1”")
	f.info = state(1)
	end, r := c.End(begin)
	expectResult(t, "End", r, "ExtensionIncompatible", "log out and log back in")
	expectCalls(t, "End", f, "Version", "GetExtensionInfo")
	expectNoData(t, "End", end)

	// Version below the minimum at End is also b, without GetWindows.
	f.versionErr, f.version = nil, 0
	c.MinMinor = 1
	end, r = c.End(begin)
	expectResult(t, "End, old minor", r, "ExtensionIncompatible", "log out and log back in")
	expectCalls(t, "End, old minor", f, "Version")
	expectNoData(t, "End, old minor", end)
}

// ---- FR-109 ----

type scenario struct {
	desc  string
	setup func(f *fakeShell, c *Checker)
	name  string
	msg   []string
	calls []string
}

func missing(name string, info map[string]dbus.Variant) func(*fakeShell, *Checker) {
	return func(f *fakeShell, _ *Checker) {
		f.versionErr = callErr(name, "No such interface")
		f.info = info
	}
}

func scenarios() []scenario {
	withErr := func(text string) map[string]dbus.Variant {
		m := state(3)
		m["error"] = dbus.MakeVariant(text)
		return m
	}
	vinfo := []string{"Version", "GetExtensionInfo"}
	return []scenario{
		{"a: not installed (empty a{sv})", missing(errUnknownMethod, map[string]dbus.Variant{}), "ExtensionMissing", []string{"install or enable"}, vinfo},
		{"a: disabled (INACTIVE)", missing(errUnknownMethod, state(2)), "ExtensionMissing", []string{"install or enable"}, vinfo},
		{"a: INITIALIZED, UnknownObject", missing(errUnknownObject, state(6)), "ExtensionMissing", nil, vinfo},
		{"a: UNINSTALLED, UnknownInterface", missing(errUnknownInterface, state(99)), "ExtensionMissing", nil, vinfo},
		{"b: old minor", func(f *fakeShell, c *Checker) { c.MinMinor = 1 }, "ExtensionIncompatible", []string{"log out and log back in"}, []string{"Version"}},
		{"b: Preppy2 only (ACTIVE)", missing(errUnknownMethod, state(1)), "ExtensionIncompatible", []string{"log out and log back in"}, vinfo},
		{"c: caller rejected", func(f *fakeShell, _ *Checker) { f.winsErr = callErr(errAccessDenied, "caller not allowed") },
			"CallerRejected", []string{selfExe, "allow list"}, []string{"Version", "GetWindows"}},
		{"e: ServiceUnknown", func(f *fakeShell, _ *Checker) {
			f.versionErr = callErr(errServiceUnknown, "The name org.gnome.Shell was not provided by any .service files")
		}, "ShellNotRunning", []string{"GNOME Shell is not running"}, []string{"Version"}},
		{"e: NameHasNoOwner", func(f *fakeShell, _ *Checker) { f.versionErr = callErr(errNameHasNoOwner, "") },
			"ShellNotRunning", []string{"GNOME Shell is not running"}, []string{"Version"}},
		{"e: GetExtensionInfo ServiceUnknown", func(f *fakeShell, _ *Checker) {
			f.versionErr = callErr(errUnknownMethod, "")
			f.infoErr = callErr(errServiceUnknown, "")
		}, "ShellNotRunning", []string{"GNOME Shell is not running"}, vinfo},
		{"f: ERROR", missing(errUnknownMethod, withErr("PREPPY-TEST-ERROR")), "ExtensionError", []string{"PREPPY-TEST-ERROR"}, vinfo},
		{"g: OUT_OF_DATE", missing(errUnknownMethod, state(4)), "ExtensionOutOfDate", []string{"update the extension"}, vinfo},
		{"h: ACTIVATING", missing(errUnknownMethod, state(8)), "ExtensionBusy", []string{"wait and try again"}, vinfo},
		{"h: DEACTIVATING", missing(errUnknownMethod, state(7)), "ExtensionBusy", []string{"wait and try again"}, vinfo},
		{"h: DOWNLOADING", missing(errUnknownMethod, state(5)), "ExtensionBusy", []string{"wait and try again"}, vinfo},
		{"unknown state 42", missing(errUnknownMethod, state(42)), "ExtensionFailed", []string{"42"}, vinfo},
		{"unreadable state", func(f *fakeShell, _ *Checker) {
			f.versionErr = callErr(errUnknownMethod, "")
			f.infoErr = callErr(errFailed, "PREPPY-TEST-QUERY-ERROR")
		}, "ExtensionFailed", []string{errFailed, "PREPPY-TEST-QUERY-ERROR"}, vinfo},
		{"Failed from GetWindows", func(f *fakeShell, _ *Checker) { f.winsErr = callErr(errFailed, "PREPPY-TEST-CALL-ERROR") },
			"ExtensionFailed", []string{errFailed, "PREPPY-TEST-CALL-ERROR"}, []string{"Version", "GetWindows"}},
		// Preppy1 disappears between Version and GetWindows: §5.3 applies to
		// a GetWindows UnknownMethod too.
		{"a: Preppy1 gone at GetWindows", func(f *fakeShell, _ *Checker) {
			f.winsErr = callErr(errUnknownMethod, "")
			f.info = state(2)
		}, "ExtensionMissing", nil, []string{"Version", "GetWindows", "GetExtensionInfo"}},
	}
}

// AC-109a…h and the unknown / unreadable state, at Begin and at End: each
// gives its result, no data, and the daemon keeps working afterwards.
func TestScenariosBeginAndEnd(t *testing.T) {
	for _, step := range []string{"Begin", "End"} {
		for _, s := range scenarios() {
			t.Run(step+"/"+s.desc, func(t *testing.T) {
				f := healthy()
				c := newChecker(f)
				var begin Snapshot
				if step == "End" {
					var r extproto.Result
					begin, r = c.Begin()
					expectResult(t, "Begin", r, "")
					f.take()
				}
				s.setup(f, c)

				var snap Snapshot
				var r extproto.Result
				if step == "Begin" {
					snap, r = c.Begin()
				} else {
					snap, r = c.End(begin)
				}
				expectResult(t, step, r, s.name, s.msg...)
				expectCalls(t, step, f, s.calls...)
				expectNoData(t, step, snap)

				// The daemon keeps working once the cause is gone.
				h := healthy()
				*f = *h
				c.MinMinor = extproto.MinExtensionMinor
				if _, r := c.Begin(); r.Name() != "" {
					t.Errorf("Begin after recovery: %q (%s)", r.Name(), r.Message())
				}
			})
		}
	}
}

// AC-109: the results a–h have distinct exit codes; the unknown and the
// unreadable state share the general result, outside a–h.
func TestScenarioExitCodes(t *testing.T) {
	codes := map[string]int{}
	byDesc := map[string]extproto.Result{}
	for _, s := range scenarios() {
		f := healthy()
		c := newChecker(f)
		s.setup(f, c)
		_, r := c.Begin()
		byDesc[s.desc] = r
		if old, ok := codes[r.Name()]; ok && old != r.ExitCode() {
			t.Errorf("%s: result %s has exit codes %d and %d", s.desc, r.Name(), old, r.ExitCode())
		}
		codes[r.Name()] = r.ExitCode()
	}
	// d comes from End.
	f := healthy()
	c := newChecker(f)
	begin, _ := c.Begin()
	f.shell.PID++
	_, d := c.End(begin)
	codes[d.Name()] = d.ExitCode()

	seen := map[int]string{0: "success"}
	for name, code := range codes {
		if other, dup := seen[code]; dup {
			t.Errorf("%s and %s share exit code %d", name, other, code)
		}
		seen[code] = name
	}
	if len(codes) != 9 {
		t.Errorf("got %d distinct results, want 9 (a–h + general): %v", len(codes), codes)
	}
	unknown, unreadable := byDesc["unknown state 42"], byDesc["unreadable state"]
	if unknown.Name() != unreadable.Name() || unknown.ExitCode() != unreadable.ExitCode() {
		t.Errorf("unknown %q/%d and unreadable %q/%d differ", unknown.Name(), unknown.ExitCode(), unreadable.Name(), unreadable.ExitCode())
	}
	if a, g := byDesc["a: disabled (INACTIVE)"], byDesc["g: OUT_OF_DATE"]; a.ExitCode() == g.ExitCode() {
		t.Errorf("a and g share exit code %d", a.ExitCode())
	}
}

// §2.3: a record with a missing or wrongly typed key rejects the whole
// GetWindows reply → ExtensionFailed naming the key and the record id.
func TestBadRecordRejectsReply(t *testing.T) {
	cases := []struct {
		desc string
		edit func(map[string]dbus.Variant)
		key  string
	}{
		{"missing key", func(m map[string]dbus.Variant) { delete(m, "stacking_index") }, "stacking_index"},
		{"wrong type", func(m map[string]dbus.Variant) { m["pid"] = dbus.MakeVariant(int32(1)) }, "pid"},
	}
	for _, step := range []string{"Begin", "End"} {
		for _, tc := range cases {
			f := healthy()
			c := newChecker(f)
			begin, _ := c.Begin()
			f.take()
			tc.edit(f.recs[1])
			var snap Snapshot
			var r extproto.Result
			if step == "Begin" {
				snap, r = c.Begin()
			} else {
				snap, r = c.End(begin)
			}
			what := step + ", " + tc.desc
			expectResult(t, what, r, "ExtensionFailed", tc.key, "3312616036")
			expectCalls(t, what, f, "Version", "GetWindows")
			expectNoData(t, what, snap)
		}
	}
}

// A panic below the check becomes ExtensionFailed; the next step works.
func TestPanicDoesNotEscape(t *testing.T) {
	for _, where := range []string{"Version", "GetWindows", "GetExtensionInfo"} {
		f := healthy()
		if where == "GetExtensionInfo" {
			f.versionErr = callErr(errUnknownMethod, "")
		}
		f.panicIn = where
		c := newChecker(f)
		var snap Snapshot
		var r extproto.Result
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("panic in %s escaped Begin: %v", where, p)
				}
			}()
			snap, r = c.Begin()
		}()
		expectResult(t, "panic in "+where, r, "ExtensionFailed", "PREPPY-TEST-PANIC")
		expectNoData(t, "panic in "+where, snap)

		f.panicIn, f.versionErr = "", nil
		if _, r := c.Begin(); r.Name() != "" {
			t.Errorf("Begin after panic in %s: %q", where, r.Name())
		}
	}
}

// Every call of a step runs under the step's deadline.
func TestStepDeadline(t *testing.T) {
	f := healthy()
	c := newChecker(f)
	c.Timeout = 3 * time.Second
	c.Begin()
	if len(f.deadlines) != 2 {
		t.Fatalf("deadlines = %v", f.deadlines)
	}
	for i, d := range f.deadlines {
		if d <= 0 || d > c.Timeout {
			t.Errorf("call %d: time to deadline %v, want in (0, %v]", i, d, c.Timeout)
		}
	}
}
