// Spike 01: unprivileged subscription to the proc connector
// (NETLINK_CONNECTOR, CN_IDX_PROC). Throwaway code, standard library only.
//
// Steps: socket -> bind(groups=CN_IDX_PROC) -> sendto(PROC_CN_MCAST_LISTEN)
// -> print events for -d duration -> sendto(PROC_CN_MCAST_IGNORE) -> exit.
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
)

const (
	NETLINK_CONNECTOR = 11
	CN_IDX_PROC       = 1
	CN_VAL_PROC       = 1

	PROC_CN_MCAST_LISTEN = 1
	PROC_CN_MCAST_IGNORE = 2

	nlmsgHdrLen = 16
	cnMsgLen    = 20
)

var eventNames = map[uint32]string{
	0x00000000: "NONE(ack)",
	0x00000001: "FORK",
	0x00000002: "EXEC",
	0x00000004: "UID",
	0x00000040: "GID",
	0x00000080: "SID",
	0x00000100: "PTRACE",
	0x00000200: "COMM",
	0x20000000: "NONZERO_EXIT",
	0x40000000: "COREDUMP",
	0x80000000: "EXIT",
}

var le = binary.LittleEndian

func errnoStr(err error) string {
	if err == nil {
		return "errno=0"
	}
	var en syscall.Errno
	if errors.As(err, &en) {
		return fmt.Sprintf("errno=%d (%s: %v)", int(en), errnoName(en), en)
	}
	return "err=" + err.Error()
}

func errnoName(e syscall.Errno) string {
	switch e {
	case syscall.EPERM:
		return "EPERM"
	case syscall.EACCES:
		return "EACCES"
	case syscall.EINVAL:
		return "EINVAL"
	case syscall.ENOBUFS:
		return "ENOBUFS"
	case syscall.EAGAIN:
		return "EAGAIN"
	case syscall.ECONNREFUSED:
		return "ECONNREFUSED"
	case syscall.EPROTONOSUPPORT:
		return "EPROTONOSUPPORT"
	}
	return "E?"
}

// procInfo reads uid and comm of a pid at receive time (best effort, racy).
func procInfo(pid uint32) (uid, comm string) {
	uid, comm = "?", "?"
	f, err := os.Open(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		if v, ok := strings.CutPrefix(l, "Name:\t"); ok {
			comm = v
		}
		if v, ok := strings.CutPrefix(l, "Uid:\t"); ok {
			uid = strings.Fields(v)[0] // real uid
		}
	}
	return
}

func selfStatus() string {
	b, _ := os.ReadFile("/proc/self/status")
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		for _, p := range []string{"Uid:", "Gid:", "CapEff:", "CapPrm:", "NoNewPrivs:"} {
			if strings.HasPrefix(l, p) {
				out = append(out, strings.Join(strings.Fields(l), " "))
			}
		}
	}
	return strings.Join(out, " | ")
}

func buildMsg(seq uint32, op uint32) []byte {
	total := nlmsgHdrLen + cnMsgLen + 4
	b := make([]byte, total)
	// nlmsghdr
	le.PutUint32(b[0:], uint32(total))
	le.PutUint16(b[4:], syscall.NLMSG_DONE) // type
	le.PutUint16(b[6:], 0)                  // flags
	le.PutUint32(b[8:], seq)
	le.PutUint32(b[12:], uint32(os.Getpid()))
	// cn_msg
	c := b[nlmsgHdrLen:]
	le.PutUint32(c[0:], CN_IDX_PROC)
	le.PutUint32(c[4:], CN_VAL_PROC)
	le.PutUint32(c[8:], seq) // seq
	le.PutUint32(c[12:], 0)  // ack
	le.PutUint16(c[16:], 4)  // len
	le.PutUint16(c[18:], 0)  // flags
	le.PutUint32(c[20:], op) // enum proc_cn_mcast_op
	return b
}

func ts() string { return time.Now().Format("15:04:05.000000") }

func main() {
	dur := flag.Duration("d", 30*time.Second, "listen duration, then exit")
	skipListen := flag.Bool("no-listen", false, "bind only, do not send PROC_CN_MCAST_LISTEN")
	flag.Parse()

	fmt.Printf("%s INFO pid=%d %s\n", ts(), os.Getpid(), selfStatus())

	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, NETLINK_CONNECTOR)
	fmt.Printf("%s STEP socket(AF_NETLINK, SOCK_DGRAM, NETLINK_CONNECTOR) ret=%d %s\n", ts(), fd, errnoStr(err))
	if err != nil {
		os.Exit(1)
	}
	defer syscall.Close(fd)

	sa := &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: CN_IDX_PROC, Pid: 0}
	err = syscall.Bind(fd, sa)
	ret := 0
	if err != nil {
		ret = -1
	}
	fmt.Printf("%s STEP bind(nl_groups=0x%x) ret=%d %s\n", ts(), CN_IDX_PROC, ret, errnoStr(err))
	if err != nil {
		os.Exit(2)
	}
	if lsa, e := syscall.Getsockname(fd); e == nil {
		if n, ok := lsa.(*syscall.SockaddrNetlink); ok {
			fmt.Printf("%s INFO getsockname nl_pid=%d nl_groups=0x%x\n", ts(), n.Pid, n.Groups)
		}
	}

	send := func(op uint32, name string) {
		err := syscall.Sendto(fd, buildMsg(uint32(op), op), 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK})
		ret := 0
		if err != nil {
			ret = -1
		}
		fmt.Printf("%s STEP sendto(%s, op=%d) ret=%d %s\n", ts(), name, op, ret, errnoStr(err))
	}
	if !*skipListen {
		send(PROC_CN_MCAST_LISTEN, "PROC_CN_MCAST_LISTEN")
	}

	tv := syscall.Timeval{Sec: 0, Usec: 250000}
	_ = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv)

	deadline := time.Now().Add(*dur)
	buf := make([]byte, 65536)
	counts := map[string]int{}
	uids := map[string]int{}
	for time.Now().Before(deadline) {
		n, _, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil {
			if err == syscall.EAGAIN || err == syscall.EINTR {
				continue
			}
			fmt.Printf("%s RECV ret=-1 %s\n", ts(), errnoStr(err))
			continue // ENOBUFS = overrun; keep going
		}
		parse(buf[:n], counts, uids)
	}
	if !*skipListen {
		send(PROC_CN_MCAST_IGNORE, "PROC_CN_MCAST_IGNORE")
	}
	fmt.Printf("%s SUMMARY events_by_type=%v events_by_uid(at_recv)=%v\n", ts(), counts, uids)
	fmt.Printf("%s EXIT after %s\n", ts(), *dur)
}

func parse(b []byte, counts, uids map[string]int) {
	for len(b) >= nlmsgHdrLen {
		l := int(le.Uint32(b[0:]))
		typ := le.Uint16(b[4:])
		if l < nlmsgHdrLen || l > len(b) {
			fmt.Printf("%s RAW bad nlmsg len=%d\n", ts(), l)
			return
		}
		msg := b[:l]
		b = b[(l+3)&^3:]
		if typ == syscall.NLMSG_ERROR {
			fmt.Printf("%s NLMSG_ERROR error=%d\n", ts(), int32(le.Uint32(msg[16:])))
			continue
		}
		if len(msg) < nlmsgHdrLen+cnMsgLen {
			fmt.Printf("%s RAW short nlmsg type=%d len=%d\n", ts(), typ, l)
			continue
		}
		c := msg[nlmsgHdrLen:]
		idx, val := le.Uint32(c[0:]), le.Uint32(c[4:])
		dlen := int(le.Uint16(c[16:]))
		d := c[cnMsgLen:]
		if dlen > len(d) {
			dlen = len(d)
		}
		d = d[:dlen]
		if idx != CN_IDX_PROC || val != CN_VAL_PROC || len(d) < 16 {
			fmt.Printf("%s RAW cn idx=%d val=%d len=%d\n", ts(), idx, val, dlen)
			continue
		}
		what := le.Uint32(d[0:])
		cpu := le.Uint32(d[4:])
		kts := le.Uint64(d[8:]) // ktime_get_ns(), CLOCK_MONOTONIC
		u := d[16:]
		name := eventNames[what]
		if name == "" {
			name = fmt.Sprintf("0x%x", what)
		}
		counts[name]++
		head := fmt.Sprintf("%s EVENT %-6s cpu=%d ktime_ns=%d", ts(), name, cpu, kts)
		u32 := func(i int) uint32 {
			if len(u) >= i*4+4 {
				return le.Uint32(u[i*4:])
			}
			return 0
		}
		var pid, tgid uint32
		var extra string
		switch what {
		case 0:
			fmt.Printf("%s ack.err=%d\n", head, u32(0))
			continue
		case 1:
			pid, tgid = u32(2), u32(3)
			extra = fmt.Sprintf("parent_pid=%d parent_tgid=%d", u32(0), u32(1))
		case 2, 0x80:
			pid, tgid = u32(0), u32(1)
		case 4, 0x40:
			pid, tgid = u32(0), u32(1)
			extra = fmt.Sprintf("r=%d e=%d", u32(2), u32(3))
		case 0x100:
			pid, tgid = u32(0), u32(1)
			extra = fmt.Sprintf("tracer_pid=%d tracer_tgid=%d", u32(2), u32(3))
		case 0x200:
			pid, tgid = u32(0), u32(1)
			if len(u) >= 24 {
				extra = fmt.Sprintf("comm=%q", string(bytes.TrimRight(u[8:24], "\x00")))
			}
		case 0x40000000:
			pid, tgid = u32(0), u32(1)
			extra = fmt.Sprintf("parent_pid=%d parent_tgid=%d", u32(2), u32(3))
		case 0x80000000, 0x20000000:
			pid, tgid = u32(0), u32(1)
			extra = fmt.Sprintf("exit_code=%d exit_signal=%d parent_pid=%d parent_tgid=%d", u32(2), u32(3), u32(4), u32(5))
		default:
			extra = fmt.Sprintf("raw=%x", u)
		}
		uid, comm := procInfo(tgid)
		uids[uid]++
		fmt.Printf("%s pid=%d tgid=%d %s | at_recv: uid=%s comm=%s\n", head, pid, tgid, extra, uid, comm)
	}
}
