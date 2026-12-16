// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/extdirs"
	"github.com/bakiatmaca/preppy/preppy/internal/service"
)

// The tests of this package must not depend on the extension copies of the
// machine they run on.
func init() { extensionShadow = noShadow }

func noShadow() (extdirs.Shadow, bool) { return extdirs.Shadow{}, false }

// FR-408 / AC-408: preppy, ppsave start and pprestore print the warning with
// the path to remove; output and exit code are otherwise unchanged. Other
// commands print nothing more.
func TestShadowWarning(t *testing.T) {
	sh := extdirs.Shadow{User: "/home/u/.local/share/gnome-shell/extensions/x", System: "/usr/share/gnome-shell/extensions/x"}
	extMissing := dbus.Error{Name: service.ErrorPrefix + "ExtensionMissing", Body: []any{"d"}}
	tests := []struct {
		argv    []string
		session func() *fakeSession
		connErr error
		warn    bool
	}{
		{[]string{"preppy"}, func() *fakeSession { return &fakeSession{minor: 2} }, nil, true},
		{[]string{"preppy"}, nil, errors.New("no bus"), true},
		{[]string{"/usr/bin/ppsave", "start"}, func() *fakeSession { return &fakeSession{minor: 2} }, nil, true},
		{[]string{"preppy", "save", "start"}, func() *fakeSession { return &fakeSession{minor: 2, err: extMissing} }, nil, true},
		{[]string{"pprestore", "--yes"}, nil, errors.New("no bus"), true},
		{[]string{"preppy", "restore", "--dry-run"}, nil, errors.New("no bus"), true},
		{[]string{"ppsave", "stop"}, func() *fakeSession { return &fakeSession{minor: 2, body: []any{"/p", uint32(1), []string{}}} }, nil, false},
		{[]string{"preppy", "--version"}, nil, nil, false},
		{[]string{"pprestore", "--bogus"}, nil, nil, false},
	}
	defer func() { extensionShadow = noShadow }()
	for _, tt := range tests {
		name := strings.Join(tt.argv, " ")
		run := func(shadow bool) (int, string, string) {
			extensionShadow = noShadow
			if shadow {
				extensionShadow = func() (extdirs.Shadow, bool) { return sh, true }
			}
			var s *fakeSession
			if tt.session != nil {
				s = tt.session()
			}
			return runCLI(tt.argv, s, tt.connErr)
		}
		code0, out0, err0 := run(false)
		code, out, errOut := run(true)
		if code != code0 || out != out0 {
			t.Errorf("%s: code %d out %q; without the shadow %d %q", name, code, out, code0, out0)
		}
		if !tt.warn {
			if errOut != err0 {
				t.Errorf("%s: stderr %q, want %q (no warning)", name, errOut, err0)
			}
			continue
		}
		warning, rest, ok := strings.Cut(errOut, "\n")
		if !ok || rest != err0 || !strings.HasPrefix(warning, "preppy: warning: ") ||
			!strings.Contains(warning, "rm -r "+sh.User) || !strings.Contains(warning, sh.System) {
			t.Errorf("%s: stderr %q; want the warning line, then %q", name, errOut, err0)
		}
	}
}
