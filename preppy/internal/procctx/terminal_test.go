// SPDX-License-Identifier: GPL-2.0-or-later

package procctx

import (
	"reflect"
	"testing"
	"testing/fstest"
)

// ptyxis-like tree: 100 (no tty) → 101 agent (no tty) → 102 bash (pts/0,
// cwd /x, foreground 103 vim) and 104 bash (pts/1, idle, cwd /y);
// 103 vim → 105 (child of the foreground job, same tty: not a terminal).
// 300 is an unrelated process on pts/7.
func termFixture() fstest.MapFS {
	return fstest.MapFS{
		"100/stat":              stat("100", "ptyxis", 1, 0, -1, 1),
		"100/task/100/children": file("101 "),
		"100/task/150/children": file(""),
		"101/stat":              stat("101", "ptyxis-agent", 100, 0, -1, 2),
		"101/task/101/children": file("102 104 "),
		"102/stat":              stat("102", "bash", 101, 136<<8|0, 103, 3),
		"102/cwd":               link("/x"),
		"102/task/102/children": file("103 "),
		"103/stat":              stat("103", "vim", 102, 136<<8|0, 103, 4),
		"103/cmdline":           file("vim\x00--token\x00t0k\x00notes.txt\x00"),
		"103/task/103/children": file("105 "),
		"105/stat":              stat("105", "sh", 103, 136<<8|0, 103, 5),
		"104/stat":              stat("104", "bash", 101, 136<<8|1, 104, 6),
		"104/cwd":               link("/y"),
		"104/cmdline":           file("bash\x00"),
		"104/task/104/children": file(""),
		"300/stat":              stat("300", "other", 1, 136<<8|7, 300, 7),
		"300/cwd":               link("/secret"),
	}
}

// AC-217a: the shell's tty, cwd and tpgid. The foreground command line is
// not read (security audit P-02).
func TestTerminals(t *testing.T) {
	got := Terminals(termFixture(), 100, nil)
	want := []Terminal{
		{ShellPID: 102, TTY: "pts/0", Cwd: "/x", TPGID: 103},
		{ShellPID: 104, TTY: "pts/1", Cwd: "/y", TPGID: 104},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Terminals =\n%+v\nwant\n%+v", got, want)
	}
}

// FR-207, FR-217: only the process and its descendants down to each shell
// are read; never an unrelated one, nor the foreground process (P-02).
func TestTerminalsReadOnlyDescendants(t *testing.T) {
	r := &recordingFS{FS: termFixture()}
	Terminals(r, 100, nil)
	if got, want := r.read(), []string{"100", "101", "102", "104"}; !reflect.DeepEqual(got, want) {
		t.Errorf("read pids %q, want %q", got, want)
	}
}

// A non-terminal application has no terminals; a kernel without
// /proc/<pid>/task/<tid>/children gives none either ("absent", no scan).
func TestTerminalsNone(t *testing.T) {
	m := fstest.MapFS{
		"200/stat":              stat("200", "gnome-text-edit", 1, 0, -1, 1),
		"200/task/200/children": file(""),
	}
	if got := Terminals(m, 200, nil); got != nil {
		t.Errorf("Terminals(app) = %+v, want nil", got)
	}
	m = termFixture()
	for k := range m {
		if len(k) > 9 && k[len(k)-9:] == "/children" {
			delete(m, k)
		}
	}
	if got := Terminals(m, 100, nil); got != nil {
		t.Errorf("Terminals(no children files) = %+v, want nil", got)
	}
	if got := Terminals(fstest.MapFS{}, 999, nil); got != nil {
		t.Errorf("Terminals(gone) = %+v", got)
	}
}

// Unreadable shell cwd: the field is "absent".
func TestTerminalsMissingFields(t *testing.T) {
	m := termFixture()
	delete(m, "102/cwd")
	got := Terminals(m, 100, nil)
	if len(got) != 2 || got[0].Cwd != "" || got[0].TTY != "pts/0" {
		t.Errorf("Terminals = %+v", got)
	}
}

// A children cycle (pid reuse race) and a huge tree end the walk.
func TestTerminalsBounded(t *testing.T) {
	m := fstest.MapFS{
		"1/stat":            stat("1", "a", 2, 0, -1, 1),
		"1/task/1/children": file("2 "),
		"2/stat":            stat("2", "b", 1, 0, -1, 1),
		"2/task/2/children": file("1 "),
	}
	if got := Terminals(m, 1, nil); got != nil {
		t.Errorf("cycle: %+v", got)
	}
}
