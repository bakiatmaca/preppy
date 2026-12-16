// SPDX-License-Identifier: GPL-2.0-or-later

package redact

import (
	"reflect"
	"strings"
	"testing"
)

// AC-209: the three forms of a secret are masked, the rest is kept.
func TestArgvAC209(t *testing.T) {
	in := []string{"app", "--password=s3cr3t", "--API-Key", "k3y", "https://u:p4ss@host/x", "--verbose"}
	want := []string{"app", "--password=***", "--API-Key", "***", "https://u:***@host/x", "--verbose"}
	got := Argv(in)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Argv(%q) = %q, want %q", in, got, want)
	}
	joined := strings.Join(got, " ")
	for _, secret := range []string{"s3cr3t", "k3y", "p4ss"} {
		if strings.Contains(joined, secret) {
			t.Errorf("output %q still contains %q", joined, secret)
		}
	}
}

// Every name of the FR-209 table, in any case, with both value forms.
func TestArgvNames(t *testing.T) {
	for _, name := range []string{"password", "passwd", "pass", "token", "secret", "apikey", "api-key", "auth"} {
		for _, opt := range []string{"--" + name, "-" + name, "--" + strings.ToUpper(name), "--db-" + name} {
			got := Argv([]string{opt + "=v", opt, "v"})
			want := []string{opt + "=***", opt, "***"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Argv(%q=v, %q, v) = %q, want %q", opt, opt, got, want)
			}
		}
	}
}

// A sensitive option followed by another option or by nothing masks nothing
// that is not its value.
func TestArgvNoValue(t *testing.T) {
	cases := map[string]struct{ in, want []string }{
		"next is option": {[]string{"--token", "--verbose"}, []string{"--token", "--verbose"}},
		"last":           {[]string{"app", "--token"}, []string{"app", "--token"}},
		"empty value":    {[]string{"--token="}, []string{"--token=***"}},
	}
	for name, c := range cases {
		if got := Argv(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Argv(%q) = %q, want %q", name, c.in, got, c.want)
		}
	}
}

// Ordinary arguments and positional words that only contain a name are kept.
func TestArgvKept(t *testing.T) {
	in := []string{"gnome-text-editor", "/home/u/password.txt", "token", "https://host/x", "mailto:a@b", "--", "-"}
	if got := Argv(in); !reflect.DeepEqual(got, in) {
		t.Errorf("Argv(%q) = %q, want unchanged", in, got)
	}
}

// URL credentials are masked anywhere in an argument, also inside an option
// value, and the user name is kept.
func TestArgvURL(t *testing.T) {
	cases := map[string]string{
		"ssh://root:hunter2@10.0.0.1:22": "ssh://root:***@10.0.0.1:22",
		"--url=ftp://a:b:c@h/p":          "--url=ftp://a:***@h/p",
		"proxy=http://u:pw@p:3128 other": "proxy=http://u:***@p:3128 other",
		"https://user@host/x":            "https://user@host/x",
		"x://u:p@h y://v:q@k":            "x://u:***@h y://v:***@k",
	}
	for in, want := range cases {
		if got := Argv([]string{in}); got[0] != want {
			t.Errorf("Argv(%q) = %q, want %q", in, got[0], want)
		}
	}
}

// The input slice is not changed.
func TestArgvDoesNotModifyInput(t *testing.T) {
	in := []string{"--token", "abc"}
	Argv(in)
	if in[1] != "abc" {
		t.Errorf("input changed: %q", in)
	}
	if Argv(nil) != nil {
		t.Errorf("Argv(nil) != nil")
	}
}

// AC-211a/b: serial device paths become their /dev/serial/by-id/ path; one
// without a by-id entry is kept and reported.
func TestSerial(t *testing.T) {
	byID := map[string]string{"/dev/ttyUSB0": "/dev/serial/by-id/usb-FTDI_X-if00-port0"}
	got, unmapped := Serial([]string{"minicom", "-D", "/dev/ttyUSB0", "--port=/dev/ttyACM1", "/dev/ttyS0x"}, byID)
	want := []string{"minicom", "-D", "/dev/serial/by-id/usb-FTDI_X-if00-port0", "--port=/dev/ttyACM1", "/dev/ttyS0x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Serial argv = %q, want %q", got, want)
	}
	if !reflect.DeepEqual(unmapped, []string{"/dev/ttyACM1"}) {
		t.Errorf("unmapped = %q, want [/dev/ttyACM1]", unmapped)
	}
}

func TestSerialNoDevices(t *testing.T) {
	in := []string{"app", "/dev/null", "/dev/tty", "/dev/pts/0"}
	got, unmapped := Serial(in, nil)
	if !reflect.DeepEqual(got, in) || unmapped != nil {
		t.Errorf("Serial(%q) = %q, %q; want unchanged, nil", in, got, unmapped)
	}
}

func TestIsSerialDevice(t *testing.T) {
	for p, want := range map[string]bool{
		"/dev/ttyUSB0": true, "/dev/ttyACM12": true,
		"/dev/ttyUSB": false, "/dev/ttyS0": false, "/dev/tty1": false, "/dev/ttyUSB0x": false, "x/dev/ttyUSB0": false,
	} {
		if got := IsSerialDevice(p); got != want {
			t.Errorf("IsSerialDevice(%q) = %v, want %v", p, got, want)
		}
	}
}

// Security audit P-01: the forms FR-209 now also covers.
func TestArgvAuditForms(t *testing.T) {
	cases := []struct{ in, want []string }{
		{[]string{"mysql", "-uroot", "-pHunter2"}, []string{"mysql", "-uroot", "-p***"}},
		{[]string{"/usr/bin/sshpass", "-p", "Hunter2", "ssh", "h"}, []string{"/usr/bin/sshpass", "-p", "***", "ssh", "h"}},
		{[]string{"curl", "-H", "Authorization: Bearer eyJabc"}, []string{"curl", "-H", "Authorization: ***"}},
		{[]string{"curl", "--header=cookie: session=abc"}, []string{"curl", "--header=cookie: ***"}},
		{[]string{"curl", "-u", "user:pass"}, []string{"curl", "-u", "user:***"}},
		{[]string{"curl", "--user=user:pass"}, []string{"curl", "--user=user:***"}},
		{[]string{"curl", "-u", "user"}, []string{"curl", "-u", "user"}},
		{[]string{"env", "AWS_SECRET_ACCESS_KEY=abc", "PGPASSWORD=x", "LANG=C", "cmd"}, []string{"env", "AWS_SECRET_ACCESS_KEY=***", "PGPASSWORD=***", "LANG=C", "cmd"}},
		{[]string{"x", "https://host/p?a=1&access_token=abc&b=2"}, []string{"x", "https://host/p?a=1&access_token=***&b=2"}},
		{[]string{"git", "https://ghp_abcdefghijklmnop1234@github.com/r"}, []string{"git", "https://***@github.com/r"}},
		{[]string{"git", "ssh://git@github.com/r"}, []string{"git", "ssh://git@github.com/r"}},
		{[]string{"x", "https://u:p@ss@host/x"}, []string{"x", "https://u:***@host/x"}},
		{[]string{"x", "--password", "-x9!"}, []string{"x", "--password", "***"}},
		{[]string{"x", "--key", "k", "--keyboard", "us"}, []string{"x", "--key", "***", "--keyboard", "us"}},
		{[]string{"sort", "-p"}, []string{"sort", "-p"}},
	}
	for _, c := range cases {
		if got := Argv(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Argv(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
