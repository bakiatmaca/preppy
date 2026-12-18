// SPDX-License-Identifier: GPL-2.0-or-later

package resolve

import (
	"io/fs"
	"reflect"
	"strings"
	"testing"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

// countFS counts the .desktop files read.
type countFS struct {
	fs.FS
	reads int
}

func (c *countFS) Open(name string) (fs.File, error) {
	if strings.HasSuffix(name, ".desktop") {
		c.reads++
	}
	return c.FS.Open(name)
}

// Security audit V-08: ResolveAll asks podman once per container and scans
// the data directories once, however many toolbox windows the recording
// has; the result is the same as Resolve for each window.
func TestResolveAllSharesToolboxLookups(t *testing.T) {
	w, containers := toolboxWorld()
	env := toolboxEnv(w, containers)
	asked := map[string]int{}
	env.ContainerExists = func(n string) (bool, error) { asked[n]++; return containers[n], nil }
	c := &countFS{FS: env.Root}
	env.Root = c

	var ws []record.Window
	for range 50 {
		ws = append(ws, toolboxWin("window:4", "dev-vscode", "/usr/share/code/code", "Code"))
		ws = append(ws, toolboxWin("window:5", "other", "/usr/bin/x", ""))
	}
	got := ResolveAll(ws, env)

	if asked["dev-vscode"] != 1 || asked["other"] != 1 {
		t.Errorf("ContainerExists calls = %v, want one per container", asked)
	}
	plain := toolboxEnv(w, containers)
	one := &countFS{FS: plain.Root}
	single := plain
	single.Root = one
	Resolve(ws[0], single)
	if c.reads != one.reads {
		t.Errorf(".desktop reads = %d, want %d (one scan)", c.reads, one.reads)
	}

	for i, win := range ws {
		if want := Resolve(win, plain); !reflect.DeepEqual(got[i], want) {
			t.Fatalf("window %d: ResolveAll = %+v, Resolve = %+v", i, got[i], want)
		}
	}
}

// Security audit P-10: the plan text masks a password and a token in a
// Nautilus location; the location given to Files is unchanged.
func TestResolveNautilusMasksLocation(t *testing.T) {
	w := newWorld()
	nw := win("org.gnome.Nautilus.desktop")
	nw.Locations = []string{"sftp://u:hunter2@h/x", "davs://h/p?token=abc123"}
	l := Resolve(nw, w.Env())
	if l.Method != MethodNautilus {
		t.Fatalf("method = %q (%s)", l.Method, l.Reason)
	}
	if !reflect.DeepEqual(l.Locations, nw.Locations) {
		t.Errorf("Locations = %q, want unchanged", l.Locations)
	}
	text := l.Command + "\n" + strings.Join(l.Warnings, "\n")
	for _, secret := range []string{"hunter2", "abc123"} {
		if strings.Contains(text, secret) {
			t.Errorf("plan text shows %q:\n%s", secret, text)
		}
	}
	if !strings.Contains(l.Command, "sftp://u:") {
		t.Errorf("Command = %q, want the masked location", l.Command)
	}
}
