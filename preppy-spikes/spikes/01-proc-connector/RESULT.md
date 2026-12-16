# Spike 1 · Proc connector (CN_IDX_PROC) subscription as an unprivileged user

Related: `docs/whiteboard.md` → B · Recording ("Event source: proc connector → fallback: /proc polling"), K8, Risks ("Proc connector permission"), "To verify on the VM" → Spike 1.
Date: 2026-12-11 (VM clock, local time zone; all times below are VM time)

## Question

1. Can an unprivileged user subscribe to `NETLINK_CONNECTOR` / `CN_IDX_PROC`? If not, at which step and with which errno does it fail?
2. Which events come in? Only from the user's own processes, or from the whole system?
3. Is the permission check in the kernel source consistent with the observed result?

## Result (summary)

| | |
|---|---|
| **Subscription** | **Succeeded.** The steps `socket` → `bind(nl_groups=0x1)` → `sendto(PROC_CN_MCAST_LISTEN)` all returned `ret=0 errno=0`. The kernel acknowledgement came as `PROC_EVENT_NONE` with `ack.err=0`. The process had no privileges (`CapEff=0`, `CapPrm=0`, uid/euid 1000). |
| **Event scope** | **The whole system.** Events came from processes of uid 0 (`systemd`, `sshd`, `gdm-session-worker`, `unix_chkpwd`, `dnf5daemon-server`, `systemd-hostnamed`), uid 114 (`polkitd`, `pkla-check-auth`) and uid 1000. The kernel does not filter by uid. |
| **Event types received** | FORK, EXEC, EXIT, COMM, SID, UID, GID and NONE (ack). PTRACE and COREDUMP were not triggered in the trial and were not observed. |
| **GNOME applications** | Four launches were caught. Text Editor (pid 5164) and Nautilus (5368): `systemd --user` (2459) FORKed, then EXEC. Calculator (5252) and Firefox (5543): `gnome-shell` (2604) FORKed, then `gio-launch-desktop` → the application EXEC. |
| **Consistency with the kernel source** | **Consistent.** `cn_bind()` explicitly allows joining the CN_IDX_PROC group without `CAP_NET_ADMIN`. `cn_proc_mcast_ctl()` does no privilege check, only an init user/pid namespace check. |

## Environment

```
$ ssh preppy-vm 'uname -r; getenforce; id; cat /etc/os-release | head -5; uname -m'
7.3.8-300.fc45.x86_64
Enforcing
uid=1000(preppy-onw) gid=1000(preppy-onw) groups=1000(preppy-onw),10(wheel) context=unconfined_u:unconfined_r:unconfined_t:s0-s0:c0.c1023
NAME="Fedora Linux"
VERSION="45 (Workstation Edition)"
RELEASE_TYPE=stable
ID=fedora
VERSION_ID=45
x86_64

$ ssh preppy-vm 'grep -E "^Cap(Eff|Prm|Inh|Amb)" /proc/self/status; uname -a; loginctl list-sessions --no-legend'
CapInh:	0000000000000000
CapPrm:	0000000000000000
CapEff:	0000000000000000
CapAmb:	0000000000000000
Linux localhost-live 7.3.8-300.fc45.x86_64 #1 SMP PREEMPT_DYNAMIC Sun Dec  6 18:01:07 UTC 2026 x86_64 GNU/Linux
10 1000 preppy-onw -     4863 user    -    no -
 4 1000 preppy-onw seat0 2443 user    tty2 no -
 5 1000 preppy-onw -     2459 manager -    no -
```

Notes on the environment:
- **The kernel version differs from the whiteboard:** the VM runs **7.3.8-300.fc45**, the whiteboard says "kernel 7.2". The source reference is given for the requested v7.2. The three relevant files are the same in v7.3 (see below).
- The user is in the `wheel` group, but sudo was not used in the spike. The program ran without privileges or privilege escalation (`CapEff=0`, `NoNewPrivs: 0`, no setuid).
- SELinux `Enforcing`, user domain `unconfined_t`. Whether the result would be the same in a confined SELinux domain (e.g. a custom policy that might later be written for the daemon) was **not verified**.
- Before the spike there was no other socket listening on CN_IDX_PROC in the system. In `/proc/net/netlink`, only the kernel socket (Pid 0, Groups 0) was visible for protocol 11. So the events received are the result of this program's own subscription, not a stream opened by another listener.

## Program

The `main.go` file uses only the Go standard library (`syscall`). Build: `CGO_ENABLED=0 go build -o procconn .` (go1.26.11, in the microVM).

Steps:
1. `socket(AF_NETLINK, SOCK_DGRAM|SOCK_CLOEXEC, NETLINK_CONNECTOR)`
2. `bind(nl_groups = CN_IDX_PROC = 0x1)`
3. `sendto(nlmsghdr + cn_msg{idx=1,val=1,len=4} + PROC_CN_MCAST_LISTEN)`: the old 4-byte form, `event_type` = ALL
4. For the `-d` duration, writes the events line by line with `recvfrom`: type, cpu, `ktime_ns` (the kernel's `ktime_get_ns()` timestamp), pid, tgid and type-specific fields.
5. When the time is up, sends `PROC_CN_MCAST_IGNORE`, writes the summary and exits.

Every step is printed with `ret=` and `errno=`. The `at_recv: uid=… comm=…` information at the end of each event line is read from `/proc/<tgid>/status` at the moment the event is received. This is only **auxiliary and racy** information; the event itself has no uid. Examples: if the process has exited, `?` is written. If it is read right after exec, comm may not be updated yet (for example `comm=9`).

Copying to the VM and verification:

```
$ ssh preppy-vm 'mkdir -p ~/spikes/01-proc-connector' && scp -q procconn preppy-vm:spikes/01-proc-connector/procconn
$ ssh preppy-vm 'sha256sum ~/spikes/01-proc-connector/procconn'; sha256sum procconn
c679647c83e3ad754310bb2c0251ae88e3a1076d8ea723e696d7bf5b2cfca195  /home/preppy-onw/spikes/01-proc-connector/procconn
c679647c83e3ad754310bb2c0251ae88e3a1076d8ea723e696d7bf5b2cfca195  procconn
```

## Run 1 · The SSH session's own processes (12 s)

Command:

```
ssh preppy-vm 'cd ~/spikes/01-proc-connector; echo "### SSH shell pid=$$"; (timeout 25 ./procconn -d 12s; echo "procconn exit=$?") & sleep 2; echo "--- trigger: /bin/true, ls, sh -c sleep"; /bin/true; ls >/dev/null; sh -c "sleep 0.2"; echo "--- trigger: hostnamectl (D-Bus -> system service)"; hostnamectl >/dev/null 2>&1; wait; echo "--- after wait:"; pgrep -a procconn || echo "no procconn left"'
```

The complete raw output is in the file `raw/run1-ssh.txt` (64 lines). The excerpt below is **shortened**: the steps, the children of the SSH shell (pid 5012), examples from other uids and the summary.

```
### SSH shell pid=5012
18:46:29.041094 INFO pid=5044 Uid: 1000 1000 1000 1000 | Gid: 1000 1000 1000 1000 | CapPrm: 0000000000000000 | CapEff: 0000000000000000 | NoNewPrivs: 0
18:46:29.041425 STEP socket(AF_NETLINK, SOCK_DGRAM, NETLINK_CONNECTOR) ret=4 errno=0
18:46:29.041434 STEP bind(nl_groups=0x1) ret=0 errno=0
18:46:29.041437 INFO getsockname nl_pid=5044 nl_groups=0x1
18:46:29.041447 STEP sendto(PROC_CN_MCAST_LISTEN, op=1) ret=0 errno=0
18:46:29.041464 EVENT NONE(ack) cpu=0 ktime_ns=535940798389 ack.err=0
--- trigger: /bin/true, ls, sh -c sleep
18:46:31.041342 EVENT FORK   cpu=6 ktime_ns=537940660643 pid=5049 tgid=5049 parent_pid=5012 parent_tgid=5012 | at_recv: uid=1000 comm=bash
18:46:31.042049 EVENT EXEC   cpu=3 ktime_ns=537941361994 pid=5049 tgid=5049  | at_recv: uid=1000 comm=true
18:46:31.043000 EVENT EXIT   cpu=3 ktime_ns=537942301494 pid=5049 tgid=5049 exit_code=0 exit_signal=17 parent_pid=5012 parent_tgid=5012 | at_recv: uid=? comm=?
18:46:31.043332 EVENT FORK   cpu=6 ktime_ns=537942633682 pid=5050 tgid=5050 parent_pid=5012 parent_tgid=5012 | at_recv: uid=1000 comm=bash
18:46:31.044130 EVENT EXEC   cpu=4 ktime_ns=537943433650 pid=5050 tgid=5050  | at_recv: uid=1000 comm=ls
18:46:31.046238 EVENT FORK   cpu=6 ktime_ns=537945523733 pid=5051 tgid=5051 parent_pid=5012 parent_tgid=5012 | at_recv: uid=1000 comm=bash
18:46:31.046898 EVENT EXEC   cpu=2 ktime_ns=537946213488 pid=5051 tgid=5051  | at_recv: uid=1000 comm=sh
18:46:31.048864 EVENT EXEC   cpu=2 ktime_ns=537948205919 pid=5051 tgid=5051  | at_recv: uid=1000 comm=sleep
18:46:31.249816 EVENT EXIT   cpu=2 ktime_ns=538149061109 pid=5051 tgid=5051 exit_code=0 exit_signal=17 parent_pid=5012 parent_tgid=5012 | at_recv: uid=? comm=?
--- trigger: hostnamectl (D-Bus -> system service)
18:46:31.251215 EVENT EXEC   cpu=4 ktime_ns=538150511824 pid=5052 tgid=5052  | at_recv: uid=1000 comm=hostnamectl
18:46:31.263411 EVENT FORK   cpu=3 ktime_ns=538162714694 pid=5054 tgid=5054 parent_pid=1 parent_tgid=1 | at_recv: uid=0 comm=systemd
18:46:31.270090 EVENT COMM   cpu=7 ktime_ns=538169383684 pid=5054 tgid=5054 comm="(systemd-hostn)" | at_recv: uid=0 comm=(systemd-hostn)
18:46:31.270198 EVENT SID    cpu=7 ktime_ns=538169454193 pid=5054 tgid=5054  | at_recv: uid=0 comm=(systemd-hostn)
18:46:31.301466 EVENT EXEC   cpu=7 ktime_ns=538200781499 pid=5054 tgid=5054  | at_recv: uid=0 comm=systemd-hostnam
18:46:31.308481 EVENT FORK   cpu=5 ktime_ns=538207827800 pid=5058 tgid=5058 parent_pid=5057 parent_tgid=736 | at_recv: uid=114 comm=polkitd
18:46:31.309067 EVENT EXEC   cpu=6 ktime_ns=538208402884 pid=5058 tgid=5058  | at_recv: uid=114 comm=pkla-check-auth
18:46:31.255880 EVENT FORK   cpu=1 ktime_ns=538155191138 pid=5053 tgid=3871 parent_pid=1 parent_tgid=1 | at_recv: uid=0 comm=dnf5daemon-serv
...
18:46:41.090849 STEP sendto(PROC_CN_MCAST_IGNORE, op=2) ret=0 errno=0
18:46:41.090883 SUMMARY events_by_type=map[COMM:7 EXEC:9 EXIT:17 FORK:15 NONE(ack):1 SID:1] events_by_uid(at_recv)=map[0:17 1000:11 114:14 ?:7]
18:46:41.091013 EXIT after 12s
procconn exit=0
--- after wait:
no procconn left
```

Note: the program writes the lines in the order they are received. Since the lines are grouped in the excerpt above, the order is broken in places. The real order is in `raw/run1-ssh.txt`.

Observation: for each command triggered, the FORK, EXEC and EXIT events came in the expected order. The `hostnamectl` command started the system service `systemd-hostnamed`. The FORK/EXEC events of pid 1 (uid 0) and the events of the children of `polkitd` (uid 114) also came. This shows that the event scope is not limited to the user.

> Side effect on the VM: `hostnamectl` is a read-only query, but it temporarily started `systemd-hostnamed` through D-Bus. The service exits by itself when idle. No persistent setting changed.

## Run 2 · GNOME application (300 s)

Command (run locally in the background; the remote process is limited with `timeout 330` and `-d 300s`):

```
ssh preppy-vm 'cd ~/spikes/01-proc-connector; echo "### start $(date +%T)"; echo "--- connector sockets before:"; awk "NR==1 || \$2==11" /proc/net/netlink; (timeout 330 ./procconn -d 300s; echo "procconn exit=$?") & sleep 1; echo "--- connector sockets during:"; awk "NR==1 || \$2==11" /proc/net/netlink; wait; echo "--- after wait $(date +%T):"; pgrep -a procconn || echo "no procconn left"'
```

While the listener was running, the user opened GNOME applications on the VM console. The user reported opening Text Editor and Calculator. The Nautilus and Firefox launches were also seen in the event stream.

The complete raw output is in the file `raw/run2-gnome.txt` (3855 lines). The excerpts below are **shortened**.

Subscription and initial state:

```
### start 18:47:16
--- connector sockets before:
sk               Eth Pid        Groups   Rmem     Wmem     Dump  Locks    Drops    Inode
00000000d1a17a8f 11  0          00000000 0        0        0     2        0        49
18:47:16.945558 INFO pid=5111 Uid: 1000 1000 1000 1000 | Gid: 1000 1000 1000 1000 | CapPrm: 0000000000000000 | CapEff: 0000000000000000 | NoNewPrivs: 0
18:47:16.945958 STEP socket(AF_NETLINK, SOCK_DGRAM, NETLINK_CONNECTOR) ret=4 errno=0
18:47:16.945968 STEP bind(nl_groups=0x1) ret=0 errno=0
18:47:16.945976 INFO getsockname nl_pid=5111 nl_groups=0x1
18:47:16.945986 STEP sendto(PROC_CN_MCAST_LISTEN, op=1) ret=0 errno=0
18:47:16.946022 EVENT NONE(ack) cpu=0 ktime_ns=583845337381 ack.err=0
```

Text Editor launch. The thread FORKs and the `llvmpipe-*`, `pool-*` and `[pango]` COMM lines were removed:

```
18:50:34.486011 EVENT FORK   cpu=5 ktime_ns=781385275346 pid=5162 tgid=2604 parent_pid=2459 parent_tgid=2459 | at_recv: uid=1000 comm=gnome-shell
18:50:34.497905 EVENT FORK   cpu=4 ktime_ns=781397196669 pid=5164 tgid=5164 parent_pid=2459 parent_tgid=2459 | at_recv: uid=1000 comm=systemd
18:50:34.498682 EVENT EXEC   cpu=2 ktime_ns=781397714839 pid=5164 tgid=5164  | at_recv: uid=1000 comm=9
18:50:34.500868 EVENT COMM   cpu=2 ktime_ns=781400185293 pid=5164 tgid=5164 comm="(gnome-text-ed)" | at_recv: uid=1000 comm=(gnome-text-ed)
18:50:34.500951 EVENT SID    cpu=2 ktime_ns=781400224506 pid=5164 tgid=5164  | at_recv: uid=1000 comm=(gnome-text-ed)
18:50:34.517610 EVENT EXEC   cpu=2 ktime_ns=781416931097 pid=5164 tgid=5164  | at_recv: uid=1000 comm=gnome-text-edit
18:50:34.545951 EVENT FORK   cpu=3 ktime_ns=781445262377 pid=5166 tgid=5164 parent_pid=2459 parent_tgid=2459 | at_recv: uid=1000 comm=gnome-text-edit
18:50:34.546076 EVENT COMM   cpu=4 ktime_ns=781445341985 pid=5167 tgid=5164 comm="gmain" | at_recv: uid=1000 comm=gnome-text-edit
18:50:34.547060 EVENT COMM   cpu=4 ktime_ns=781446354916 pid=5168 tgid=5164 comm="gdbus" | at_recv: uid=1000 comm=gnome-text-edit
...
```

The identity of the application was verified with a separate command after the event was received:

```
$ ssh preppy-vm 'ps -o pid,ppid,uid,lstart,cmd -p 5164; cat /proc/5164/cgroup'
    PID    PPID   UID                  STARTED CMD
   5164    2459  1000 Fri Dec 11 18:50:34 2026 /usr/bin/gnome-text-editor --gapplication-service
0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.TextEditor@0.service
```

Examples of events from other uids that came in the same window (shortened):

```
18:50:29.075909 EVENT FORK   cpu=6 ktime_ns=775975228954 pid=5126 tgid=5126 parent_pid=4642 parent_tgid=4642 | at_recv: uid=0 comm=gdm-session-wor
18:50:29.076579 EVENT EXEC   cpu=2 ktime_ns=775975902746 pid=5126 tgid=5126  | at_recv: uid=0 comm=unix_chkpwd
18:50:29.257114 EVENT EXEC   cpu=6 ktime_ns=776156439229 pid=5133 tgid=5133  | at_recv: uid=114 comm=pkla-check-auth
18:50:53.167701 EVENT FORK   cpu=7 ktime_ns=800066994738 pid=5218 tgid=5218 parent_pid=836 parent_tgid=836 | at_recv: uid=0 comm=sshd
18:50:53.169117 EVENT EXEC   cpu=3 ktime_ns=800068441402 pid=5218 tgid=5218  | at_recv: uid=0 comm=sshd-session
```

(The guess is that the `gdm-session-worker` → `unix_chkpwd` lines come from the user unlocking the screen on the console: **not verified**. The `sshd` lines belong to the new SSH connection I opened for checking.)

Other application launches caught in the same window (shortened). Calculator:

```
18:50:58.475865 EVENT FORK   cpu=2 ktime_ns=805375160111 pid=5252 tgid=5252 parent_pid=2604 parent_tgid=2604 | at_recv: uid=1000 comm=gnome-shell
18:50:58.480621 EVENT EXEC   cpu=0 ktime_ns=805379938727 pid=5252 tgid=5252  | at_recv: uid=1000 comm=gio-launch-desk
18:50:58.483336 EVENT EXEC   cpu=2 ktime_ns=805382556045 pid=5252 tgid=5252  | at_recv: uid=1000 comm=gnome-calculato
18:50:58.525714 EVENT FORK   cpu=1 ktime_ns=805424986062 pid=5256 tgid=5252 parent_pid=2604 parent_tgid=2604 | at_recv: uid=1000 comm=gnome-calculato
18:50:58.525828 EVENT COMM   cpu=3 ktime_ns=805425159026 pid=5256 tgid=5252 comm="pool-spawner" | at_recv: uid=1000 comm=gnome-calculato
...
```

Nautilus and Firefox:

```
18:51:10.895399 EVENT FORK   cpu=4 ktime_ns=817794700004 pid=5368 tgid=5368 parent_pid=2459 parent_tgid=2459 | at_recv: uid=1000 comm=systemd
18:51:10.898844 EVENT COMM   cpu=2 ktime_ns=817798169265 pid=5368 tgid=5368 comm="(nautilus)" | at_recv: uid=1000 comm=(nautilus)
18:51:10.918348 EVENT EXEC   cpu=4 ktime_ns=817817659748 pid=5368 tgid=5368  | at_recv: uid=1000 comm=nautilus
18:51:39.850843 EVENT FORK   cpu=3 ktime_ns=846750117832 pid=5543 tgid=5543 parent_pid=2604 parent_tgid=2604 | at_recv: uid=1000 comm=gnome-shell
18:51:39.858329 EVENT EXEC   cpu=6 ktime_ns=846757587312 pid=5543 tgid=5543  | at_recv: uid=1000 comm=gio-launch-desk
18:51:39.864361 EVENT EXEC   cpu=6 ktime_ns=846763676603 pid=5543 tgid=5543  | at_recv: uid=1000 comm=firefox
18:51:39.902781 EVENT EXEC   cpu=7 ktime_ns=846802111325 pid=5543 tgid=5543  | at_recv: uid=1000 comm=firefox
18:52:16.276034 EVENT EXIT   cpu=0 ktime_ns=883174973668 pid=5543 tgid=5543 exit_code=0 exit_signal=17 parent_pid=2604 parent_tgid=2604 | at_recv: uid=1000 comm=firefox
```

`/proc/net/netlink` while listening (socket registration; `Groups 00000001` = CN_IDX_PROC):

```
--- connector sockets during:
sk               Eth Pid        Groups   Rmem     Wmem     Dump  Locks    Drops    Inode
00000000c0873d1b 11  5111       00000001 0        0        0     2        0        34178
00000000d1a17a8f 11  0          00000000 0        0        0     2        0        49
```

Shutdown and summary (raw, complete):

```
18:52:17.146812 STEP sendto(PROC_CN_MCAST_IGNORE, op=2) ret=0 errno=0
18:52:17.146841 SUMMARY events_by_type=map[COMM:1419 EXEC:127 EXIT:1024 FORK:1181 GID:36 NONE(ack):1 SID:12 UID:36] events_by_uid(at_recv)=map[0:464 1000:3087 114:134 74:4 993:15 ?:131]
18:52:17.146983 EXIT after 5m0s
procconn exit=0
--- after wait 18:52:17:
no procconn left
```

In this window, UID and GID events also came from sshd changing identity (uid 74 = `sshd-auth`):

```
18:50:53.179723 EVENT UID    cpu=5 ktime_ns=800078983954 pid=5219 tgid=5219 r=74 e=74 | at_recv: uid=74 comm=sshd-auth
18:50:53.198837 EVENT UID    cpu=3 ktime_ns=800098162856 pid=5218 tgid=5218 r=0 e=1000 | at_recv: uid=0 comm=sshd-session
```

Observations:
- The four applications started in two different ways:
  - **D-Bus activation:** Text Editor (pid 5164) and Nautilus (pid 5368). The parent is `systemd --user` (2459); the processes run with `--gapplication-service`. First systemd's intermediate step comes (`(nautilus)` COMM + SID), then the real EXEC.
  - **Direct launch:** Calculator (pid 5252) and Firefox (pid 5543). The parent is `gnome-shell` (2604). First `gio-launch-desktop`, then the application's EXEC (two EXECs on the same pid).
- No EXIT event for the main processes of Text Editor and Calculator was seen in the listening window. Both were closed later (`ps -p 5164` returned empty, `pgrep -f -i calc` found nothing). The close must have happened after the listener ended; when exactly was **not verified**.
- Whether the user opened Nautilus and Firefox was **not verified**. They are listed because they were seen in the event stream.
- In my first summary I had left out Calculator: I missed it while scanning the EXEC list. When the user asked, it was scanned again; the events had been in the raw output all along (`raw/run2-gnome.txt`, lines 450–458).

systemd units (read from the user journal after the listener ended):

```
$ ssh preppy-vm 'journalctl --user --since "18:46" --until "18:53" --no-pager -o short-precise | grep -E "Started|Starting|Stopped|Deactivated" | grep -viE "tracker|localsearch"'
Dec 11 18:50:34.498928 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.TextEditor@0.service.
Dec 11 18:50:58.520234 localhost-live systemd[2459]: Started app-gnome-org.gnome.Calculator-5252.scope - Application launched by gnome-shell.
Dec 11 18:51:10.896255 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.Nautilus@0.service.
Dec 11 18:51:11.298977 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.NautilusPreviewer@0.service.
Dec 11 18:51:24.054408 localhost-live systemd[2459]: Starting dconf.service - User preferences database...
Dec 11 18:51:24.075945 localhost-live systemd[2459]: Started dconf.service - User preferences database.
Dec 11 18:51:39.896756 localhost-live systemd[2459]: Started app-gnome-org.mozilla.firefox-5543.scope - Application launched by gnome-shell.
Dec 11 18:51:39.901063 localhost-live systemd[2459]: Started cgroupify@app-gnome-org.mozilla.firefox-5543.scope.service.
Dec 11 18:52:16.638104 localhost-live systemd[2459]: Stopped cgroupify@app-gnome-org.mozilla.firefox-5543.scope.service.
```

Nautilus's cgroup (read from `/proc/5368/cgroup` after the listener ended): `0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.Nautilus@0.service`.

Note: the scope unit (`app-gnome-…-5252.scope`) is created **after** FORK/EXEC. For Calculator, EXEC at 18:50:58.483, scope at 18:50:58.520. So if `/proc/<pid>/cgroup` is read at EXEC time, the process may not have been moved into the scope yet. This observation was inferred from the timestamps; it was **not verified** by reading the cgroup at EXEC time.
- There is no `RECV ret=-1` (e.g. `ENOBUFS`) line during listening. In 5 minutes about 3800 events were received without loss (no sign of loss; not a load test).


## Event scope

- Events come **system-wide**: events of processes of uid 0, 74, 114, 993 and 1000 were seen on the same socket. Summaries: Run 1 `map[0:17 1000:11 114:14 ?:7]`, Run 2 `map[0:464 1000:3087 114:134 74:4 993:15 ?:131]`.
- The event has no uid information, only pid/tgid (except the UID/GID events; and those only come on an identity *change*). Filtering by user must be done in user space: with `/proc/<tgid>/status` or `/proc/<tgid>/cgroup`. This read is racy; for short-lived processes it returned `?`.
- Threads also come as FORK (`pid != tgid`). In these events `parent_pid` is the process's real parent (2459 = `systemd --user` for the Text Editor threads). On thread exit, `exit_signal=4294967295` (-1).
- System activity like the screen lock, sshd and polkit is also visible. But the data received is only pid, tgid and time; argv or exe are not in the event. Reading them from `/proc` depends on the normal `/proc` permissions (e.g. `hidepid`).

## Kernel source (v7.2)

Source: `torvalds/linux.git`, tag `v7.2` (tag object `237a1c39e8df`, commit `8d3ae59288f1e7d58d76558a6ee96d533bc5019f`, obtained with `git ls-remote`). The files were downloaded from `git.kernel.org/.../plain/<file>?h=v7.2`.

**Comparison with v7.3:** the files `drivers/connector/cn_proc.c`, `drivers/connector/connector.c` and `include/uapi/linux/cn_proc.h` were also downloaded with `?h=v7.3`; `diff` showed no difference between the two versions. The patches Fedora applies to the `7.3.8-300.fc45` package were not examined: that there is no Fedora-specific change in these files was **not verified**. The observed behaviour matches the upstream code.

The relevant checks:

1. **Joining the multicast group (`bind`): the generic netlink check**
   [`net/netlink/af_netlink.c#n905`](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/net/netlink/af_netlink.c?h=v7.2#n905): `netlink_allowed()` returns true if the protocol's flags have `NL_CFG_F_NONROOT_RECV`, or if there is `CAP_NET_ADMIN`.
   [`net/netlink/af_netlink.c#n990`](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/net/netlink/af_netlink.c?h=v7.2#n990): in `netlink_bind()`, if `nl_groups != 0`, `if (!netlink_allowed(sock, NL_CFG_F_NONROOT_RECV)) return -EPERM;`
   [`net/netlink/af_netlink.c#n1017`](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/net/netlink/af_netlink.c?h=v7.2#n1017): then, for each requested group, it calls the protocol's own `netlink_bind` callback: `nlk->netlink_bind(net, group + 1)`.

2. **The configuration of the connector protocol**
   [`drivers/connector/connector.c#n280`](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/drivers/connector/connector.c?h=v7.2#n280): in `cn_init()`, `.flags = NL_CFG_F_NONROOT_RECV, .bind = cn_bind`. This passes the generic check in step 1.

3. **The connector-specific group check (`cn_bind`)**
   [`drivers/connector/connector.c#n172`](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/drivers/connector/connector.c?h=v7.2#n172):
   ```c
   /*
    * Allow non-root access for NETLINK_CONNECTOR family having CN_IDX_PROC
    * multicast group.
    */
   static int cn_bind(struct net *net, int group)
   {
   	unsigned long groups = (unsigned long) group;
   	if (ns_capable(net->user_ns, CAP_NET_ADMIN))
   		return 0;
   	if (test_bit(CN_IDX_PROC - 1, &groups))
   		return 0;
   	return -EPERM;
   }
   ```
   A user without `CAP_NET_ADMIN` can join only the CN_IDX_PROC group; for the other connector groups they get `-EPERM`.

4. **The `PROC_CN_MCAST_LISTEN` handler**
   [`drivers/connector/cn_proc.c#n395`](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/drivers/connector/cn_proc.c?h=v7.2#n395): in `cn_proc_mcast_ctl()` there is no privilege (capability) check. The only access check is this:
   [`drivers/connector/cn_proc.c#n409`](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/drivers/connector/cn_proc.c?h=v7.2#n409):
   ```c
   if ((current_user_ns() != &init_user_ns) ||
       !task_is_in_init_pid_ns(current))
   	return;
   ```
   If this check fails, the caller gets **neither an error nor an ack**; the request is silently ignored. Then `msg->len` is accepted as 4 bytes (the old form, `event_type=ALL`) or as `sizeof(struct proc_input)` (filtered by event type) ([#n413](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/drivers/connector/cn_proc.c?h=v7.2#n413)). At the end of the operation, `PROC_EVENT_NONE` is sent with `cn_proc_ack(err, …)` ([#n464](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/drivers/connector/cn_proc.c?h=v7.2#n464)). This is the observed `ack.err=0`.

5. **Event filter**
   [`drivers/connector/cn_proc.c#n51`](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/tree/drivers/connector/cn_proc.c?h=v7.2#n51): `cn_filter()` looks only at the socket's `mcast_op` and `event_type` value (event type and a non-zero exit code). There is no filter by uid, cgroup or namespace. This is also consistent with the observed "whole system" scope.

**Consistency:** the observed result (bind 0, sendto 0, `ack.err=0`, events from all uids) is exactly consistent with the checks in the source.

## Not verified

- That the connector and cn_proc code in the Fedora `7.3.8-300.fc45` package is the same as upstream: **not verified**.
- The result for a daemon running in a confined SELinux domain: **not verified**. The test was done with `unconfined_t`. What happens if it runs as a `systemd --user` service in the same session was not tested either.
- Subscribing from inside a non-init user/pid namespace such as Flatpak/toolbox: **not verified**. According to the source it should be silently ignored (no ack).
- Event loss under load (`recvfrom` → `ENOBUFS`): **not verified**. There is no `RECV ret=-1` line in the trial, but no load test was done.
- The event type filter with `proc_input` (e.g. only FORK|EXEC|EXIT) was not used. It is read from the source but not tried: **not verified**.
- PTRACE and COREDUMP events were not triggered, so they were not observed.
- No comparison with root was done. It was not deemed necessary, since the unprivileged subscription already succeeded.

## Suggestion for K8 (the whiteboard was not changed)

1. **K8 can be kept:** the proc connector can be used as the primary event source for an unprivileged Go daemon. The "Proc connector permission" row in the Risks table can be updated to "Verified: unprivileged subscription works (kernel 7.3.8, Spike 1)".
2. **Suggested additions to B · Recording:**
   - The events are system-wide. The daemon must **filter the user's processes itself** (e.g. `/proc/<tgid>/cgroup` → under `user@<uid>.service`). The kernel offers no filter by uid.
   - To reduce the load, one can subscribe only to the needed types (FORK, EXEC, EXIT, maybe COMM) with `proc_input.event_type`. This was not tried and needs a separate verification.
   - The event carries only pid, tgid and time. exe, argv and cwd must still be read from `/proc`; for short-lived processes this read can be missed.
3. **The "polling fallback" is still needed, but the reason changed.** There is no permission problem; the fallback is needed for these cases:
   - (a) Processes already running when the recording starts (the connector gives only new events).
   - (b) Resynchronization after `ENOBUFS`.
   - (c) If the daemon runs in a non-init user/pid namespace, the subscription fails silently. So the ack (`PROC_EVENT_NONE`, `err=0`) must be awaited with a timeout, and if it does not come, fall back to polling.
4. **Side observation** (for the `systemd-cgls --user` item in the "To verify on the VM" list and the "opened by hand" distinction): the four applications started with two different unit forms:
   - Those launched directly by `gnome-shell` (Calculator, Firefox): `app-gnome-<AppID>-<PID>.scope`. Consistent with the form in the whiteboard; in these two examples the suffix is not random but the pid.
   - Those activated through D-Bus (Text Editor, Nautilus): `app.slice/dbus-:1.2-<AppID>@0.service`. Their parent is `systemd --user`.

   So the "opened by hand" distinction must not rely only on the `app-gnome-*.scope` name; the `dbus-*-<AppID>@N.service` form must also be taken into account. These are few observations; the unit name rule should be examined in a separate spike.

## Files

- `main.go`, `go.mod`: the spike program
- `raw/run1-ssh.txt`: the complete raw output of run 1
- `raw/run2-gnome.txt`: the complete raw output of run 2
- VM: `~/spikes/01-proc-connector/procconn`: the copied binary (sha256 `c679647c…a195`)
