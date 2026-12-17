// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// AC-601: valid names, refused names and their suggestions.
func TestProfileNames(t *testing.T) {
	for _, ok := range []string{"default", "a", "coding-work", "2026-q4", strings.Repeat("a", 64)} {
		if !ValidProfile(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for bad, suggestion := range map[string]string{
		"Coding Work": "coding-work", "../x": "x", "a--b": "a-b", "-a": "a", "a-": "a", "iş": "is",
		"İŞ Yeri": "is-yeri", "": "", "a\n": "a", "日本": "", "a/b": "a-b", "a.b": "a-b",
		strings.Repeat("a", 65): strings.Repeat("a", 64), strings.Repeat("a", 63) + "-bc": strings.Repeat("a", 63),
	} {
		if ValidProfile(bad) {
			t.Errorf("%q accepted", bad)
		}
		got := SuggestProfile(bad)
		if got != suggestion || got != "" && !ValidProfile(got) {
			t.Errorf("SuggestProfile(%q) = %q, want %q", bad, got, suggestion)
		}
		if p, err := ProfilePath(env(map[string]string{"HOME": "/home/u"}), bad); err == nil {
			t.Errorf("ProfilePath(%q) = %q", bad, p)
		}
	}
	if d := ProfileNameError("Coding Work"); !strings.Contains(d, `"Coding Work"`) || !strings.HasSuffix(d, "try coding-work") {
		t.Errorf("detail %q", d)
	}
}

func TestProfilePath(t *testing.T) {
	e := env(map[string]string{"XDG_STATE_HOME": "/st"})
	for name, want := range map[string]string{
		"default": "/st/preppy/recording.json", "coding-work": "/st/preppy/profiles/coding-work.json",
	} {
		if got, err := ProfilePath(e, name); err != nil || got != want {
			t.Errorf("ProfilePath(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
}

// AC-606, AC-603d, AC-607: order, an unreadable file, files that are not
// listed, the old place as default; forget removes one profile only.
func TestProfiles(t *testing.T) {
	d := t.TempDir()
	e := env(map[string]string{"XDG_STATE_HOME": d + "/st", "XDG_CONFIG_HOME": d + "/cfg"})
	if ps, err := Profiles(e); err != nil || len(ps) != 0 {
		t.Fatalf("no files: %v %v", ps, err)
	}
	dir := d + "/st/preppy/profiles"
	app := "a.desktop"
	data := Encode(Recording{Windows: []Window{{Order: 1, AppID: &app}}}, time.Unix(0, 0))
	at := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	put := func(path string, b []byte, age time.Duration) {
		t.Helper()
		if err := Write(path, b); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(path, at.Add(-age), at.Add(-age))
	}
	put(dir+"/writing.json", data, 3*time.Hour)
	put(dir+"/coding-work.json", data, time.Hour)
	put(dir+"/broken.json", []byte("{"), 2*time.Hour)
	put(dir+"/Not Valid.json", data, 0)
	put(dir+"/default.json", data, 0)
	put(dir+"/notes.txt", data, 0)
	os.Mkdir(dir+"/folder.json", 0o700)
	put(d+"/cfg/preppy/recording.json", data, 9*time.Hour)

	list := func() (names []string) {
		t.Helper()
		ps, err := Profiles(e)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			names = append(names, p.Name)
			if (p.Err != nil) != (p.Name == "broken") || p.Err == nil && p.Windows != 1 {
				t.Errorf("%s: %d windows, %v", p.Name, p.Windows, p.Err)
			}
		}
		return names
	}
	want := []string{"default", "coding-work", "broken", "writing"}
	if got := list(); !reflect.DeepEqual(got, want) {
		t.Errorf("with an old default: %q, want %q", got, want)
	}
	put(d+"/st/preppy/recording.json", data, 5*time.Hour)
	if ps, _ := Profiles(e); ps[0].Path != d+"/st/preppy/recording.json" || !ps[0].Modified.Equal(at.Add(-5*time.Hour)) {
		t.Errorf("default = %+v", ps[0])
	}
	for _, p := range []string{dir, dir + "/writing.json"} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: mode %v, %v", p, fi.Mode(), err)
		}
	}

	if rm, err := ForgetProfile(e, "coding-work"); err != nil || len(rm) != 1 || filepath.Base(rm[0]) != "coding-work.json" {
		t.Errorf("forget coding-work: %q %v", rm, err)
	}
	if rm, err := ForgetProfile(e, "coding-work"); err != nil || rm != nil {
		t.Errorf("forget twice: %q %v", rm, err)
	}
	if rm, err := ForgetProfile(e, "default"); err != nil || len(rm) != 2 {
		t.Errorf("forget default: %q %v", rm, err)
	}
	if got := list(); !reflect.DeepEqual(got, []string{"broken", "writing"}) {
		t.Errorf("after forget: %q", got)
	}
}
