// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"

	"github.com/bakiatmaca/preppy/preppy/internal/shellclient"
)

// The tests of this package must not talk to the GNOME Shell of the machine
// they run on.
func init() { extensionOffer = noOffer }

func noOffer(bool, io.Reader, io.Writer, io.Writer) {}

// FR-409: ppsave start and pprestore (with valid flags) run the check
// before the daemon is called; --yes is passed on. Other commands do not.
func TestExtensionOfferCalls(t *testing.T) {
	tests := []struct {
		argv   []string
		called bool
		yes    bool
	}{
		{[]string{"ppsave", "start"}, true, false},
		{[]string{"preppy", "save", "start"}, true, false},
		{[]string{"pprestore"}, true, false},
		{[]string{"pprestore", "--dry-run"}, true, false},
		{[]string{"pprestore", "--yes"}, true, true},
		{[]string{"preppy", "restore", "--dry-run", "--yes"}, true, true},
		{[]string{"ppsave", "stop"}, false, false},
		{[]string{"preppy"}, false, false},
		{[]string{"preppy", "--version"}, false, false},
		{[]string{"pprestore", "--bogus"}, false, false},
	}
	defer func() { extensionOffer = noOffer }()
	for _, tt := range tests {
		name := strings.Join(tt.argv, " ")
		var called, yes, beforeConnect bool
		connected := false
		extensionOffer = func(y bool, _ io.Reader, out, _ io.Writer) {
			called, yes, beforeConnect = true, y, !connected
			out.Write([]byte("OFFER\n"))
		}
		var o, e bytes.Buffer
		cli(tt.argv, strings.NewReader(""), &o, &e, func() (session, error) {
			connected = true
			return nil, errors.New("no bus")
		})
		if called != tt.called || yes != tt.yes {
			t.Errorf("%s: called %v yes %v; want %v %v", name, called, yes, tt.called, tt.yes)
		}
		if called && !beforeConnect {
			t.Errorf("%s: the check must run before the daemon is called", name)
		}
	}
}

// The offer never changes the exit code (FR-409).
func TestExtensionOfferKeepsExitCode(t *testing.T) {
	defer func() { extensionOffer = noOffer }()
	for _, argv := range [][]string{{"ppsave", "start"}, {"pprestore", "--yes"}} {
		code0, _, _ := runCLI(argv, nil, errors.New("no bus"))
		extensionOffer = func(_ bool, _ io.Reader, _, errOut io.Writer) { errOut.Write([]byte("preppy: x\n")) }
		code, _, errOut := runCLI(argv, nil, errors.New("no bus"))
		extensionOffer = noOffer
		if code != code0 || !strings.HasPrefix(errOut, "preppy: x\n") {
			t.Errorf("%v: code %d (without offer %d), stderr %q", argv, code, code0, errOut)
		}
	}
}

// ask reads exactly one line, so that pprestore's "Continue?" gets the next.
func TestAsk(t *testing.T) {
	in := strings.NewReader("Yes\ny\n")
	var out bytes.Buffer
	if !ask("Q? ", in, &out) || out.String() != "Q? " {
		t.Errorf("first answer: out %q", out.String())
	}
	rest, _ := io.ReadAll(in)
	if string(rest) != "y\n" {
		t.Errorf("left %q, want the second line", rest)
	}
	for _, a := range []string{"", "n\n", "yy\n"} {
		if ask("Q? ", strings.NewReader(a), io.Discard) {
			t.Errorf("answer %q taken as yes", a)
		}
	}
	out.Reset()
	if !ask("Q? ", strings.NewReader("y"), &out) || out.String() != "Q? \n" {
		t.Errorf("yes at EOF: out %q", out.String())
	}
}

// shellCaller records shellAPI's calls and answers them.
type shellCaller struct {
	dest, method string
	path         dbus.ObjectPath
	args         []any
	body         []any
	err          error
}

func (c *shellCaller) Call(_ context.Context, dest string, path dbus.ObjectPath, method string, _ dbus.Flags, args ...any) ([]any, error) {
	c.dest, c.path, c.method, c.args = dest, path, method, args
	return c.body, c.err
}

func TestShellAPI(t *testing.T) {
	info := map[string]dbus.Variant{"state": dbus.MakeVariant(float64(2))}
	c := &shellCaller{body: []any{info}}
	got, err := shellAPI{c}.Info(context.Background())
	if err != nil || len(got) != 1 || c.dest != "org.gnome.Shell" || c.path != "/org/gnome/Shell" ||
		c.method != "org.gnome.Shell.Extensions.GetExtensionInfo" || len(c.args) != 1 || c.args[0] != shellclient.ExtensionUUID {
		t.Errorf("Info: %v %v; call %+v", got, err, c)
	}
	c = &shellCaller{body: []any{true}}
	ok, err := shellAPI{c}.Enable(context.Background())
	if !ok || err != nil || c.method != "org.gnome.Shell.Extensions.EnableExtension" || c.args[0] != shellclient.ExtensionUUID {
		t.Errorf("Enable: %v %v; call %+v", ok, err, c)
	}
	if _, err := (shellAPI{&shellCaller{body: []any{"x"}}}).Info(context.Background()); err == nil {
		t.Error("Info: a bad reply must be an error")
	}
	if _, err := (shellAPI{&shellCaller{body: []any{uint32(1)}}}).Enable(context.Background()); err == nil {
		t.Error("Enable: a bad reply must be an error")
	}
	if _, err := (shellAPI{&shellCaller{err: errors.New("down")}}).Info(context.Background()); err == nil {
		t.Error("Info: a call error must be returned")
	}
}
