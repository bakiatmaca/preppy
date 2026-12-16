// SPDX-License-Identifier: GPL-2.0-or-later

package extproto

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

const (
	errUnknownMethod    = "org.freedesktop.DBus.Error.UnknownMethod"
	errUnknownObject    = "org.freedesktop.DBus.Error.UnknownObject"
	errUnknownInterface = "org.freedesktop.DBus.Error.UnknownInterface"
	errAccessDenied     = "org.freedesktop.DBus.Error.AccessDenied"
	errServiceUnknown   = "org.freedesktop.DBus.Error.ServiceUnknown"
	errNameHasNoOwner   = "org.freedesktop.DBus.Error.NameHasNoOwner"
	errFailed           = "org.freedesktop.DBus.Error.Failed"
)

// Results and draft exit codes of docs/protocol.md §5.2.
var wantExit = map[string]int{
	"ExtensionMissing":      2,
	"ExtensionIncompatible": 3,
	"CallerRejected":        4,
	"ShellRestarted":        5,
	"ShellNotRunning":       6,
	"ExtensionFailed":       8,
	"ExtensionError":        10,
	"ExtensionOutOfDate":    11,
	"ExtensionBusy":         12,
}

// The three ways Preppy1 can be missing (docs/protocol.md §5.2 a).
var missingPreppy1 = []string{errUnknownMethod, errUnknownObject, errUnknownInterface}

// safe runs f and fails the test if it panics.
func safe(t *testing.T, what string, f func() Result) (r Result) {
	t.Helper()
	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("%s: panic: %v", what, p)
		}
	}()
	return f()
}

func classifyOK(t *testing.T, in Input) Result {
	t.Helper()
	return safe(t, fmt.Sprintf("Classify(%s)", describe(in)), func() Result { return Classify(in) })
}

func describe(in Input) string {
	var b strings.Builder
	if in.Preppy1Err != nil {
		fmt.Fprintf(&b, "Preppy1Err=%s ", in.Preppy1Err.Name)
	} else {
		fmt.Fprintf(&b, "Version=%d ", in.Version)
	}
	if in.ExtInfo != nil {
		fmt.Fprintf(&b, "ExtInfo=%v ", in.ExtInfo)
	}
	if in.ExtInfoErr != nil {
		fmt.Fprintf(&b, "ExtInfoErr=%s ", in.ExtInfoErr.Name)
	}
	return strings.TrimSpace(b.String())
}

// missingWithInfo is a Preppy1 call that found no Preppy1, followed by a
// GetExtensionInfo that returned info.
func missingWithInfo(preppy1Err string, info map[string]dbus.Variant) Input {
	return Input{
		Preppy1Err: &CallError{Name: preppy1Err, Message: "No such interface"},
		ExtInfo:    info,
		SelfExe:    "/usr/bin/preppyd",
	}
}

func state(v float64) map[string]dbus.Variant {
	return map[string]dbus.Variant{"state": dbus.MakeVariant(v)}
}

// expectResult checks name, exit code and message fragments of r.
func expectResult(t *testing.T, what string, r Result, name string, msgParts ...string) {
	t.Helper()
	if r.Name() != name {
		t.Errorf("%s: Name() = %q, want %q", what, r.Name(), name)
		return
	}
	if code, ok := wantExit[name]; ok && r.ExitCode() != code {
		t.Errorf("%s: ExitCode() = %d, want %d", what, r.ExitCode(), code)
	}
	for _, p := range msgParts {
		if !strings.Contains(r.Message(), p) {
			t.Errorf("%s: Message() = %q, does not contain %q", what, r.Message(), p)
		}
	}
}

func expectSuccess(t *testing.T, what string, r Result) {
	t.Helper()
	if r.Name() != "" || r.ExitCode() != 0 {
		t.Errorf("%s: got %q (exit %d), want success (\"\", 0)", what, r.Name(), r.ExitCode())
	}
}

// FR-108 / §4: Version < minimum → b; at or above it → success. Classify uses
// MinExtensionMinor (0 in v1.0), so every Version is accepted there.
func TestClassifyVersion(t *testing.T) {
	below := safe(t, "classify(Version 0, min 1)", func() Result { return classify(Input{Version: 0}, 1) })
	expectResult(t, "Version 0 < min 1", below, "ExtensionIncompatible", "log out and log back in")

	below = safe(t, "classify(Version 4, min 5)", func() Result { return classify(Input{Version: 4}, 5) })
	expectResult(t, "Version 4 < min 5", below, "ExtensionIncompatible", "log out and log back in")

	for _, v := range []uint32{1, 2, 99} {
		r := safe(t, "classify", func() Result { return classify(Input{Version: v}, 1) })
		expectSuccess(t, fmt.Sprintf("Version %d >= min 1", v), r)
	}

	if MinExtensionMinor != 0 {
		t.Errorf("MinExtensionMinor = %d, want 0 (v1.0, docs/protocol.md §4)", MinExtensionMinor)
	}
	for _, v := range []uint32{0, 1, 7} {
		expectSuccess(t, fmt.Sprintf("Classify Version %d", v), classifyOK(t, Input{Version: v}))
	}
}

// §5.3: Preppy1 missing and GetExtensionInfo says not installed or disabled → a,
// one result for both (AC-109a). With no ExtInfoErr, an empty or nil ExtInfo
// means "not installed" (T-020 always sets ExtInfoErr when the query fails).
func TestClassifyNotInstalledOrDisabled(t *testing.T) {
	infos := map[string]map[string]dbus.Variant{
		"nil ExtInfo, no ExtInfoErr": nil,
		"empty a{sv} (unknown uuid)": {},
		"INACTIVE (2)":               state(2),
		"INITIALIZED (6)":            state(6),
		"UNINSTALLED (99)":           state(99),
	}
	for _, pe := range missingPreppy1 {
		var codes []int
		for desc, info := range infos {
			r := classifyOK(t, missingWithInfo(pe, info))
			expectResult(t, pe+" + "+desc, r, "ExtensionMissing", "install or enable")
			codes = append(codes, r.ExitCode())
		}
		for _, c := range codes {
			if c != codes[0] {
				t.Errorf("%s: not installed and disabled give different exit codes %v", pe, codes)
				break
			}
		}
	}
}

// §5.3: Preppy1 missing but the extension is ACTIVE → major version mismatch → b.
func TestClassifyActiveWithoutPreppy1(t *testing.T) {
	for _, pe := range missingPreppy1 {
		r := classifyOK(t, missingWithInfo(pe, state(1)))
		expectResult(t, pe+" + ACTIVE", r, "ExtensionIncompatible", "log out and log back in")
	}
}

// §5.3: ERROR → f, the extension's error text shown as it is (AC-109f).
func TestClassifyExtensionError(t *testing.T) {
	texts := []string{
		"PREPPY-TEST-ERROR",
		"PREPPY-TEST-ERROR: A different version was loaded previously. You need to log out for changes to take effect.",
	}
	for _, pe := range missingPreppy1 {
		for _, text := range texts {
			info := state(3)
			info["error"] = dbus.MakeVariant(text)
			r := classifyOK(t, missingWithInfo(pe, info))
			expectResult(t, pe+" + ERROR", r, "ExtensionError", text)
		}
	}
}

// §5.3: ERROR whose error key is missing or not a string is still f; the
// message says there is no error text.
func TestClassifyExtensionErrorWithoutText(t *testing.T) {
	cases := map[string]map[string]dbus.Variant{
		"no error key":    state(3),
		"error as uint32": {"state": dbus.MakeVariant(float64(3)), "error": dbus.MakeVariant(uint32(5))},
		"error as array":  {"state": dbus.MakeVariant(float64(3)), "error": dbus.MakeVariant([]string{"PREPPY-TEST-ERROR"})},
		"error as variant": {"state": dbus.MakeVariant(float64(3)),
			"error": dbus.MakeVariant(dbus.MakeVariant("PREPPY-TEST-ERROR"))},
	}
	for desc, info := range cases {
		r := classifyOK(t, missingWithInfo(errUnknownMethod, info))
		expectResult(t, "ERROR, "+desc, r, "ExtensionError", "no error text")
	}
}

// §5.3: OUT_OF_DATE → g, "update the extension", a code other than a's (AC-109g).
func TestClassifyOutOfDate(t *testing.T) {
	for _, pe := range missingPreppy1 {
		r := classifyOK(t, missingWithInfo(pe, state(4)))
		expectResult(t, pe+" + OUT_OF_DATE", r, "ExtensionOutOfDate", "update the extension")
		a := classifyOK(t, missingWithInfo(pe, state(2)))
		if r.ExitCode() == a.ExitCode() {
			t.Errorf("%s: OUT_OF_DATE and INACTIVE share exit code %d", pe, r.ExitCode())
		}
	}
}

// §5.3: ACTIVATING, DEACTIVATING, DOWNLOADING → h, one result for the three.
func TestClassifyBusy(t *testing.T) {
	for _, pe := range missingPreppy1 {
		for _, s := range []float64{8, 7, 5} {
			r := classifyOK(t, missingWithInfo(pe, state(s)))
			expectResult(t, fmt.Sprintf("%s + state %v", pe, s), r, "ExtensionBusy", "wait and try again")
		}
	}
}

// §5.3: an unknown state, or a state that is not a d, → ExtensionFailed with
// the raw value in the message.
func TestClassifyUnknownState(t *testing.T) {
	cases := []struct {
		desc string
		v    dbus.Variant
		raw  string
	}{
		{"state 42", dbus.MakeVariant(float64(42)), "42"},
		{"state 0", dbus.MakeVariant(float64(0)), "0"},
		{"state -1", dbus.MakeVariant(float64(-1)), "-1"},
		{"state 1.5", dbus.MakeVariant(1.5), "1.5"},
		{"state 3.9", dbus.MakeVariant(3.9), "3.9"},
		{"state 99.5", dbus.MakeVariant(99.5), "99.5"},
		{"state as string", dbus.MakeVariant("ACTIVE"), "ACTIVE"},
		{"state as uint32", dbus.MakeVariant(uint32(77)), "77"},
		{"state as int32", dbus.MakeVariant(int32(-5)), "-5"},
	}
	for _, pe := range missingPreppy1 {
		for _, c := range cases {
			info := map[string]dbus.Variant{"state": c.v}
			r := classifyOK(t, missingWithInfo(pe, info))
			expectResult(t, pe+" + "+c.desc, r, "ExtensionFailed", c.raw)
		}
	}
}

// §5.3: GetExtensionInfo itself fails. ServiceUnknown / NameHasNoOwner → e;
// any other error → ExtensionFailed, naming that error, its text and the
// first Preppy1 error.
func TestClassifyExtensionInfoCallFails(t *testing.T) {
	for _, pe := range missingPreppy1 {
		in := missingWithInfo(pe, nil)
		in.ExtInfoErr = &CallError{Name: errFailed, Message: "PREPPY-TEST-QUERY-ERROR"}
		r := classifyOK(t, in)
		expectResult(t, pe+" + GetExtensionInfo Failed", r, "ExtensionFailed",
			errFailed, "PREPPY-TEST-QUERY-ERROR", pe)

		for _, gone := range []string{errServiceUnknown, errNameHasNoOwner} {
			in := missingWithInfo(pe, nil)
			in.ExtInfoErr = &CallError{Name: gone, Message: "The name org.gnome.Shell was not provided by any .service files"}
			expectResult(t, pe+" + GetExtensionInfo "+gone, classifyOK(t, in), "ShellNotRunning", "GNOME Shell is not running")
		}
	}
}

// When GetExtensionInfo returned an error, its data is not trusted: the error
// alone decides, by the §5.3 rule, even if ExtInfo is also set.
func TestClassifyExtInfoErrOverridesInfo(t *testing.T) {
	in := missingWithInfo(errUnknownMethod, state(2))
	in.ExtInfoErr = &CallError{Name: errFailed, Message: "PREPPY-TEST-QUERY-ERROR"}
	expectResult(t, "state 2 + Failed", classifyOK(t, in), "ExtensionFailed", errFailed, "PREPPY-TEST-QUERY-ERROR")

	in = missingWithInfo(errUnknownMethod, state(2))
	in.ExtInfoErr = &CallError{Name: errServiceUnknown, Message: "The name org.gnome.Shell was not provided by any .service files"}
	expectResult(t, "state 2 + ServiceUnknown", classifyOK(t, in), "ShellNotRunning", "GNOME Shell is not running")
}

// With a successful Preppy1 call, ExtInfo and ExtInfoErr are ignored: only
// Version decides.
func TestClassifyPreppy1OKIgnoresExtInfo(t *testing.T) {
	extras := []struct {
		desc string
		info map[string]dbus.Variant
		err  *CallError
	}{
		{"ERROR info", map[string]dbus.Variant{"state": dbus.MakeVariant(float64(3)), "error": dbus.MakeVariant("PREPPY-TEST-ERROR")}, nil},
		{"INACTIVE info", state(2), nil},
		{"Failed query", nil, &CallError{Name: errFailed, Message: "PREPPY-TEST-QUERY-ERROR"}},
		{"ServiceUnknown query", nil, &CallError{Name: errServiceUnknown}},
	}
	for _, x := range extras {
		// Version below the minimum: b, whatever ExtInfo says.
		r := safe(t, "classify", func() Result {
			return classify(Input{Version: 0, ExtInfo: x.info, ExtInfoErr: x.err}, 1)
		})
		expectResult(t, "Version 0 < min 1 + "+x.desc, r, "ExtensionIncompatible", "log out and log back in")

		// Version at or above the minimum: success.
		r = safe(t, "classify", func() Result {
			return classify(Input{Version: 1, ExtInfo: x.info, ExtInfoErr: x.err}, 1)
		})
		expectSuccess(t, "Version 1 >= min 1 + "+x.desc, r)
		expectSuccess(t, "Classify Version 0 + "+x.desc,
			classifyOK(t, Input{Version: 0, ExtInfo: x.info, ExtInfoErr: x.err}))
	}
}

// §5.2 c: AccessDenied → CallerRejected, with the daemon's own exe path.
func TestClassifyAccessDenied(t *testing.T) {
	for _, exe := range []string{"/usr/bin/preppyd", "/home/dev/src/preppy/preppyd-dev"} {
		in := Input{
			Preppy1Err: &CallError{Name: errAccessDenied, Message: "caller not allowed"},
			SelfExe:    exe,
		}
		expectResult(t, "AccessDenied, exe "+exe, classifyOK(t, in), "CallerRejected", exe, "allow list")
	}
}

// §5.2 e: the Preppy1 call finds no org.gnome.Shell → ShellNotRunning.
func TestClassifyShellNotRunning(t *testing.T) {
	for _, name := range []string{errServiceUnknown, errNameHasNoOwner} {
		in := Input{Preppy1Err: &CallError{Name: name, Message: "The name org.gnome.Shell was not provided by any .service files"}}
		expectResult(t, name, classifyOK(t, in), "ShellNotRunning", "GNOME Shell is not running")
	}
}

// §5.2: Failed and error names the daemon does not know → ExtensionFailed,
// with the error name and message.
func TestClassifyOtherErrors(t *testing.T) {
	for _, name := range []string{
		errFailed,
		"org.freedesktop.DBus.Error.NoReply",
		"org.freedesktop.DBus.Error.Timeout",
		"com.example.Something.Weird",
	} {
		in := Input{Preppy1Err: &CallError{Name: name, Message: "PREPPY-TEST-CALL-ERROR"}}
		expectResult(t, name, classifyOK(t, in), "ExtensionFailed", name, "PREPPY-TEST-CALL-ERROR")
	}
}

// §5.3: INACTIVE or INITIALIZED with enabled true (a locked screen) is
// ExtensionMissing with its own sub-cause and message; enabled false, missing
// or of another type is "disabled". The exit code is that of (a).
func TestClassifyEnabledNotRunning(t *testing.T) {
	disabled := classifyOK(t, missingWithInfo(errUnknownMethod, state(2)))
	for _, s := range []float64{2, 6} {
		info := state(s)
		info["enabled"] = dbus.MakeVariant(true)
		r := classifyOK(t, missingWithInfo(errUnknownMethod, info))
		expectResult(t, fmt.Sprintf("state %v, enabled true", s), r, "ExtensionMissing", "enabled but not running", "screen locked")
		if r.ExitCode() != disabled.ExitCode() || r.Detail() != DetailNotRunning {
			t.Errorf("state %v: exit %d detail %q; want exit %d detail %q", s, r.ExitCode(), r.Detail(), disabled.ExitCode(), DetailNotRunning)
		}
		// The CLI rebuilds the result from the D-Bus error name and detail.
		back, ok := ResultFromName(r.Name(), r.Detail())
		if !ok || back.Message() != r.Message() || back.ExitCode() != r.ExitCode() {
			t.Errorf("state %v: ResultFromName gives %q, want %q", s, back.Message(), r.Message())
		}
	}
	for desc, v := range map[string]dbus.Variant{"enabled false": dbus.MakeVariant(false), "enabled string": dbus.MakeVariant("true")} {
		info := state(2)
		info["enabled"] = v
		r := classifyOK(t, missingWithInfo(errUnknownMethod, info))
		expectResult(t, desc, r, "ExtensionMissing", "install or enable")
		if r.Detail() != "disabled" {
			t.Errorf("%s: detail %q, want disabled", desc, r.Detail())
		}
	}
}

// §5.3: outside INACTIVE/INITIALIZED, enabled and other keys do not change
// the result.
func TestClassifyEnabledIgnored(t *testing.T) {
	with := func(s float64, extra map[string]any) map[string]dbus.Variant {
		m := state(s)
		for k, v := range extra {
			m[k] = dbus.MakeVariant(v)
		}
		return m
	}
	cases := []struct {
		desc string
		info map[string]dbus.Variant
		want string
	}{
		{"ACTIVE, enabled false", with(1, map[string]any{"enabled": false}), "ExtensionIncompatible"},
		{"no state, enabled true", map[string]dbus.Variant{"enabled": dbus.MakeVariant(true)}, "ExtensionMissing"},
		{"OUT_OF_DATE, enabled true", with(4, map[string]any{"enabled": true}), "ExtensionOutOfDate"},
		{"INACTIVE, other keys", with(2, map[string]any{
			"uuid": "preppy@bakiatmaca.github.io", "path": "/x", "error": "", "version": float64(3),
			"shell-version": []dbus.Variant{dbus.MakeVariant("51")},
		}), "ExtensionMissing"},
	}
	for _, c := range cases {
		r := classifyOK(t, missingWithInfo(errUnknownMethod, c.info))
		expectResult(t, c.desc, r, c.want)
	}
}

// §5.2 d: a different (pid, starttime) at Begin and End → ShellRestarted; the
// same → success.
func TestClassifyCompareShell(t *testing.T) {
	begin := ShellID{PID: 64052, StartTime: 1452566}
	for _, end := range []ShellID{
		{PID: 64053, StartTime: 1452566},
		{PID: 64052, StartTime: 1452567},
		{PID: 70000, StartTime: 9999999},
	} {
		r := safe(t, "CompareShell", func() Result { return CompareShell(begin, end) })
		expectResult(t, fmt.Sprintf("CompareShell(%v, %v)", begin, end), r, "ShellRestarted", "recording is invalid")
	}
	same := safe(t, "CompareShell", func() Result { return CompareShell(begin, begin) })
	expectSuccess(t, "CompareShell same", same)
}

// Odd inputs do not panic and give the expected result.
func TestClassifyOddInputs(t *testing.T) {
	cases := []struct {
		desc string
		v    dbus.Variant
	}{
		{"zero Variant", dbus.Variant{}},
		{"NaN", dbus.MakeVariant(math.NaN())},
		{"+Inf", dbus.MakeVariant(math.Inf(1))},
		{"-Inf", dbus.MakeVariant(math.Inf(-1))},
		{"1e300", dbus.MakeVariant(1e300)},
		{"-1e300", dbus.MakeVariant(-1e300)},
		{"nested variant", dbus.MakeVariant(dbus.MakeVariant(float64(1)))},
		{"array", dbus.MakeVariant([]float64{1})},
	}
	for _, c := range cases {
		info := map[string]dbus.Variant{"state": c.v}
		r := classifyOK(t, missingWithInfo(errUnknownMethod, info))
		expectResult(t, "state "+c.desc, r, "ExtensionFailed")
	}
	// Empty messages and an empty exe path still give the right result.
	in := Input{Preppy1Err: &CallError{Name: errAccessDenied}}
	expectResult(t, "AccessDenied, no message, no exe", classifyOK(t, in), "CallerRejected")
	in = Input{Preppy1Err: &CallError{Name: errFailed}}
	expectResult(t, "Failed, no message", classifyOK(t, in), "ExtensionFailed", errFailed)
}

// Every result has the §5.2 draft exit code; all codes differ from each other
// and from success (0).
func TestResultExitCodes(t *testing.T) {
	withErr := func(name string) Input {
		in := missingWithInfo(errUnknownMethod, nil)
		in.ExtInfoErr = &CallError{Name: name}
		return in
	}
	results := map[string]Result{
		"ExtensionMissing":      classifyOK(t, missingWithInfo(errUnknownMethod, map[string]dbus.Variant{})),
		"ExtensionIncompatible": classifyOK(t, missingWithInfo(errUnknownMethod, state(1))),
		"CallerRejected":        classifyOK(t, Input{Preppy1Err: &CallError{Name: errAccessDenied}, SelfExe: "/usr/bin/preppyd"}),
		"ShellRestarted":        safe(t, "CompareShell", func() Result { return CompareShell(ShellID{1, 1}, ShellID{2, 2}) }),
		"ShellNotRunning":       classifyOK(t, withErr(errServiceUnknown)),
		"ExtensionFailed":       classifyOK(t, withErr(errFailed)),
		"ExtensionError":        classifyOK(t, missingWithInfo(errUnknownMethod, state(3))),
		"ExtensionOutOfDate":    classifyOK(t, missingWithInfo(errUnknownMethod, state(4))),
		"ExtensionBusy":         classifyOK(t, missingWithInfo(errUnknownMethod, state(8))),
	}
	if len(results) != len(wantExit) {
		t.Fatalf("test table: %d results, want %d", len(results), len(wantExit))
	}
	seen := map[int]string{0: "success"}
	for name, r := range results {
		if r.Name() != name {
			t.Errorf("%s: Name() = %q", name, r.Name())
			continue
		}
		code := r.ExitCode()
		if code != wantExit[name] {
			t.Errorf("%s: ExitCode() = %d, want %d", name, code, wantExit[name])
		}
		if other, dup := seen[code]; dup {
			t.Errorf("%s: exit code %d already used by %s", name, code, other)
		}
		seen[code] = name
		if r.Message() == "" {
			t.Errorf("%s: empty Message()", name)
		}
	}
}
