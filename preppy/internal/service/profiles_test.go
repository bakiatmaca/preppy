// SPDX-License-Identifier: GPL-2.0-or-later

package service

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

// specs/gui FR-804, AC-804 (unit): ListProfiles keeps the order of
// record.Profiles, gives the mtime in unix seconds, and an unreadable
// profile carries its error and 0 windows.
func TestListProfiles(t *testing.T) {
	at := time.Unix(1797600000, 0)
	m := methods{profiles: func() ([]record.Profile, error) {
		return []record.Profile{
			{Name: "default", Modified: at, Windows: 3},
			{Name: "work", Modified: at.Add(-time.Hour), Windows: 2},
			{Name: "bad", Modified: at.Add(-2 * time.Hour), Windows: 7, Err: errors.New("unexpected end of JSON input")},
		}, nil
	}}
	got, err := m.ListProfiles(":1.5")
	want := []ProfileEntry{
		{"default", 1797600000, 3, ""},
		{"work", 1797596400, 2, ""},
		{"bad", 1797592800, 0, "unexpected end of JSON input"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ListProfiles = %+v, %v; want %+v", got, err, want)
	}

	m.profiles = func() ([]record.Profile, error) { return nil, nil }
	if got, err := m.ListProfiles(":1.5"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("no profiles = %#v, %v; want an empty, non-nil array", got, err)
	}

	m.profiles = func() ([]record.Profile, error) { return nil, errors.New("permission denied") }
	if got, err := m.ListProfiles(":1.5"); err == nil || err.Name != "org.freedesktop.DBus.Error.Failed" || got == nil {
		t.Errorf("unreadable directory = %#v, %v; want Failed", got, err)
	}
}

// specs/gui FR-804, protocol §3.3: a denied caller gets no profiles and the
// directory is not read.
func TestListProfilesDenied(t *testing.T) {
	read := false
	m := methods{caller: &callerCheck{fakePeer{uid: 1001}, 1000, statFn(nil)},
		profiles: func() ([]record.Profile, error) { read = true; return nil, nil }}
	if got, err := m.ListProfiles(":1.9"); err == nil || len(got) != 0 || read {
		t.Errorf("ListProfiles = %v, %v; read %v", got, err, read)
	}
}
