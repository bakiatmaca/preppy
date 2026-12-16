// SPDX-License-Identifier: GPL-2.0-or-later

package daemon

import (
	"reflect"
	"testing"
)

func TestGnomeDesktopEnv(t *testing.T) {
	for _, tc := range []struct{ in, want []string }{
		{nil, []string{"XDG_CURRENT_DESKTOP=GNOME"}},
		{[]string{"A=1"}, []string{"A=1", "XDG_CURRENT_DESKTOP=GNOME"}},
		{[]string{"A=1", "XDG_CURRENT_DESKTOP=", "B=2"}, []string{"A=1", "B=2", "XDG_CURRENT_DESKTOP=GNOME"}},
		{[]string{"XDG_CURRENT_DESKTOP=GNOME-Classic:GNOME", "B=2"}, []string{"XDG_CURRENT_DESKTOP=GNOME-Classic:GNOME", "B=2"}},
	} {
		if got := gnomeDesktopEnv(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("gnomeDesktopEnv(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseGSettingsBool(t *testing.T) {
	for in, want := range map[string]bool{"true\n": true, "false\n": false, " true ": true} {
		if got, err := parseGSettingsBool(in); err != nil || got != want {
			t.Errorf("%q: %t, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "@b true", "1", "No such key"} {
		if _, err := parseGSettingsBool(in); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
}
