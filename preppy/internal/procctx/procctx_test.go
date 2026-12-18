// SPDX-License-Identifier: GPL-2.0-or-later

package procctx

import (
	"io/fs"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

// recordingFS wraps an fs.FS and records the pids whose entries were read
// (AC-207a).
type recordingFS struct {
	fs.FS
	mu   sync.Mutex
	pids map[string]bool
}

func (r *recordingFS) note(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pids == nil {
		r.pids = map[string]bool{}
	}
	pid, _, _ := strings.Cut(name, "/")
	r.pids[pid] = true
}

func (r *recordingFS) Open(name string) (fs.File, error) {
	r.note(name)
	return r.FS.Open(name)
}

func (r *recordingFS) ReadLink(name string) (string, error) {
	r.note(name)
	return fs.ReadLink(r.FS, name)
}

func (r *recordingFS) Lstat(name string) (fs.FileInfo, error) {
	r.note(name)
	return fs.Lstat(r.FS, name)
}

func (r *recordingFS) read() []string {
	var out []string
	for p := range r.pids {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func link(target string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(target), Mode: fs.ModeSymlink}
}

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

// stat builds a /proc/<pid>/stat line: fields 3.. after "(comm)".
// tty_nr is field 7, tpgid field 8, starttime field 22.
func stat(pid, comm string, ppid, ttyNr, tpgid int, starttime uint64) *fstest.MapFile {
	f := []string{"S", itoa(ppid), "0", "0", itoa(ttyNr), itoa(tpgid)}
	for len(f) < 19 {
		f = append(f, "0")
	}
	f = append(f, utoa(starttime))
	return file(pid + " (" + comm + ") " + strings.Join(f, " ") + " 0 0\n")
}

func itoa(i int) string {
	if i < 0 {
		return "-" + utoa(uint64(-i))
	}
	return utoa(uint64(i))
}

func utoa(u uint64) string {
	if u == 0 {
		return "0"
	}
	var b []byte
	for u > 0 {
		b = append([]byte{byte('0' + u%10)}, b...)
		u /= 10
	}
	return string(b)
}

// procFixture: pid 100 (gnome-text-editor) ← 50 (systemd) ← 1; unrelated 200.
func procFixture() fstest.MapFS {
	return fstest.MapFS{
		"100/stat":    stat("100", "gnome-text-edit", 50, 136<<8|3, 100, 4242),
		"100/exe":     link("/usr/bin/gnome-text-editor"),
		"100/cwd":     link("/home/u/notes"),
		"100/cmdline": file("gnome-text-editor\x00--token\x00abc\x00/dev/ttyUSB0\x00"),
		"100/cgroup":  file("0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-gnome-org.gnome.TextEditor-100.scope\n"),
		"100/environ": file("PATH=/usr/bin\x00SECRET_KEY=x\x00WAYLAND_DISPLAY=wayland-0\x00LANG=tr_TR.UTF-8\x00LC_TIME=C\x00"),
		"50/stat":     stat("50", "systemd", 1, 0, -1, 10),
		"1/stat":      stat("1", "systemd", 0, 0, -1, 1),
		"200/stat":    stat("200", "other", 1, 0, -1, 7),
		"200/cmdline": file("other\x00--password\x00hunter2\x00"),
	}
}

var byID = map[string]string{"/dev/ttyUSB0": "/dev/serial/by-id/usb-X-port0"}

func TestReadAll(t *testing.T) {
	p := Read(procFixture(), 100, byID)
	want := Process{
		PID:        100,
		StartTime:  4242,
		Comm:       "gnome-text-edit",
		Exe:        "/usr/bin/gnome-text-editor",
		Argv:       []string{"gnome-text-editor", "--token", "***", "/dev/serial/by-id/usb-X-port0"},
		Cwd:        "/home/u/notes",
		CgroupUnit: "app-gnome-org.gnome.TextEditor-100.scope",
		TTY:        "pts/3",
		TPGID:      100,
		Parents:    []Ancestor{{PID: 50, Comm: "systemd"}, {PID: 1, Comm: "systemd"}},
		Env:        map[string]string{"LANG": "tr_TR.UTF-8", "LC_TIME": "C"},
	}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("Read =\n%+v\nwant\n%+v", p, want)
	}
}

// AC-207a: only the pid and its parent chain are read.
func TestReadOnlyChain(t *testing.T) {
	r := &recordingFS{FS: procFixture()}
	Read(r, 100, nil)
	if got, want := r.read(), []string{"1", "100", "50"}; !reflect.DeepEqual(got, want) {
		t.Errorf("read pids %q, want %q", got, want)
	}
}

// AC-207b: an unreadable field gets its "absent" value, the others are filled.
func TestReadMissingFields(t *testing.T) {
	m := procFixture()
	delete(m, "100/cwd")
	delete(m, "100/environ")
	p := Read(m, 100, nil)
	if p.Cwd != "" || p.Env != nil {
		t.Errorf("Cwd = %q, Env = %v; want \"absent\" values", p.Cwd, p.Env)
	}
	if p.Exe == "" || p.Argv == nil || p.CgroupUnit == "" || p.TTY == "" || p.StartTime == 0 {
		t.Errorf("other fields not filled: %+v", p)
	}
	if want := []string{"/dev/ttyUSB0"}; !reflect.DeepEqual(p.SerialUnmapped, want) {
		t.Errorf("SerialUnmapped = %q, want %q", p.SerialUnmapped, want)
	}
}

// A vanished process: every field "absent", no panic.
func TestReadGone(t *testing.T) {
	p := Read(fstest.MapFS{}, 999, nil)
	want := Process{PID: 999, TPGID: -1}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("Read(gone) = %+v, want %+v", p, want)
	}
}

// AC-210: only allowlisted variables are kept.
func TestEnvAllowlist(t *testing.T) {
	got := filterEnv([]byte("PATH=/usr/bin\x00SECRET_KEY=x\x00WAYLAND_DISPLAY=w\x00LANG=C\x00LC_TIME=C\x00LC_=x\x00XDG_CURRENT_DESKTOP=GNOME\x00GDK_BACKEND=wayland\x00QT_QPA_PLATFORM=wayland\x00MOZ_ENABLE_WAYLAND=1\x00GTK_THEME=Adwaita\x00DISPLAY=:0\x00noequals\x00"))
	want := map[string]string{
		"LANG": "C", "LC_TIME": "C", "XDG_CURRENT_DESKTOP": "GNOME", "GDK_BACKEND": "wayland",
		"QT_QPA_PLATFORM": "wayland", "MOZ_ENABLE_WAYLAND": "1", "GTK_THEME": "Adwaita",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("filterEnv = %v, want %v", got, want)
	}
}

func TestTTYName(t *testing.T) {
	for nr, want := range map[int]string{
		0: "", 136<<8 | 0: "pts/0", 137<<8 | 5: "pts/261", 4<<8 | 1: "tty1", 4<<8 | 64: "ttyS0",
		188<<8 | 0: "char/188:0",
	} {
		if got := ttyName(nr); got != want {
			t.Errorf("ttyName(%d) = %q, want %q", nr, got, want)
		}
	}
}

// A comm with spaces and parentheses does not break stat parsing.
func TestStatOddComm(t *testing.T) {
	m := fstest.MapFS{"7/stat": stat("7", "a) (b c", 0, 0, -1, 99)}
	p := Read(m, 7, nil)
	if p.Comm != "a) (b c" || p.StartTime != 99 {
		t.Errorf("Comm = %q, StartTime = %d", p.Comm, p.StartTime)
	}
}

// A parent cycle (pid reuse race) ends the chain instead of looping.
func TestParentCycle(t *testing.T) {
	m := fstest.MapFS{
		"10/stat": stat("10", "a", 11, 0, -1, 1),
		"11/stat": stat("11", "b", 10, 0, -1, 1),
	}
	p := Read(m, 10, nil)
	if want := []Ancestor{{PID: 11, Comm: "b"}}; !reflect.DeepEqual(p.Parents, want) {
		t.Errorf("Parents = %+v, want %+v", p.Parents, want)
	}
}

func TestCgroupUnit(t *testing.T) {
	for in, want := range map[string]string{
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.Nautilus@0.service\n": "dbus-:1.2-org.gnome.Nautilus@0.service",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/ptyxis-spawn-x.scope/sub\n":               "ptyxis-spawn-x.scope",
		"12:pids:/old\n0::/\n": "",
		"":                     "",
	} {
		if got := cgroupUnit([]byte(in)); got != want {
			t.Errorf("cgroupUnit(%q) = %q, want %q", in, got, want)
		}
	}
}

// ByID resolves /dev/serial/by-id links; a missing directory is no error.
func TestByID(t *testing.T) {
	dev := fstest.MapFS{
		"serial/by-id/usb-FTDI_X-if00-port0": link("../../ttyUSB0"),
		"serial/by-id/usb-Arduino-if00":      link("../../ttyACM1"),
	}
	want := map[string]string{
		"/dev/ttyUSB0": "/dev/serial/by-id/usb-FTDI_X-if00-port0",
		"/dev/ttyACM1": "/dev/serial/by-id/usb-Arduino-if00",
	}
	if got := ByID(dev); !reflect.DeepEqual(got, want) {
		t.Errorf("ByID = %v, want %v", got, want)
	}
	if got := ByID(fstest.MapFS{}); len(got) != 0 {
		t.Errorf("ByID(empty) = %v", got)
	}
}

// reuseFS returns a second stat with another start time for pid 100: the
// process ended and its pid was reused during Read.
type reuseFS struct {
	fstest.MapFS
	n int
}

func (r *reuseFS) Open(name string) (fs.File, error) {
	if name == "100/stat" {
		r.n++
		if r.n > 1 {
			return fstest.MapFS{name: stat("100", "other", 1, 0, -1, 9999)}.Open(name)
		}
	}
	return r.MapFS.Open(name)
}

func (r *reuseFS) ReadFile(name string) ([]byte, error) { return fs.ReadFile(fsOnly{r}, name) }

// fsOnly hides every method but Open, so fs.ReadFile goes through Open.
type fsOnly struct{ fs.FS }

// Security audit P-06: a pid reused during Read keeps nothing.
func TestReadPidReused(t *testing.T) {
	proc := &reuseFS{MapFS: fstest.MapFS{
		"100/stat":    stat("100", "editor", 1, 0, -1, 4242),
		"100/cmdline": {Data: []byte("editor\x00/home/u/secret.txt\x00")},
		"100/cwd":     link("/home/u"),
	}}
	p := Read(proc, 100, nil)
	if p.Argv != nil || p.Cwd != "" || p.StartTime != 0 {
		t.Errorf("Read = %+v; want empty", p)
	}
}

// specs/profiles FR-609: the parent pids, nearest first, reading nothing else.
func TestParentPIDs(t *testing.T) {
	r := &recordingFS{FS: fstest.MapFS{
		"30/stat": stat("30", "pprestore", 20, 0, -1, 1),
		"20/stat": stat("20", "bash", 10, 0, -1, 1),
		"10/stat": stat("10", "ptyxis", 1, 0, -1, 1),
		"1/stat":  stat("1", "systemd", 0, 0, -1, 1),
		"99/stat": stat("99", "other", 1, 0, -1, 1),
	}}
	if got, want := ParentPIDs(r, 30), []uint32{20, 10, 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("ParentPIDs = %v, want %v", got, want)
	}
	if got := strings.Join(r.read(), " "); got != "1 10 20 30" {
		t.Errorf("pids read: %s", got)
	}
	if got := ParentPIDs(r, 77); got != nil {
		t.Errorf("unknown pid: %v", got)
	}
}

// toolbox-apps FR-701: the container name comes from the name= line.
func TestContainer(t *testing.T) {
	cases := []struct {
		name, env, want string
	}{
		{"quoted", "engine=\"podman-6.2.1\"\nname=\"dev-vscode\"\nid=\"c4db\"\n", "dev-vscode"},
		{"unquoted", "name=dev-vscode\n", "dev-vscode"},
		{"no name", "engine=\"podman-6.2.1\"\nrootless=1\n", ""},
		{"empty name", "name=\"\"\n", ""},
		{"bad quotes", "name=\"dev\n", ""},
		{"slash", "name=\"../x\"\n", ""},
		{"control char", "name=\"a\\tb\"\n", ""},
	}
	for _, c := range cases {
		m := fstest.MapFS{"100/root/run/.containerenv": file(c.env)}
		if got := Container(m, 100); got != c.want {
			t.Errorf("%s: Container = %q, want %q", c.name, got, c.want)
		}
	}
	if got := Container(fstest.MapFS{}, 100); got != "" {
		t.Errorf("no file: Container = %q, want \"\"", got)
	}
}

// Read fills Container; a reused pid keeps nothing (P-06).
func TestReadContainer(t *testing.T) {
	m := procFixture()
	m["100/root/run/.containerenv"] = file("name=\"dev-vscode\"\n")
	if p := Read(m, 100, nil); p.Container != "dev-vscode" {
		t.Errorf("Container = %q, want dev-vscode", p.Container)
	}
	r := &recordingFS{FS: m}
	Read(r, 100, nil)
	if got, want := r.read(), []string{"1", "100", "50"}; !reflect.DeepEqual(got, want) {
		t.Errorf("read pids %q, want %q", got, want)
	}
}
