// SPDX-License-Identifier: GPL-2.0-or-later

// Package procctx reads the process context of a recorded window from /proc
// (specs/record FR-207, FR-210, FR-211). The file system is passed in as an
// fs.FS rooted at /proc (procctx.OS() in the daemon, fstest.MapFS in
// tests), so it reads only what it is given and nothing else.
//
// "Absent" values: "" for strings, nil for slices and maps, 0 for StartTime, -1
// for TPGID. An unreadable field gets its "absent" value and never stops the
// recording (FR-207).
package procctx

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"

	"github.com/bakiatmaca/preppy/preppy/internal/redact"
)

// maxParents bounds the parent chain (a pid reuse race could otherwise make
// it arbitrarily long).
const maxParents = 128

// Process is the context of one process.
type Process struct {
	PID uint32
	// StartTime is /proc/<pid>/stat field 22: with PID the process identity.
	StartTime uint64
	Comm      string
	Exe       string
	// Argv is masked (FR-209) and has serial devices mapped (FR-211).
	Argv []string
	// SerialUnmapped lists serial devices in Argv without a by-id path.
	SerialUnmapped []string
	Cwd            string
	// CgroupUnit is the systemd unit of the cgroup v2 path (an AppID hint,
	// not an identity; design.md §B).
	CgroupUnit string
	// TTY is the controlling terminal, e.g. "pts/0".
	TTY   string
	TPGID int32
	// Parents is the parent chain, nearest first.
	Parents []Ancestor
	// Env holds only the FR-210 allowlist.
	Env map[string]string
	// Container is the name of the container the process runs in, from
	// its root/run/.containerenv (specs/toolbox-apps FR-701); "" if none.
	Container string
	// Terminals are the shells below the process (FR-217); Read does not
	// fill it: the daemon sets it from Terminals.
	Terminals []Terminal
}

// Ancestor is one entry of the parent chain.
type Ancestor struct {
	PID  uint32
	Comm string
}

// procStat is what is used from /proc/<pid>/stat.
type procStat struct {
	comm      string
	ppid      uint32
	ttyNr     int
	tpgid     int32
	starttime uint64
}

// Read returns the context of pid. It reads /proc/<pid>/{stat,exe,cwd,
// cmdline,cgroup,environ,root/run/.containerenv} and the stat file of each
// parent; nothing else (FR-207, toolbox-apps FR-701). byID maps serial device paths to by-id paths (see ByID).
func Read(proc fs.FS, pid uint32, byID map[string]string) Process {
	p := Process{PID: pid, TPGID: -1}
	dir := strconv.FormatUint(uint64(pid), 10)

	st, ok := readStat(proc, dir)
	if ok {
		p.Comm = st.comm
		p.StartTime = st.starttime
		p.TTY = ttyName(st.ttyNr)
		p.TPGID = st.tpgid
		p.Parents = parents(proc, pid, st.ppid)
	}
	if s, err := fs.ReadLink(proc, dir+"/exe"); err == nil {
		p.Exe = s
	}
	if s, err := fs.ReadLink(proc, dir+"/cwd"); err == nil {
		p.Cwd = s
	}
	if b, err := fs.ReadFile(proc, dir+"/cmdline"); err == nil && len(b) > 0 {
		p.Argv, p.SerialUnmapped = redact.Serial(redact.Argv(splitNUL(b)), byID)
	}
	if b, err := fs.ReadFile(proc, dir+"/cgroup"); err == nil {
		p.CgroupUnit = cgroupUnit(b)
	}
	if b, err := fs.ReadFile(proc, dir+"/environ"); err == nil {
		p.Env = filterEnv(b)
	}
	p.Container = Container(proc, pid)
	// If the process ended and the pid was reused while the files were
	// read, they may belong to two processes: keep nothing (security audit
	// P-06).
	if ok {
		if again, ok2 := readStat(proc, dir); !ok2 || again.starttime != st.starttime {
			return Process{PID: pid, TPGID: -1}
		}
	}
	return p
}

// containerEnv is the file podman puts in the root of every container; seen
// through /proc/<pid>/root it tells whether pid runs in one.
const containerEnv = "root/run/.containerenv"

// Container returns the name of the container pid runs in: the name= line
// of /proc/<pid>/root/run/.containerenv, with its quotes removed
// (toolbox-apps FR-701). "" if pid runs in no container, the file cannot be
// read or has no name. Only that file is read.
//
// The file lies in a root file system the process may control (its own
// mount namespace), so it is read with care (security audit V-07): only a
// regular file, at most maxContainerEnv bytes, and with OS (the real /proc)
// without leaving the process root and without waiting on a FIFO.
func Container(proc fs.FS, pid uint32) string {
	var b []byte
	var err error
	if r, ok := proc.(containerEnvReader); ok {
		b, err = r.readContainerEnv(pid)
	} else {
		b, err = readContainerEnvFS(proc, strconv.FormatUint(uint64(pid), 10)+"/"+containerEnv)
	}
	if err != nil {
		return ""
	}
	return containerName(b)
}

// maxContainerEnv bounds the read of .containerenv: podman writes a few
// hundred bytes.
const maxContainerEnv = 64 << 10

// containerEnvReader is implemented by OS: it reads .containerenv of pid in
// a way an fs.FS cannot.
type containerEnvReader interface {
	readContainerEnv(pid uint32) ([]byte, error)
}

// OS returns /proc of the running system as an fs.FS for Read, ParentPIDs
// and Container. Use it instead of os.DirFS("/proc") in the daemon: with it
// Container reads .containerenv safely (V-07).
func OS() fs.FS { return osProc{os.DirFS("/proc")} }

type osProc struct{ fs.FS }

// readContainerEnv opens run/.containerenv inside /proc/<pid>/root with
// os.Root, so neither ".." nor a symbolic link (absolute ones included)
// leads out of the process root. O_NONBLOCK: a FIFO must not block the
// open; O_NOFOLLOW: the file itself must not be a link.
func (osProc) readContainerEnv(pid uint32) ([]byte, error) {
	return readContainerEnvIn("/proc/" + strconv.FormatUint(uint64(pid), 10) + "/root")
}

// readContainerEnvIn reads run/.containerenv below the directory dir, which
// it treats as the root (see readContainerEnv).
func readContainerEnvIn(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.OpenFile("run/.containerenv", os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readRegular(f)
}

// readContainerEnvFS is the fs.FS fallback (tests): a regular file only, and
// a bounded read.
func readContainerEnvFS(proc fs.FS, name string) ([]byte, error) {
	f, err := proc.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readRegular(f)
}

// readRegular reads f if it is a regular file of at most maxContainerEnv
// bytes.
func readRegular(f fs.File) ([]byte, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxContainerEnv+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxContainerEnv {
		return nil, errors.New("file too large")
	}
	return b, nil
}

// containerName parses the name= line of a .containerenv file. A value in
// double quotes is unquoted (strconv.Unquote, as podman writes it with %q);
// an unquoted value is taken as it is. A name with a control character or
// "/" is no container name: "".
func containerName(b []byte) string {
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || k != "name" {
			continue
		}
		if strings.HasPrefix(v, `"`) {
			u, err := strconv.Unquote(v)
			if err != nil {
				return ""
			}
			v = u
		}
		if v == "" || strings.ContainsAny(v, "/") || strings.ContainsFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			return ""
		}
		return v
	}
	return ""
}

// ParentPIDs returns the parent processes of pid, nearest first; nil if pid
// cannot be read. It reads only the stat files of pid and its parents
// (specs/profiles FR-609).
func ParentPIDs(proc fs.FS, pid uint32) []uint32 {
	st, ok := readStat(proc, strconv.FormatUint(uint64(pid), 10))
	if !ok {
		return nil
	}
	var out []uint32
	for _, a := range parents(proc, pid, st.ppid) {
		out = append(out, a.PID)
	}
	return out
}

// parents follows ppid until 0, a cycle, an unreadable stat or maxParents.
func parents(proc fs.FS, pid, ppid uint32) []Ancestor {
	var out []Ancestor
	seen := map[uint32]bool{pid: true}
	for ppid != 0 && !seen[ppid] && len(out) < maxParents {
		seen[ppid] = true
		st, ok := readStat(proc, strconv.FormatUint(uint64(ppid), 10))
		if !ok {
			break
		}
		out = append(out, Ancestor{PID: ppid, Comm: st.comm})
		ppid = st.ppid
	}
	return out
}

// readStat parses /proc/<dir>/stat. comm may contain spaces and parentheses,
// so the fields are counted from the last ")".
func readStat(proc fs.FS, dir string) (procStat, bool) {
	b, err := fs.ReadFile(proc, dir+"/stat")
	if err != nil {
		return procStat{}, false
	}
	open := bytes.IndexByte(b, '(')
	end := bytes.LastIndexByte(b, ')')
	if open < 0 || end < open {
		return procStat{}, false
	}
	f := strings.Fields(string(b[end+1:]))
	// f[0] is field 3 (state); field n is f[n-3].
	if len(f) < 20 {
		return procStat{}, false
	}
	ppid, err1 := strconv.ParseUint(f[1], 10, 32)
	tty, err2 := strconv.Atoi(f[4])
	tpgid, err3 := strconv.ParseInt(f[5], 10, 32)
	start, err4 := strconv.ParseUint(f[19], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return procStat{}, false
	}
	return procStat{
		comm:      string(b[open+1 : end]),
		ppid:      uint32(ppid),
		ttyNr:     tty,
		tpgid:     int32(tpgid),
		starttime: start,
	}, true
}

// ttyName decodes a stat tty_nr: pts/N (majors 136–143), ttyN and ttySN
// (major 4), otherwise char/MAJOR:MINOR; "" for no terminal.
func ttyName(nr int) string {
	if nr == 0 {
		return ""
	}
	major := (nr >> 8) & 0xfff
	minor := (nr & 0xff) | ((nr >> 12) & 0xfff00)
	switch {
	case major >= 136 && major <= 143:
		return "pts/" + strconv.Itoa((major-136)*256+minor)
	case major == 4 && minor < 64:
		return "tty" + strconv.Itoa(minor)
	case major == 4:
		return "ttyS" + strconv.Itoa(minor-64)
	}
	return "char/" + strconv.Itoa(major) + ":" + strconv.Itoa(minor)
}

// cgroupUnit returns the last .scope or .service element of the cgroup v2
// ("0::") path, or "".
func cgroupUnit(b []byte) string {
	for _, line := range strings.Split(string(b), "\n") {
		p, ok := strings.CutPrefix(line, "0::")
		if !ok {
			continue
		}
		elems := strings.Split(p, "/")
		for i := len(elems) - 1; i >= 0; i-- {
			if strings.HasSuffix(elems[i], ".scope") || strings.HasSuffix(elems[i], ".service") {
				return elems[i]
			}
		}
	}
	return ""
}

// envAllowlist is the FR-210 table; envPrefixes are allowed name prefixes
// (with at least one more character).
var (
	envAllowlist = map[string]bool{
		"LANG": true, "XDG_CURRENT_DESKTOP": true, "GDK_BACKEND": true,
		"QT_QPA_PLATFORM": true, "MOZ_ENABLE_WAYLAND": true, "GTK_THEME": true,
	}
	envPrefixes = []string{"LC_"}
)

func envAllowed(name string) bool {
	if envAllowlist[name] {
		return true
	}
	for _, p := range envPrefixes {
		if strings.HasPrefix(name, p) && len(name) > len(p) {
			return true
		}
	}
	return false
}

// filterEnv keeps the allowlisted variables of a NUL-separated environ; nil
// if none is left.
func filterEnv(b []byte) map[string]string {
	var out map[string]string
	for _, kv := range splitNUL(b) {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !envAllowed(k) {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[k] = v
	}
	return out
}

func splitNUL(b []byte) []string {
	s := strings.TrimSuffix(string(b), "\x00")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\x00")
}

// ByID maps serial device paths to their /dev/serial/by-id/ links (FR-211).
// dev is an fs.FS rooted at /dev. A missing by-id directory (no serial
// devices) gives an empty map.
func ByID(dev fs.FS) map[string]string {
	const dir = "serial/by-id"
	out := map[string]string{}
	entries, err := fs.ReadDir(dev, dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		target, err := fs.ReadLink(dev, dir+"/"+e.Name())
		if err != nil {
			continue
		}
		if !path.IsAbs(target) {
			target = path.Join("/dev", dir, target)
		}
		out[target] = "/dev/" + dir + "/" + e.Name()
	}
	return out
}
