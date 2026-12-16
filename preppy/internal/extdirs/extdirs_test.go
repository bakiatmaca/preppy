// SPDX-License-Identifier: GPL-2.0-or-later

package extdirs

import (
	"testing"
	"testing/fstest"
)

const uuid = "preppy@bakiatmaca.github.io"

func copyAt(dir string) string { return dir + "/gnome-shell/extensions/" + uuid + "/metadata.json" }

func TestFind(t *testing.T) {
	file := &fstest.MapFile{Data: []byte("{}")}
	userDef := copyAt("home/u/.local/share")
	usrShare := copyAt("usr/share")
	tests := []struct {
		name  string
		files []string
		env   map[string]string
		want  Shadow
		found bool
	}{
		{"both, defaults", []string{userDef, usrShare}, map[string]string{"HOME": "/home/u"},
			Shadow{"/home/u/.local/share/gnome-shell/extensions/" + uuid, "/usr/share/gnome-shell/extensions/" + uuid}, true},
		{"only user", []string{userDef}, map[string]string{"HOME": "/home/u"}, Shadow{}, false},
		{"only system", []string{usrShare}, map[string]string{"HOME": "/home/u"}, Shadow{}, false},
		{"neither", nil, map[string]string{"HOME": "/home/u"}, Shadow{}, false},
		{"user dir without metadata.json", []string{"home/u/.local/share/gnome-shell/extensions/" + uuid + "/extension.js", usrShare},
			map[string]string{"HOME": "/home/u"}, Shadow{}, false},
		{"XDG_DATA_HOME", []string{copyAt("x/data"), usrShare}, map[string]string{"HOME": "/home/u", "XDG_DATA_HOME": "/x/data"},
			Shadow{"/x/data/gnome-shell/extensions/" + uuid, "/usr/share/gnome-shell/extensions/" + uuid}, true},
		{"XDG_DATA_HOME set: default dir is not the user dir", []string{userDef, usrShare},
			map[string]string{"HOME": "/home/u", "XDG_DATA_HOME": "/x/data"}, Shadow{}, false},
		{"relative XDG_DATA_HOME falls back to HOME", []string{userDef, usrShare},
			map[string]string{"HOME": "/home/u", "XDG_DATA_HOME": "rel"},
			Shadow{"/home/u/.local/share/gnome-shell/extensions/" + uuid, "/usr/share/gnome-shell/extensions/" + uuid}, true},
		{"no HOME", []string{userDef, usrShare}, map[string]string{}, Shadow{}, false},
		{"XDG_DATA_DIRS first match", []string{userDef, copyAt("opt/a"), usrShare},
			map[string]string{"HOME": "/home/u", "XDG_DATA_DIRS": "rel:/opt/a:/usr/share"},
			Shadow{"/home/u/.local/share/gnome-shell/extensions/" + uuid, "/opt/a/gnome-shell/extensions/" + uuid}, true},
		{"XDG_DATA_DIRS without the system copy", []string{userDef, usrShare},
			map[string]string{"HOME": "/home/u", "XDG_DATA_DIRS": "/opt/a"}, Shadow{}, false},
		{"empty XDG_DATA_DIRS uses /usr/local/share", []string{userDef, copyAt("usr/local/share")},
			map[string]string{"HOME": "/home/u", "XDG_DATA_DIRS": ""},
			Shadow{"/home/u/.local/share/gnome-shell/extensions/" + uuid, "/usr/local/share/gnome-shell/extensions/" + uuid}, true},
		{"system dir equals user dir", []string{userDef},
			map[string]string{"HOME": "/home/u", "XDG_DATA_DIRS": "/home/u/.local/share"}, Shadow{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := fstest.MapFS{}
			for _, f := range tt.files {
				fsys[f] = file
			}
			got, found := Find(fsys, func(k string) string { return tt.env[k] }, uuid)
			if got != tt.want || found != tt.found {
				t.Errorf("Find = %+v, %v; want %+v, %v", got, found, tt.want, tt.found)
			}
		})
	}
}

// FR-409: a system copy on disk, whether or not GNOME Shell loaded it.
func TestSystem(t *testing.T) {
	file := &fstest.MapFile{Data: []byte("{}")}
	tests := []struct {
		name  string
		files []string
		dirs  string
		want  string
		found bool
	}{
		{"default /usr/share", []string{copyAt("usr/share")}, "", "/usr/share/gnome-shell/extensions/" + uuid, true},
		{"default /usr/local/share first", []string{copyAt("usr/local/share"), copyAt("usr/share")}, "",
			"/usr/local/share/gnome-shell/extensions/" + uuid, true},
		{"only a user copy", []string{copyAt("home/u/.local/share")}, "", "", false},
		{"no metadata.json", []string{"usr/share/gnome-shell/extensions/" + uuid + "/extension.js"}, "", "", false},
		{"XDG_DATA_DIRS, relative entry dropped", []string{copyAt("opt/a")}, "opt/a:/opt/a",
			"/opt/a/gnome-shell/extensions/" + uuid, true},
		{"XDG_DATA_DIRS without the copy", []string{copyAt("usr/share")}, "/opt/a", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := fstest.MapFS{}
			for _, f := range tt.files {
				fsys[f] = file
			}
			env := map[string]string{"HOME": "/home/u", "XDG_DATA_DIRS": tt.dirs}
			got, found := System(fsys, func(k string) string { return env[k] }, uuid)
			if got != tt.want || found != tt.found {
				t.Errorf("System = %q, %v; want %q, %v", got, found, tt.want, tt.found)
			}
		})
	}
}
