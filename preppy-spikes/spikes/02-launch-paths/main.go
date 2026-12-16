// Spike 02: launch paths of GNOME apps, process/systemd side only.
// Throwaway code, standard library only.
//
// Subscribes to the proc connector (as in spike 01) and, for every EXEC of a
// process owned by the given uid, prints at exec time and again at +300ms and
// +2s: parent chain, argv, cgroup and ONLY the allowlisted environment
// variables below (the rest of environ is never printed).
//
// Stops when -d elapses or when the -stop file appears.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	NETLINK_CONNECTOR    = 11
	CN_IDX_PROC          = 1
	CN_VAL_PROC          = 1
	PROC_CN_MCAST_LISTEN = 1
	PROC_CN_MCAST_IGNORE = 2
	nlmsgHdrLen          = 16
	cnMsgLen             = 20

	evFork = 0x1
	evExec = 0x2
	evComm = 0x200
	evExit = 0x80000000
)

var envAllow = []string{
	"GIO_LAUNCHED_DESKTOP_FILE",
	"GIO_LAUNCHED_DESKTOP_FILE_PID",
	"XDG_ACTIVATION_TOKEN",
	"DESKTOP_STARTUP_ID",
}

var (
	le      = binary.LittleEndian
	outMu   sync.Mutex
	myUID   string
	selfID  = os.Getpid()
	tracked sync.Map // tgid -> true (processes whose EXEC was printed)
)

func ts() string { return time.Now().Format("15:04:05.000") }

func out(format string, a ...any) {
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Printf(ts()+" "+format+"\n", a...)
}

// status returns Uid (real) and PPid from /proc/<pid>/status.
func status(pid int) (uid string, ppid int, name string) {
	uid, ppid, name = "?", -1, "?"
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "Name:\t"); ok {
			name = v
		} else if v, ok := strings.CutPrefix(l, "Uid:\t"); ok {
			uid = strings.Fields(v)[0]
		} else if v, ok := strings.CutPrefix(l, "PPid:\t"); ok {
			ppid, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	return
}

func chain(pid int) string {
	var parts []string
	for i := 0; i < 32 && pid > 0; i++ {
		_, pp, name := status(pid)
		parts = append(parts, fmt.Sprintf("%d(%s)", pid, name))
		if pp < 0 {
			parts = append(parts, "?")
			break
		}
		pid = pp
	}
	return strings.Join(parts, " <- ")
}

func cmdline(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return "?"
	}
	args := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
	for i, a := range args {
		args[i] = strconv.Quote(a)
	}
	return "[" + strings.Join(args, " ") + "]"
}

func cgroup(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(b))
}

// envSel reads environ but keeps only the allowlisted variables.
func envSel(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return "environ=? (" + err.Error() + ")"
	}
	found := map[string]string{}
	for _, kv := range bytes.Split(b, []byte{0}) {
		for _, k := range envAllow {
			if v, ok := bytes.CutPrefix(kv, []byte(k+"=")); ok {
				found[k] = string(v)
			}
		}
	}
	var parts []string
	for _, k := range envAllow {
		if v, ok := found[k]; ok {
			parts = append(parts, fmt.Sprintf("%s=%q", k, v))
		} else {
			parts = append(parts, k+"=<unset>")
		}
	}
	return strings.Join(parts, " ")
}

// isOurs: skip anything started from an SSH session (the listener and the
// operator's own commands), so only processes of the graphical session remain.
func isOurs(pid int) bool {
	for i := 0; i < 32 && pid > 1; i++ {
		_, pp, name := status(pid)
		if pid == selfID || name == "sshd-session" {
			return true
		}
		pid = pp
	}
	return false
}

func describe(tag string, pid int) {
	uid, _, _ := status(pid)
	if uid == "?" {
		out("%s pid=%d gone", tag, pid)
		return
	}
	out("%s pid=%d\n    chain:  %s\n    argv:   %s\n    cgroup: %s\n    env:    %s",
		tag, pid, chain(pid), cmdline(pid), cgroup(pid), envSel(pid))
}

func onExec(pid int) {
	uid, ppid, _ := status(pid)
	if uid != myUID {
		return
	}
	if isOurs(ppid) {
		return
	}
	tracked.Store(pid, true)
	describe("EXEC", pid)
	go func() {
		time.Sleep(300 * time.Millisecond)
		describe("  +300ms", pid)
		time.Sleep(1700 * time.Millisecond)
		describe("  +2s", pid)
	}()
}

func buildMsg(op uint32) []byte {
	total := nlmsgHdrLen + cnMsgLen + 4
	b := make([]byte, total)
	le.PutUint32(b[0:], uint32(total))
	le.PutUint16(b[4:], syscall.NLMSG_DONE)
	le.PutUint32(b[8:], op)
	le.PutUint32(b[12:], uint32(os.Getpid()))
	c := b[nlmsgHdrLen:]
	le.PutUint32(c[0:], CN_IDX_PROC)
	le.PutUint32(c[4:], CN_VAL_PROC)
	le.PutUint16(c[16:], 4)
	le.PutUint32(c[20:], op)
	return b
}

func main() {
	dur := flag.Duration("d", 10*time.Minute, "max listen duration")
	stop := flag.String("stop", "", "stop when this file exists (it is removed)")
	flag.Parse()
	myUID = strconv.Itoa(os.Getuid())

	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, NETLINK_CONNECTOR)
	if err != nil {
		out("STEP socket err=%v", err)
		os.Exit(1)
	}
	defer syscall.Close(fd)
	if err := syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: CN_IDX_PROC}); err != nil {
		out("STEP bind err=%v", err)
		os.Exit(2)
	}
	send := func(op uint32) error {
		return syscall.Sendto(fd, buildMsg(op), 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK})
	}
	if err := send(PROC_CN_MCAST_LISTEN); err != nil {
		out("STEP listen err=%v", err)
		os.Exit(3)
	}
	tv := syscall.Timeval{Usec: 250000}
	_ = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv)
	out("START pid=%d uid=%s max=%s stop=%q", selfID, myUID, *dur, *stop)

	deadline := time.Now().Add(*dur)
	buf := make([]byte, 65536)
	reason := "deadline"
	for time.Now().Before(deadline) {
		if *stop != "" {
			if _, err := os.Stat(*stop); err == nil {
				os.Remove(*stop)
				reason = "stop file"
				break
			}
		}
		n, _, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil {
			if err != syscall.EAGAIN && err != syscall.EINTR {
				out("RECV err=%v", err)
			}
			continue
		}
		parse(buf[:n])
	}
	_ = send(PROC_CN_MCAST_IGNORE)
	time.Sleep(2100 * time.Millisecond) // let pending +2s reads finish
	out("STOP reason=%s", reason)
}

func parse(b []byte) {
	for len(b) >= nlmsgHdrLen {
		l := int(le.Uint32(b[0:]))
		if l < nlmsgHdrLen || l > len(b) {
			return
		}
		msg := b[:l]
		b = b[(l+3)&^3:]
		if len(msg) < nlmsgHdrLen+cnMsgLen+16 {
			continue
		}
		d := msg[nlmsgHdrLen+cnMsgLen:]
		what := le.Uint32(d[0:])
		u := d[16:]
		u32 := func(i int) int {
			if len(u) >= i*4+4 {
				return int(le.Uint32(u[i*4:]))
			}
			return 0
		}
		switch what {
		case evFork:
			ppid, pid, tgid := u32(1), u32(2), u32(3)
			if pid != tgid { // thread
				continue
			}
			if uid, _, _ := status(pid); uid == myUID && !isOurs(ppid) {
				_, _, pname := status(ppid)
				out("FORK pid=%d parent=%d(%s)", pid, ppid, pname)
			}
		case evExec:
			pid, tgid := u32(0), u32(1)
			if pid == tgid {
				onExec(pid)
			}
		case evComm:
			pid, tgid := u32(0), u32(1)
			if pid == tgid && len(u) >= 24 {
				if uid, pp, _ := status(pid); uid == myUID && !isOurs(pp) {
					out("COMM pid=%d comm=%q", pid, string(bytes.TrimRight(u[8:24], "\x00")))
				}
			}
		case evExit:
			pid, tgid := u32(0), u32(1)
			if pid == tgid {
				if _, ok := tracked.Load(pid); ok {
					out("EXIT pid=%d code=%d", pid, u32(2))
				}
			}
		}
	}
}
