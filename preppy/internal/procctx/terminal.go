// SPDX-License-Identifier: GPL-2.0-or-later

package procctx

import (
	"io/fs"
	"slices"
	"strconv"
	"strings"
)

// maxDescendants bounds the walk below a window's process.
const maxDescendants = 1024

// Terminal is a shell running under a window's process (specs/record
// FR-217): the first descendant that has a controlling terminal. "Absent"
// values as in Process.
type Terminal struct {
	ShellPID uint32
	TTY      string
	// Cwd is the shell's working directory.
	Cwd   string
	TPGID int32
}

// Terminals returns the shells below pid, ordered by pid. It walks down
// /proc/<pid>/task/<tid>/children only, so it reads pid and its descendants
// down to each shell; never an unrelated process (FR-207, FR-217). The
// command line of the terminal's foreground process is not read (security
// audit P-02). Without children files (kernel without
// CONFIG_PROC_CHILDREN) it returns nil.
func Terminals(proc fs.FS, pid uint32, byID map[string]string) []Terminal {
	var out []Terminal
	seen := map[uint32]bool{pid: true}
	queue := children(proc, pid)
	for len(queue) > 0 && len(seen) <= maxDescendants {
		c := queue[0]
		queue = queue[1:]
		if seen[c] {
			continue
		}
		seen[c] = true
		dir := strconv.FormatUint(uint64(c), 10)
		st, ok := readStat(proc, dir)
		if !ok {
			continue
		}
		if st.ttyNr == 0 {
			queue = append(queue, children(proc, c)...)
			continue
		}
		t := Terminal{ShellPID: c, TTY: ttyName(st.ttyNr), TPGID: st.tpgid}
		if s, err := fs.ReadLink(proc, dir+"/cwd"); err == nil {
			t.Cwd = s
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Terminal) int { return int(int64(a.ShellPID) - int64(b.ShellPID)) })
	return out
}

// children returns the child pids of pid from all its threads' children
// files; nil if none can be read.
func children(proc fs.FS, pid uint32) []uint32 {
	dir := strconv.FormatUint(uint64(pid), 10) + "/task"
	tasks, err := fs.ReadDir(proc, dir)
	if err != nil {
		return nil
	}
	var out []uint32
	for _, t := range tasks {
		b, err := fs.ReadFile(proc, dir+"/"+t.Name()+"/children")
		if err != nil {
			continue
		}
		for _, f := range strings.Fields(string(b)) {
			if c, err := strconv.ParseUint(f, 10, 32); err == nil {
				out = append(out, uint32(c))
			}
		}
	}
	return out
}
