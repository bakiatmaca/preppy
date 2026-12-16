// SPDX-License-Identifier: GPL-2.0-or-later

package shellclient

import (
	"io/fs"
	"strings"
	"testing"
)

type fakeProc map[string]string

func (f fakeProc) Readlink(n string) (string, error) {
	if v, ok := f[n]; ok {
		return v, nil
	}
	return "", fs.ErrNotExist
}

func (f fakeProc) ReadFile(n string) ([]byte, error) {
	v, err := f.Readlink(n)
	return []byte(v), err
}

func shellProc(exe, ns, state string) fakeProc {
	return fakeProc{
		"/proc/7/exe":       exe,
		"/proc/7/ns/mnt":    ns,
		"/proc/self/ns/mnt": "mnt:[1]",
		"/proc/7/stat":      "7 (gnome-shell) " + state + " 1 7 7 0",
	}
}

// Security audit F-03: only gnome-shell in the daemon's mount namespace,
// not stopped, passes.
func TestOwnerVerify(t *testing.T) {
	cases := []struct {
		name string
		p    fakeProc
		want string // "" = pass, else part of the error
	}{
		{"gnome-shell", shellProc(ShellExe, "mnt:[1]", "S"), ""},
		{"after update", shellProc(ShellExe+" (deleted)", "mnt:[1]", "R"), ""},
		{"impostor", shellProc("/usr/bin/python3", "mnt:[1]", "S"), "not /usr/bin/gnome-shell"},
		{"namespace", shellProc(ShellExe, "mnt:[2]", "S"), "mount namespace"},
		{"stopped", shellProc(ShellExe, "mnt:[1]", "T"), "stopped"},
		{"gone", fakeProc{}, "read exe"},
	}
	for _, tc := range cases {
		err := (&ownerCheck{proc: tc.p}).verify(7)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: err = %v; want %q", tc.name, err, tc.want)
		}
	}
}
