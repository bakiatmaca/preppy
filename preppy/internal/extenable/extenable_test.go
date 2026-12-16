// SPDX-License-Identifier: GPL-2.0-or-later

package extenable

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// fakeShell answers Info with infos in turn (the last one repeats) and
// Enable with enableOK/enableErr.
type fakeShell struct {
	infos     []map[string]dbus.Variant
	infoErr   error
	enableOK  bool
	enableErr error
	enabled   int
	infoCalls int
}

func (f *fakeShell) Info(context.Context) (map[string]dbus.Variant, error) {
	f.infoCalls++
	if f.infoErr != nil {
		return nil, f.infoErr
	}
	i := f.infoCalls - 1
	if i >= len(f.infos) {
		i = len(f.infos) - 1
	}
	return f.infos[i], nil
}

func (f *fakeShell) Enable(context.Context) (bool, error) {
	f.enabled++
	return f.enableOK, f.enableErr
}

func st(s float64) map[string]dbus.Variant {
	return map[string]dbus.Variant{"state": dbus.MakeVariant(s)}
}

var empty = map[string]dbus.Variant{}

type result struct {
	asked   bool
	enabled int
	out     string
	errOut  string
}

func run(sh *fakeShell, e Env, answer bool) result {
	var out, errOut bytes.Buffer
	var r result
	e.Out, e.ErrOut = &out, &errOut
	e.Ask = func(q string) bool {
		r.asked = true
		if q != Question {
			panic("question " + q)
		}
		return answer
	}
	e.Sleep = func(time.Duration) {}
	Offer(context.Background(), sh, e)
	r.enabled, r.out, r.errOut = sh.enabled, out.String(), errOut.String()
	return r
}

const hint = "enable it with: " + EnableCommand + "\n"

// AC-409a: disabled, terminal, yes → enabled and active.
func TestEnableOnYes(t *testing.T) {
	for _, s := range []float64{stateInactive, stateInitialized} {
		sh := &fakeShell{infos: []map[string]dbus.Variant{st(s), st(8), st(stateActive)}, enableOK: true}
		r := run(sh, Env{Interactive: true}, true)
		if !r.asked || r.enabled != 1 || r.out != "Extension enabled.\n" || r.errOut != "" {
			t.Errorf("state %v: %+v", s, r)
		}
	}
}

// AC-409b: disabled, but no consent → nothing is enabled, the command is
// printed.
func TestNoConsent(t *testing.T) {
	tests := []struct {
		name   string
		env    Env
		answer bool
		asked  bool
	}{
		{"answer no", Env{Interactive: true}, false, true},
		{"not a terminal", Env{Interactive: false}, true, false},
		{"--yes", Env{Interactive: true, Yes: true}, true, false},
	}
	for _, tt := range tests {
		sh := &fakeShell{infos: []map[string]dbus.Variant{st(stateInactive)}, enableOK: true}
		r := run(sh, tt.env, tt.answer)
		if r.asked != tt.asked || r.enabled != 0 || r.out != "" || !strings.HasSuffix(r.errOut, hint) {
			t.Errorf("%s: %+v", tt.name, r)
		}
	}
}

// AC-409c: GNOME Shell does not know the extension; the message only when a
// system copy is on disk.
func TestNotLoaded(t *testing.T) {
	sh := &fakeShell{infos: []map[string]dbus.Variant{empty}}
	r := run(sh, Env{Interactive: true, SystemCopy: true}, true)
	if r.asked || r.enabled != 0 || !strings.Contains(r.errOut, "log out and log back in") {
		t.Errorf("system copy: %+v", r)
	}
	r = run(&fakeShell{infos: []map[string]dbus.Variant{empty}}, Env{Interactive: true}, true)
	if r.asked || r.errOut != "" || r.out != "" {
		t.Errorf("no system copy: %+v", r)
	}
}

// AC-409d and the other states: no question, no output.
func TestSilent(t *testing.T) {
	infos := map[string]map[string]dbus.Variant{
		"active":       st(stateActive),
		"error":        st(3),
		"out of date":  st(4),
		"activating":   st(8),
		"uninstalled":  st(99),
		"non-integer":  st(2.5),
		"wrong type":   {"state": dbus.MakeVariant(uint32(2))},
		"unknown kind": st(42),
	}
	for name, info := range infos {
		r := run(&fakeShell{infos: []map[string]dbus.Variant{info}}, Env{Interactive: true, SystemCopy: true}, true)
		if r.asked || r.enabled != 0 || r.out != "" || r.errOut != "" {
			t.Errorf("%s: %+v", name, r)
		}
	}
	r := run(&fakeShell{infoErr: errors.New("no shell")}, Env{Interactive: true, SystemCopy: true}, true)
	if r.asked || r.out != "" || r.errOut != "" {
		t.Errorf("shell unreachable: %+v", r)
	}
}

func TestEnableFails(t *testing.T) {
	tests := []struct {
		name string
		sh   *fakeShell
		want string
	}{
		{"refused", &fakeShell{infos: []map[string]dbus.Variant{st(stateInactive)}}, "refused"},
		{"call error", &fakeShell{infos: []map[string]dbus.Variant{st(stateInactive)}, enableErr: errors.New("boom")}, "boom"},
		{"never active", &fakeShell{infos: []map[string]dbus.Variant{st(stateInactive), {
			"state": dbus.MakeVariant(float64(3)), "error": dbus.MakeVariant("bad")}}, enableOK: true}, "state: ERROR: bad"},
	}
	for _, tt := range tests {
		r := run(tt.sh, Env{Interactive: true, Wait: time.Second, Poll: 100 * time.Millisecond}, true)
		if r.out != "" || !strings.Contains(r.errOut, tt.want) {
			t.Errorf("%s: %+v", tt.name, r)
		}
	}
}

// The wait is bounded: with the state never ACTIVE, Info is read
// Wait/Poll+1 times after the first read.
func TestWaitBounded(t *testing.T) {
	sh := &fakeShell{infos: []map[string]dbus.Variant{st(stateInactive), st(8)}, enableOK: true}
	run(sh, Env{Interactive: true, Wait: time.Second, Poll: 100 * time.Millisecond}, true)
	if sh.infoCalls != 1+11 {
		t.Errorf("Info calls %d, want 12", sh.infoCalls)
	}
}

// AC-409e: enabled but not running (locked screen) → no question, no
// EnableExtension and no output (the daemon reports it). enabled false or of
// another type is still offered.
func TestEnabledButNotRunning(t *testing.T) {
	for _, s := range []float64{stateInactive, stateInitialized} {
		info := map[string]dbus.Variant{"state": dbus.MakeVariant(s), "enabled": dbus.MakeVariant(true)}
		r := run(&fakeShell{infos: []map[string]dbus.Variant{info}, enableOK: true}, Env{Interactive: true}, true)
		if r.asked || r.enabled != 0 || r.out != "" || r.errOut != "" {
			t.Errorf("state %v: %+v", s, r)
		}
	}
	for name, en := range map[string]dbus.Variant{"false": dbus.MakeVariant(false), "wrong type": dbus.MakeVariant("true")} {
		info := map[string]dbus.Variant{"state": dbus.MakeVariant(float64(stateInactive)), "enabled": en}
		sh := &fakeShell{infos: []map[string]dbus.Variant{info, st(stateActive)}, enableOK: true}
		if r := run(sh, Env{Interactive: true}, true); !r.asked || r.enabled != 1 {
			t.Errorf("enabled %s: %+v", name, r)
		}
	}
}
