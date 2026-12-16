# Spike 2 · Application launch paths on GNOME 51 and their process/systemd traces

Related: `docs/whiteboard.md` → B · Recording (the "opened by hand" distinction), K5, Open questions (is the "opened by hand" distinction made from the process or from the window), "To verify on the VM" → `systemd-cgls --user`. Earlier spike: `spikes/01-proc-connector/RESULT.md`.
Date: 2026-12-11. Times are VM time.

## Question

1. On GNOME 51, through which paths does an application start, and what trace does each path leave on the process/systemd side? Traces examined: new process, parent chain, cgroup, the `Started` line in the journal, argv and four environment variables.
2. Which candidate signals are there for telling an application the user opened apart from background or helper processes, and what are their exceptions?
3. Which questions can only be answered with window data?

The window side is out of scope for this spike. The only exception is a single attempt at calling `Introspect.GetWindows`.

## Result (summary)

| | |
|---|---|
| **There are three separate launch mechanisms** | (1) **gnome-shell spawn** (an application that is not DBusActivatable): `gnome-shell` → `gio-launch-desktop` → the application. Unit `app-gnome-<AppID>-<PID>.scope`. All four variables are filled. (2) **D-Bus activation** (`DBusActivatable=true`, also search providers): `systemd --user` → `<exe> --gapplication-service`. Unit `dbus-:1.2-<BusName>@<N>.service`. All four variables are empty. (3) **Launching from a shell**: the process stays in the terminal's scope (`ptyxis-spawn-<UUID>.scope`). No new unit, all four variables are empty. |
| **A new window in the same application** | For S2a (Ctrl+N) and S2b (grid → "New Window") there is **no trace at all**: no new process, no `Started` line. The window opens in the existing process. |
| **What cannot be told apart** | Text Editor opened from the grid (S1), Text Editor opened with a double click in Nautilus (S5) and Nautilus/Calendar/Characters/clocks started **just by searching in the Overview** (S6) are **exactly the same** on the process/systemd side: parent `systemd --user`, argv `--gapplication-service`, unit `dbus-:1.2-<AppID>@N.service`, no variables. |
| **`app-gnome-*.scope` does not mean opened by hand** | Programs started automatically at login also get `app-gnome-<AppID>-<PID>.scope` (`…DiskUtilityNotify-12904.scope - Application launched by gnome-session-service`). |
| **The strongest candidate signal** | `XDG_ACTIVATION_TOKEN` / `DESKTOP_STARTUP_ID` (value: `gnome-shell/<Name>/<pid>-<n>-<host>_TIME<ts>`). Present **only on the gnome-shell spawn path**; absent on autostart. But on the D-Bus path the token is carried in the D-Bus message and does not get into `environ`. So for the most commonly used applications (D-Bus) it is **not visible**. |
| **Scope delay (the unverified observation in 01)** | **Verified.** At EXEC time Calculator is in gnome-shell's cgroup (`session.slice/org.gnome.Shell@user.service`). 300 ms later it is in `app-gnome-org.gnome.Calculator-<PID>.scope`. The `Started` line comes 29 ms (S3b) and 52 ms (S3-search) after EXEC. |
| **The `@N` counter** | dbus-broker's per-service counter (`instance++`). It increases on every cold start (S1: `@4`, `@5`, `@6`). It resets when the session is reopened (S6: `Nautilus@0`). Not an application identity. |
| **`Introspect.GetWindows` (SSH)** | `GDBus.Error:org.freedesktop.DBus.Error.AccessDenied: GetWindows is not allowed` |

### Table per scenario

The "Variables" column shows the four variables read from `/proc/<pid>/environ` after the application's last EXEC (G = `GIO_LAUNCHED_DESKTOP_FILE`, GP = `…_PID`, XA = `XDG_ACTIVATION_TOKEN`, DS = `DESKTOP_STARTUP_ID`).

| Scenario | Launcher (parent chain) | Unit name · type | Variables | New process? |
|---|---|---|---|---|
| **S1** Grid → Text Editor (DBusActivatable), cold | `systemd --user` (2459) → `systemd-executor` → `/usr/bin/gnome-text-editor --gapplication-service` | `dbus-:1.2-org.gnome.TextEditor@4.service` · service (transient); `@5`, `@6` on the 2nd and 3rd opening | all empty | Yes (8106, 8167, 8229; the user opened and closed it 3 times) |
| **S2a** Ctrl+N in an open Text Editor | none | none (no `Started` in the journal) | n/a (empty in 8229) | **No** |
| **S2b** Grid → right click → "New Window" | none | none | n/a | **No** |
| System Monitor during S2b (by mistake) | `systemd --user` → `gnome-system-monitor --gapplication-service` | `dbus-:1.2-org.gnome.SystemMonitor@0.service` | all empty | Yes (closed after 3 s) |
| **S3b** Grid → Calculator (not DBusActivatable), without search | `gnome-shell` (2604) → `gio-launch-desktop` → `gnome-calculator` (2 EXECs on the same pid) | at EXEC `session.slice/org.gnome.Shell@user.service`; at +300 ms `app-gnome-org.gnome.Calculator-9858.scope` · scope, description "Application launched by gnome-shell" | G=`/usr/share/applications/org.gnome.Calculator.desktop`, GP=`9858` (its own pid), XA=DS=`gnome-shell/Calculator/2604-14-localhost-live_TIME4170191` | Yes |
| **S3-search** Search in the Overview + Calculator from the results | Calculator: the same path as S3b. Also 7 search providers + obex (see S6) | `app-gnome-org.gnome.Calculator-9419.scope` + 7 × `dbus-:1.2-…@0.service` + `obex.service` | Calculator: all four filled (token `…2604-13-…`). Providers: empty | Yes |
| **S4** Ptyxis (grid) → the `gnome-calculator` command | Ptyxis: `systemd --user` → `ptyxis --gapplication-service`. Shell: `ptyxis-agent` → `systemd-run --user --scope --unit=ptyxis-spawn-<UUID>.scope /usr/bin/bash`. Calculator: `bash` (10184) → `gnome-calculator` | Ptyxis: `dbus-:1.2-org.gnome.Ptyxis@0.service`. Shell: `ptyxis-spawn-e0447d3e-….scope` (Description `[systemd-run] /usr/bin/bash`). Calculator: **no new unit**, stayed in the shell's scope (at +2 s too) | All empty (in Ptyxis, bash and Calculator) | Yes (Calculator 10234) |
| **S5** Nautilus → double click on `preppy-s5.txt` | Nautilus: `systemd --user` → `nautilus --gapplication-service`. Text Editor: `systemd --user` → `gnome-text-editor --gapplication-service` | `dbus-:1.2-org.gnome.Nautilus@3.service`, `…NautilusPreviewer@3.service` (by itself), `dbus-:1.2-org.gnome.TextEditor@7.service` | all empty | Yes (Text Editor 10715; **cannot be told apart from S1**) |
| **S6** Type `calc` in the Overview, Esc without opening (new session) | `systemd --user` → each provider | 8 × `dbus-:1.2-…@0.service` (Calculator.SearchProvider, **Calendar**, **Characters**, Contacts.SearchProvider, **Nautilus**, Settings.SearchProvider, **clocks**, mozilla.firefox.SearchProvider) + `obex.service` + `dconf.service` + `NautilusPreviewer@0` | all empty | **Yes: 11 units, without any application being opened** |
| Baseline (login) | `systemd --user` (12551) → `gsd-disk-utility-notify` | `app-gnome-org.gnome.SettingsDaemon.DiskUtilityNotify-12904.scope` ("Application launched by gnome-session-service") | G=`/etc/xdg/autostart/org.gnome.SettingsDaemon.DiskUtilityNotify.desktop`, GP=`12904`, **no XA/DS** | n/a |

## Environment

```
$ ssh preppy-vm 'rpm -q gnome-shell mutter glib2 systemd dbus-broker dbus-daemon gnome-desktop4 gnome-desktop3 gnome-text-editor gnome-calculator nautilus ptyxis gnome-terminal xdg-terminal-exec gnome-session'
gnome-shell-51.1-1.fc45.x86_64
mutter-51.2-1.fc45.x86_64
glib2-2.90.1-1.fc45.x86_64
systemd-262.2-1.fc45.x86_64
dbus-broker-37-9.fc45.x86_64
dbus-daemon-1.16.4-2.fc45.x86_64
gnome-desktop4-51.0-1.fc45.x86_64
gnome-desktop3-51.0-1.fc45.x86_64
gnome-text-editor-51.0-1.fc45.x86_64
gnome-calculator-51.1-1.fc45.x86_64
nautilus-51.1-2.fc45.x86_64
ptyxis-50.1-6.fc45.x86_64
package gnome-terminal is not installed
package xdg-terminal-exec is not installed
gnome-session-51.0-1.fc45.x86_64
```

The DBusActivatable state was read from the `.desktop` files (`grep -nE "^(Exec|DBusActivatable|StartupNotify)="`):

```
== /usr/share/applications/org.gnome.TextEditor.desktop
60:DBusActivatable=true
61:Exec=gnome-text-editor %U
238:StartupNotify=true
302:Exec=gnome-text-editor --new-window
== /usr/share/applications/org.gnome.Calculator.desktop
264:Exec=gnome-calculator
269:StartupNotify=true
== /usr/share/applications/org.gnome.Nautilus.desktop
241:Exec=nautilus --new-window %U
246:DBusActivatable=true
247:StartupNotify=true
== /usr/share/applications/org.gnome.Ptyxis.desktop
72:Exec=ptyxis
75:DBusActivatable=true
76:StartupNotify=true
```

Calculator's `.desktop` file has no `DBusActivatable` line. The only terminal installed is Ptyxis.

**The `text/plain` default: the query over SSH gave a misleading output.** In the SSH session the command `xdg-mime query default text/plain` returned `libreoffice-writer.desktop`. So S5 was planned expecting "Writer will open", but the double click opened Text Editor. The reason:

```
$ ssh preppy-vm '...'
XDG_CURRENT_DESKTOP(ssh)=<unset>
XDG_CURRENT_DESKTOP=GNOME                       # gnome-shell's environ
$ gio mime text/plain                           # with the SSH environment
Default application for “text/plain”: libreoffice-writer.desktop
$ XDG_CURRENT_DESKTOP=GNOME gio mime text/plain
Default application for “text/plain”: org.gnome.TextEditor.desktop
== /usr/share/applications/gnome-mimeapps.list
136:text/plain=org.gnome.TextEditor.desktop
```

`<desktop>-mimeapps.list` is read only when `XDG_CURRENT_DESKTOP` is set. In the SSH session this variable is not set.

## Program

`main.go` (`launchwatch`) uses only the Go standard library. The proc connector subscription is the same as the code in 01. Differences:
- It writes only the EXEC, process FORK (not thread), COMM events of processes belonging to the listener's uid (1000), and the EXIT events of tracked processes.
- It skips processes with `sshd-session` in their parent chain. That way the operator's SSH commands do not get into the recording; only the graphical session remains.
- For each EXEC it reads the following **immediately**, at **+300 ms** and at **+2 s**: the parent chain (`/proc/<pid>/status` PPid), argv (`cmdline`), `cgroup` and, from `environ`, **only** `GIO_LAUNCHED_DESKTOP_FILE`, `GIO_LAUNCHED_DESKTOP_FILE_PID`, `XDG_ACTIVATION_TOKEN`, `DESKTOP_STARTUP_ID`. If these are not set, it writes `<unset>`. The rest of the environ is never printed.
- It exits when the `-stop <file>` file appears or the `-d` duration runs out. It is also limited with `timeout 900`.

For each scenario, `scenario.sh` does the following: a pre-check (`pgrep` + cgroup + 4 variables) → `launchwatch` → when the stop file appears, `journalctl --user --since/--until … | grep 'Started '` → a post-check → `pgrep launchwatch` (to verify that no process was left behind).

```
$ CGO_ENABLED=0 go build -o launchwatch .     # go1.26.11
$ scp -q launchwatch preppy-vm:spikes/02-launch-paths/launchwatch
c4528f7a061244c375bd9b8967e97dfada703f71cbfe504f2ce6b2db3bcd15d2  launchwatch   (local = VM)
$ ssh preppy-vm 'bash -s' -- <name> '<pgrep-pattern>' < scenario.sh > raw/<name>.txt     # in the background
$ ssh preppy-vm 'touch ~/spikes/02-launch-paths/stop-<name>'                         # when the user says "done"
```

Known defects of the program:
- On the D-Bus and gio-launch-desktop paths **two EXECs** come for each pid (first `systemd-executor`/`gio-launch-desktop`, then the application). Since the program starts a separate delayed read for each EXEC, the `+300ms` and `+2s` lines are written **twice**. It does not corrupt the data.
- At the `systemd-executor` stage the `environ` read returned `permission denied` (S1, S4, S5, S6). The guess is that the process is unreadable (non-dumpable) at that moment: **not verified**. The reads after the real application's EXEC succeed.
- In S1 the script's "before" list also caught its own `bash -s` process (the pattern appeared in argv). From S2a on, `$$` is skipped. Before S1, that Text Editor was not running was verified with a separate command (`gnome-text-editor not running`).
- In the first attempt at S4 the pattern was not quoted, so the remote shell interpreted the `|` character as a pipe (`bash: [p]tyxis: command not found`). The script never started. It was run again with quoting. The record is from the second run.
- The `EXIT code=` field is the kernel's wait-status value. `256` = exit 1, `9` = SIGKILL, `1` = SIGHUP.

## Scenarios

Before each scenario the process of the relevant application was checked. None were running; those that were are noted separately. The complete raw outputs are under `raw/`. The excerpts below are **shortened**: the `+300ms`/`+2s` repeats, the bwrap/glycin argv and the shell startup scripts were removed.

### S1 · Grid → Text Editor, cold start (`raw/S1.txt`)

```
19:37:37.692 FORK pid=8106 parent=2459(systemd)
19:37:37.693 EXEC pid=8106
    chain:  8106(9) <- 2459(systemd) <- 1(systemd)
    argv:   ["systemd-executor" "--deserialize" "78" "--log-level" "info" "--log-target" "auto"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.TextEditor@4.service
    env:    environ=? (open /proc/8106/environ: permission denied)
19:37:37.696 COMM pid=8106 comm="(gnome-text-ed)"
19:37:37.704 EXEC pid=8106
    chain:  8106(gnome-text-edit) <- 2459(systemd) <- 1(systemd)
    argv:   ["/usr/bin/gnome-text-editor" "--gapplication-service"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.TextEditor@4.service
    env:    GIO_LAUNCHED_DESKTOP_FILE=<unset> GIO_LAUNCHED_DESKTOP_FILE_PID=<unset> XDG_ACTIVATION_TOKEN=<unset> DESKTOP_STARTUP_ID=<unset>
19:37:49.196 EXIT pid=8106 code=0
19:37:52.764 EXEC pid=8167   ... dbus-:1.2-org.gnome.TextEditor@5.service   (same form)
19:38:11.807 EXIT pid=8167 code=0
19:38:17.885 EXEC pid=8229   ... dbus-:1.2-org.gnome.TextEditor@6.service   (same form)
--- journalctl --user Started:
Dec 11 19:37:37.693435 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.TextEditor@4.service.
Dec 11 19:37:52.749024 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.TextEditor@5.service.
Dec 11 19:38:17.868529 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.TextEditor@6.service.
```

Observation: the user reported (when asked) that they opened and closed the application 3 times. Each cold start created a new unit and `@N` increased each time. When the window closed, the process exited with `code=0`. The cgroup is the final unit from the start, no later move. All four variables are empty.

### S2a · Ctrl+N (`raw/S2a.txt`, complete)

```
--- processes matching before:
   8229    2459 Fri Dec 11 19:38:17 2026 /usr/bin/gnome-text-editor --gapplication-service
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.TextEditor@6.service
    env:   
--- start 2026-12-11 19:39:12
19:39:12.142 START pid=8547 uid=1000 max=14m0s stop="stop-S2a"
19:40:11.630 STOP reason=stop file
launchwatch exit=0
--- end 2026-12-11 19:40:11
--- journalctl --user Started:
--- processes matching after:
   8229    2459 Fri Dec 11 19:38:17 2026 /usr/bin/gnome-text-editor --gapplication-service
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.TextEditor@6.service
    env:   
no launchwatch left
```

Observation: the user reported that the second window opened. On the process/systemd side there is **no event at all**.

### S2b · Grid → right click → "New Window" (`raw/S2b.txt`)

The user did the action from the application grid and verified that the new window opened. No new process or `Started` line for Text Editor; 8229 is the same. In the source, an action of a DBusActivatable application is run with the D-Bus call `org.freedesktop.Application.ActivateAction` (glib `gdesktopappinfo.c:5319-5325`); the `Exec=gnome-text-editor --new-window` line in the `.desktop` file is not used. This is consistent with the observation. That the shell really calls this function for this action was not traced: **not verified**.

In the same window the user opened and closed System Monitor by mistake (the user reported it):

```
19:41:37.116 EXEC pid=8663
    chain:  8663(gnome-system-mo) <- 2459(systemd) <- 1(systemd)
    argv:   ["/usr/bin/gnome-system-monitor" "--gapplication-service"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.SystemMonitor@0.service
19:41:37.429 EXEC pid=8716   bwrap ... /usr/bin/true                         (child of System Monitor)
19:41:37.435 EXEC pid=8720   bwrap ... glycin-image-rs --dbus-fd 37
19:41:37.490 EXEC pid=8727   bwrap ... glycin-svg --dbus-fd 40
19:41:40.042 EXIT pid=8663 code=0
19:41:40.044 EXIT pid=8727 code=9      (glycin loaders SIGKILL)
--- journalctl --user Started:
Dec 11 19:41:37.094689 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.SystemMonitor@0.service.
```

Observation: an application the user kept open for 3 s leaves the same trace as a short-lived background service like in S6.

### S3-search · Search + Calculator from the results (`raw/S3-search.txt`)

The instruction was to open it from the grid without typing. The user reported (when asked) that they typed in the search box. The recording was kept and S3b was repeated cleanly.

```
19:43:36.854 FORK pid=8948 parent=2604(gnome-shell)     bwrap → glycin-svg, cgroup org.gnome.Shell@user.service
19:43:37.055 EXEC pid=8995  ["/usr/libexec/gnome-calculator-search-provider"]   dbus-:1.2-org.gnome.Calculator.SearchProvider@0.service
19:43:37.056 EXEC pid=9004  ["/usr/bin/gnome-calendar" "--gapplication-service"]  dbus-:1.2-org.gnome.Calendar@0.service
19:43:37.044 EXEC pid=9013  ["/usr/bin/gjs-console" "/usr/bin/gnome-characters" "--gapplication-service"]  dbus-:1.2-org.gnome.Characters@0.service
19:43:37.057 EXEC pid=9014  ["/usr/libexec/gnome-contacts-search-provider"]   dbus-:1.2-org.gnome.Contacts.SearchProvider@0.service
19:43:37.052 EXEC pid=9015  ["/usr/libexec/gnome-control-center-search-provider"]  dbus-:1.2-org.gnome.Settings.SearchProvider@0.service
                 pid=9017  ["/usr/bin/gnome-clocks" "--gapplication-service"]  dbus-:1.2-org.gnome.clocks@0.service
19:43:37.056 EXEC pid=9018  ["/usr/lib64/firefox/firefox" "--dbus-service" "/usr/bin/firefox"]  dbus-:1.2-org.mozilla.firefox.SearchProvider@0.service
19:43:37.230 EXEC pid=9187  ["/usr/libexec/bluetooth/obexd"]   app.slice/obex.service
19:43:47.126 EXIT pid=8995 code=0     (Calculator.SearchProvider, ~10 s)
19:43:47.692 EXIT pid=9014 code=0     (Contacts)
19:43:47.692 EXIT pid=9017 code=0     (clocks)
19:43:47.949 EXIT pid=9013 code=0     (Characters)
19:43:53.481 EXEC pid=9419  ["/usr/libexec/gio-launch-desktop" "/usr/bin/gnome-calculator"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/session.slice/org.gnome.Shell@user.service
    env:    GIO_LAUNCHED_DESKTOP_FILE="/usr/share/applications/org.gnome.Calculator.desktop" GIO_LAUNCHED_DESKTOP_FILE_PID=<unset> XDG_ACTIVATION_TOKEN="gnome-shell/Calculator/2604-13-localhost-live_TIME3980369" DESKTOP_STARTUP_ID="gnome-shell/Calculator/2604-13-localhost-live_TIME3980369"
19:43:53.483 EXEC pid=9419  ["/usr/bin/gnome-calculator"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/session.slice/org.gnome.Shell@user.service
    env:    ... GIO_LAUNCHED_DESKTOP_FILE_PID="9419" ...
  +300ms pid=9419
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-gnome-org.gnome.Calculator-9419.scope
--- journalctl --user Started:
Dec 11 19:43:37.031474 ... Started dbus-:1.2-org.gnome.Calculator.SearchProvider@0.service.
Dec 11 19:43:37.033629 ... Started dbus-:1.2-org.gnome.Calendar@0.service.
Dec 11 19:43:37.038896 ... Started dbus-:1.2-org.gnome.Characters@0.service.
Dec 11 19:43:37.041348 ... Started dbus-:1.2-org.gnome.Contacts.SearchProvider@0.service.
Dec 11 19:43:37.044042 ... Started dbus-:1.2-org.gnome.Settings.SearchProvider@0.service.
Dec 11 19:43:37.045706 ... Started dbus-:1.2-org.gnome.clocks@0.service.
Dec 11 19:43:37.048317 ... Started dbus-:1.2-org.mozilla.firefox.SearchProvider@0.service.
Dec 11 19:43:37.238838 ... Started obex.service - Bluetooth OBEX service.
Dec 11 19:43:53.535976 ... Started app-gnome-org.gnome.Calculator-9419.scope - Application launched by gnome-shell.
```

Still running without a window after the search ended (around 19:44, `pgrep`): `gnome-calendar --gapplication-service` (9004), `firefox --dbus-service` (9018) and `obexd` (9187).

### S3b · Grid → Calculator, without search (`raw/S3b.txt`)

```
19:46:20.973 FORK pid=9678 parent=2604(gnome-shell)    bwrap → glycin-svg (while the grid opens; in gnome-shell's cgroup)
19:47:03.297 FORK pid=9858 parent=2604(gnome-shell)
19:47:03.301 EXEC pid=9858
    chain:  9858(gio-launch-desk) <- 2604(gnome-shell) <- 2459(systemd) <- 1(systemd)
    argv:   ["/usr/libexec/gio-launch-desktop" "/usr/bin/gnome-calculator"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/session.slice/org.gnome.Shell@user.service
    env:    GIO_LAUNCHED_DESKTOP_FILE="/usr/share/applications/org.gnome.Calculator.desktop" GIO_LAUNCHED_DESKTOP_FILE_PID=<unset> XDG_ACTIVATION_TOKEN="gnome-shell/Calculator/2604-14-localhost-live_TIME4170191" DESKTOP_STARTUP_ID="gnome-shell/Calculator/2604-14-localhost-live_TIME4170191"
19:47:03.301 EXEC pid=9858
    chain:  9858(gnome-calculato) <- 2604(gnome-shell) <- 2459(systemd) <- 1(systemd)
    argv:   ["/usr/bin/gnome-calculator"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/session.slice/org.gnome.Shell@user.service
    env:    GIO_LAUNCHED_DESKTOP_FILE="/usr/share/applications/org.gnome.Calculator.desktop" GIO_LAUNCHED_DESKTOP_FILE_PID="9858" XDG_ACTIVATION_TOKEN="gnome-shell/Calculator/2604-14-localhost-live_TIME4170191" DESKTOP_STARTUP_ID="gnome-shell/Calculator/2604-14-localhost-live_TIME4170191"
19:47:03.601   +300ms pid=9858
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-gnome-org.gnome.Calculator-9858.scope
--- journalctl --user Started:
Dec 11 19:47:03.330280 localhost-live systemd[2459]: Started app-gnome-org.gnome.Calculator-9858.scope - Application launched by gnome-shell.
```

Observation: there are **29 ms** between the EXEC (19:47:03.301) and the start of the scope (19:47:03.330). The cgroup read at EXEC time is gnome-shell's. The counter in the token is `-13-` in S3-search and `-14-` here: it seems to increase with every application the shell starts (two samples; **not verified**). The guess is that the `bwrap` → `glycin-svg` gnome-shell starts while the grid opens is the icon loader: **not verified**.

### S4 · Ptyxis (grid, with the mouse) → `gnome-calculator` (`raw/S4.txt`)

```
19:48:39.881 EXEC pid=10092
    chain:  10092(ptyxis) <- 2459(systemd) <- 1(systemd)
    argv:   ["/usr/bin/ptyxis" "--gapplication-service"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.Ptyxis@0.service
    env:    (all four <unset>)
19:48:39.983 EXEC pid=10102  ["/usr/libexec/ptyxis-agent" "--socket-fd=3" "--rlimit-nofile=1024"]   (Ptyxis unit)
19:48:39.993 EXEC pid=10107  ["podman" "ps" "--all" "--format=json"]                              (Ptyxis unit)
19:48:40.898 EXEC pid=10184
    chain:  10184(systemd-run) <- 10102(ptyxis-agent) <- 10092(ptyxis) <- 2459(systemd) <- 1(systemd)
    argv:   ["systemd-run" "--user" "--scope" "--collect" "--quiet" "--same-dir" "--unit=ptyxis-spawn-e0447d3e-7ea3-4f5d-96cf-49174f269bfa.scope" "/usr/bin/bash"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.Ptyxis@0.service
19:48:40.912 EXEC pid=10184
    chain:  10184(bash) <- 10102(ptyxis-agent) <- 10092(ptyxis) <- 2459(systemd) <- 1(systemd)
    argv:   ["/usr/bin/bash"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/ptyxis-spawn-e0447d3e-7ea3-4f5d-96cf-49174f269bfa.scope
    env:    (all four <unset>)
   ... (bash startup scripts: grepconf.sh, dircolors, flatpak --installations, tty, locale, sed, readlink, basename, vte-urlencode-cwd)
19:49:36.354 EXEC pid=10234
    chain:  10234(gnome-calculato) <- 10184(bash) <- 10102(ptyxis-agent) <- 10092(ptyxis) <- 2459(systemd) <- 1(systemd)
    argv:   ["gnome-calculator"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/ptyxis-spawn-e0447d3e-7ea3-4f5d-96cf-49174f269bfa.scope
    env:    GIO_LAUNCHED_DESKTOP_FILE=<unset> GIO_LAUNCHED_DESKTOP_FILE_PID=<unset> XDG_ACTIVATION_TOKEN=<unset> DESKTOP_STARTUP_ID=<unset>
  +2s pid=10234  cgroup: ...ptyxis-spawn-e0447d3e-7ea3-4f5d-96cf-49174f269bfa.scope   (unchanged)
19:49:42.214 EXIT pid=10234 code=0
19:49:44.055 EXIT pid=10184 code=1        (bash, SIGHUP)
19:49:44.064 EXIT pid=10092 code=0        (ptyxis)
--- journalctl --user Started:
Dec 11 19:48:39.865485 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.Ptyxis@0.service.
Dec 11 19:48:40.725788 localhost-live systemd[2459]: Started podman-pause-45209410.scope.
Dec 11 19:48:40.911875 localhost-live systemd[2459]: Started ptyxis-spawn-e0447d3e-7ea3-4f5d-96cf-49174f269bfa.scope - [systemd-run] /usr/bin/bash.
```

Observation: a GUI application launched from the terminal does not get its own unit; it stays in the same scope as the shell, next to the shell's children like `grep`/`sed`. All four variables are empty. The user closed both windows (before the listener was stopped).

### S5 · Nautilus → double click (`raw/S5.txt`)

Initial state: Nautilus (7571, `dbus-:1.2-org.gnome.Nautilus@2.service`, 19:34:18) had been opened by the user. When the user closed the window, the process exited too (`ps -p 7571` → gone). LibreOffice was not running. The test file was created over SSH (with the user's permission; no snapshot was taken): `~/Documents/preppy-s5.txt`, 32 bytes, `text/plain`.

```
19:52:13.172 EXEC pid=10599  ["/usr/bin/nautilus" "--gapplication-service"]
    chain:  10599(nautilus) <- 2459(systemd) <- 1(systemd)
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.Nautilus@3.service
    env:    (all four <unset>)
19:52:13.517 EXEC pid=10650  ["/usr/bin/gjs" "-m" "/usr/libexec/org.gnome.NautilusPreviewer"]   dbus-:1.2-org.gnome.NautilusPreviewer@3.service
19:52:13.523 EXEC pid=10653  ["/usr/libexec/gvfsd-network" "--spawner" ":1.4" "/org/gtk/gvfs/exec_spaw/7"]  session.slice/gvfs-daemon.service (parent gvfsd)
19:52:23.808 EXIT pid=10650 code=0
19:52:31.550 EXEC pid=10715
    chain:  10715(gnome-text-edit) <- 2459(systemd) <- 1(systemd)
    argv:   ["/usr/bin/gnome-text-editor" "--gapplication-service"]
    cgroup: 0::/user.slice/user-1000.slice/user@1000.service/app.slice/dbus-:1.2-org.gnome.TextEditor@7.service
    env:    GIO_LAUNCHED_DESKTOP_FILE=<unset> GIO_LAUNCHED_DESKTOP_FILE_PID=<unset> XDG_ACTIVATION_TOKEN=<unset> DESKTOP_STARTUP_ID=<unset>
--- journalctl --user Started:
Dec 11 19:52:13.157802 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.Nautilus@3.service.
Dec 11 19:52:13.509117 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.NautilusPreviewer@3.service.
Dec 11 19:52:31.538954 localhost-live systemd[2459]: Started dbus-:1.2-org.gnome.TextEditor@7.service.
```

Observation: the user reported that the file opened with Text Editor (Writer was expected; see the "Environment" section for the reason). On the process/systemd side there is **no difference at all** between Text Editor opened through Nautilus and Text Editor opened from the grid in S1. The parent is not Nautilus but `systemd --user`. On this path no trace remains that it came from Nautilus.

### Reopening the session and the baseline state (`raw/S6-baseline.txt`)

The windowless search providers were left over from S3-search. So before S6 the user (by their own choice) logged out and back in. In the new session `systemd --user` is 12551, `gnome-shell` 12705. The user touched nothing after logging in.

```
--- systemctl --user list-units dbus-* app-*
app-gnome-org.gnome.SettingsDaemon.DiskUtilityNotify-12904.scope loaded active running Application launched by gnome-session-service
dbus-:1.2-org.gnome.Epiphany.WebAppProvider@0.service            loaded active running ...
dbus-:1.2-org.gnome.Identity@0.service                           loaded active running ...
dbus-:1.2-org.gnome.OnlineAccounts@0.service                     loaded active running ...
dbus-:1.2-org.gnome.ScreenSaver@0.service                        loaded active running ...
dbus-:1.2-org.gnome.Settings.GlobalShortcutsProvider@0.service   loaded active running ...
dbus-:1.2-org.gnome.Shell.CalendarServer@0.service               loaded active running ...
dbus-:1.2-org.gnome.Shell.Notifications@0.service                loaded active running ...
dbus-:1.20-org.a11y.atspi.Registry@0.service                     loaded active running ...
--- autostart scope + gnome-software
  12904   12551 /usr/libexec/gsd-disk-utility-notify
0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-gnome-org.gnome.SettingsDaemon.DiskUtilityNotify-12904.scope
GIO_LAUNCHED_DESKTOP_FILE=/etc/xdg/autostart/org.gnome.SettingsDaemon.DiskUtilityNotify.desktop
GIO_LAUNCHED_DESKTOP_FILE_PID=12904
  13115   12551 /usr/bin/gnome-software --gapplication-service
0::/user.slice/user-1000.slice/user@1000.service/app.slice/gnome-software.service
--- journal Started since login (excerpt)
... Started app-gnome-libcanberra\x2dlogin\x2dsound-12921.scope - Application launched by gnome-session-service.
... Started app-gnome-org.gnome.SettingsDaemon.DiskUtilityNotify-12904.scope - Application launched by gnome-session-service.
```

Observations:
- Autostart programs get a scope **in the same form** as gnome-shell (`app-gnome-<id>-<pid>.scope`). The only difference is the description text.
- On autostart the `GIO_LAUNCHED_DESKTOP_FILE` path is under `/etc/xdg/autostart/`, and `XDG_ACTIVATION_TOKEN`/`DESKTOP_STARTUP_ID` are **absent**.
- The parent of `gsd-disk-utility-notify` is `systemd --user` (12551), not gnome-shell.
- Without the user doing anything, 8 `dbus-*@0.service` were running. One is on a separate bus: `:1.20` (AT-SPI). So the part after `dbus-` is not a fixed `:1.2`.
- `gnome-software --gapplication-service` is not in the D-Bus form but in a fixed unit: `gnome-software.service`.

### S6 · Type `calc` in the Overview, Esc without opening anything (`raw/S6.txt`)

Initial state: none of the search providers were running, only `gnome-software` (13115). The user pressed Super, typed `calc`, pressed Esc without choosing a result and waited 15 s.

```
19:56:32.759 EXEC pid=14226  ["/usr/bin/sh" "/usr/libexec/ibus-engine-typing-booster" "--ibus"]   session.slice/org.freedesktop.IBus.session.GNOME.service
19:56:38.214 EXEC pid=14240  bwrap → glycin-svg                                                    session.slice/org.gnome.Shell@user.service
19:56:44.027 EXEC pid=14409  ["/usr/libexec/gnome-calculator-search-provider"]                    dbus-:1.2-org.gnome.Calculator.SearchProvider@0.service
19:56:44.026 EXEC pid=14410  ["/usr/bin/gnome-calendar" "--gapplication-service"]                  dbus-:1.2-org.gnome.Calendar@0.service
19:56:44.028 EXEC pid=14443  ["/usr/bin/gjs-console" "/usr/bin/gnome-characters" "--gapplication-service"]  dbus-:1.2-org.gnome.Characters@0.service
19:56:44.034 EXEC pid=14444  ["/usr/libexec/gnome-contacts-search-provider"]                       dbus-:1.2-org.gnome.Contacts.SearchProvider@0.service
19:56:44.042 EXEC pid=14446  ["/usr/bin/nautilus" "--gapplication-service"]                        dbus-:1.2-org.gnome.Nautilus@0.service
19:56:44.052 EXEC pid=14447  ["/usr/libexec/gnome-control-center-search-provider"]                dbus-:1.2-org.gnome.Settings.SearchProvider@0.service
19:56:44.066 EXEC pid=14448  ["/usr/bin/gnome-clocks" "--gapplication-service"]                    dbus-:1.2-org.gnome.clocks@0.service
19:56:44.059 EXEC pid=14452  ["/usr/lib64/firefox/firefox" "--dbus-service" "/usr/bin/firefox"]    dbus-:1.2-org.mozilla.firefox.SearchProvider@0.service
19:56:44.206 EXEC pid=14657  ["/usr/libexec/bluetooth/obexd"]                                       app.slice/obex.service
19:56:44.291 EXEC pid=14676  ["/usr/libexec/dconf-service"]                                         app.slice/dconf.service
19:56:44.360 EXEC pid=14690  ["/usr/bin/gjs" "-m" "/usr/libexec/org.gnome.NautilusPreviewer"]      dbus-:1.2-org.gnome.NautilusPreviewer@0.service
(parent 12551 systemd --user in all of them; all four <unset>)
19:56:54.085 EXIT pid=14409 code=0     (Calculator.SearchProvider, 10 s)
19:56:54.759 EXIT pid=14690 code=0     (NautilusPreviewer)
19:56:59.381 EXIT pid=14444 code=0     (Contacts)
19:56:59.384 EXIT pid=14448 code=0     (clocks)
19:56:59.447 EXIT pid=14443 code=0     (Characters)
19:57:01.506 EXIT pid=14446 code=0     (Nautilus, 17 s)
--- journalctl --user Started:
Dec 11 19:56:44.016670 localhost-live systemd[12551]: Started dbus-:1.2-org.gnome.Calculator.SearchProvider@0.service.
Dec 11 19:56:44.020128 localhost-live systemd[12551]: Started dbus-:1.2-org.gnome.Calendar@0.service.
Dec 11 19:56:44.023846 localhost-live systemd[12551]: Started dbus-:1.2-org.gnome.Characters@0.service.
Dec 11 19:56:44.026506 localhost-live systemd[12551]: Started dbus-:1.2-org.gnome.Contacts.SearchProvider@0.service.
Dec 11 19:56:44.029047 localhost-live systemd[12551]: Started dbus-:1.2-org.gnome.Nautilus@0.service.
Dec 11 19:56:44.034524 localhost-live systemd[12551]: Started dbus-:1.2-org.gnome.Settings.SearchProvider@0.service.
Dec 11 19:56:44.038865 localhost-live systemd[12551]: Started dbus-:1.2-org.gnome.clocks@0.service.
Dec 11 19:56:44.043447 localhost-live systemd[12551]: Started dbus-:1.2-org.mozilla.firefox.SearchProvider@0.service.
Dec 11 19:56:44.212984 localhost-live systemd[12551]: Started obex.service - Bluetooth OBEX service.
Dec 11 19:56:44.294008 localhost-live systemd[12551]: Started dconf.service - User preferences database.
Dec 11 19:56:44.350777 localhost-live systemd[12551]: Started dbus-:1.2-org.gnome.NautilusPreviewer@0.service.
--- processes matching after (19:57:34):
  14410 /usr/bin/gnome-calendar --gapplication-service        dbus-:1.2-org.gnome.Calendar@0.service
  14447 /usr/libexec/gnome-control-center-search-provider    dbus-:1.2-org.gnome.Settings.SearchProvider@0.service
  14452 /usr/lib64/firefox/firefox --dbus-service /usr/bin/firefox   dbus-:1.2-org.mozilla.firefox.SearchProvider@0.service
  14657 /usr/libexec/bluetooth/obexd                         obex.service
```

Observations:
- A single search made **8 D-Bus activations**. 4 of them (Calendar, Characters, Nautilus, clocks) started with the application's **own** bus name and with `--gapplication-service`. These are in the same form as applications the user opens.
- 50 s after the search ended, 4 processes were **still running without a window**: Calendar, the Settings search provider, firefox `--dbus-service`, obexd.
- There is about 6 s between the key press and the search providers starting (IBus 19:56:32, providers 19:56:44). What this gap comes from (the Overview opening, typing time) was not separated out: **not verified**.
- That `obex.service` was triggered by the search coincided in time twice (S3-search and S6). Which component started it was not determined: **not verified**.

## `systemd-cgls --user` (once, `raw/cgls.txt`, 251 lines)

```
$ ssh preppy-vm 'systemd-cgls --user --no-pager'
```

Taken at 19:57:46, right after S6. Excerpt: only `app.slice` and the gnome-shell part.

```
│   │ ├─session.slice
│   │ │ ├─org.freedesktop.IBus.session.GNOME.service
│   │ │ │ ├─12855 /usr/bin/ibus-daemon --panel disable
│   │ │ │ └─14226 /usr/bin/python3 /usr/share/ibus-typing-booster/engine/main.p…
│   │ │ ├─org.gnome.Shell@user.service
│   │ │ │ ├─12705 /usr/bin/gnome-shell --mode=user
│   │ │ │ ├─13393 /usr/bin/Xwayland :0 -rootless -noreset -accessx -core -auth …
│   │ │ │ └─13731 /usr/libexec/mutter-x11-frames
│   │ │ ...
```

For the `app.slice` part, see the file `raw/cgls.txt`. At that moment it contained `gnome-software.service`, `obex.service`, `dconf.service`, `app-gnome-org.gnome.SettingsDaemon.DiskUtilityNotify-12904.scope` and the `dbus-:1.2-…` services left over from S6.

## `org.gnome.Shell.Introspect.GetWindows` (SSH, once; `raw/introspect.txt`, complete)

```
### 19:57:46 env: DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus
$ gdbus call --session --dest org.gnome.Shell --object-path /org/gnome/Shell/Introspect --method org.gnome.Shell.Introspect.GetWindows
Error: GDBus.Error:org.freedesktop.DBus.Error.AccessDenied: GetWindows is not allowed
exit=1
```

For the corresponding source, see item 6 below.

## Candidate signals for telling background processes apart

| # | Signal | When it says "the user opened it" | Known exceptions (observed in this spike) |
|---|---|---|---|
| 1 | `XDG_ACTIVATION_TOKEN` / `DESKTOP_STARTUP_ID` (`environ`) | Filled on the gnome-shell spawn path, value `gnome-shell/<Name>/…` (S3b, S3-search). Absent on autostart (baseline). | **Never present in applications started through D-Bus** (S1, S5; also Ptyxis and Nautilus). The token is carried with the D-Bus `platform-data` (glib `gdesktopappinfo.c:3236-3237`). **Absent when launched from a terminal** (S4). Set only if `StartupNotify=true` in the `.desktop` (`gdesktopappinfo.c:3047-3056`). The token can pass from the application to its children: the variable is inherited; not observed in this spike, **not verified**. |
| 2 | `GIO_LAUNCHED_DESKTOP_FILE` (+`_PID`) | Spawned through a `.desktop`; path `/usr/share/applications/…` (S3b) | Also present on autostart, but the path is `/etc/xdg/autostart/…` (baseline). Absent on the D-Bus path and in the terminal. Another GIO client like Nautilus spawning an application that is **not DBusActivatable** (e.g. "Open With" → an application without D-Bus) probably leaves the same variable: not tried, **not verified**. `_PID` is `gio-launch-desktop`'s own pid; child processes inherit this variable with the wrong pid (`gio-launch-desktop.c:256`). |
| 3 | Unit type and name | `app-gnome-<AppID>-<PID>.scope` + the description "Application launched by gnome-shell" | **Autostart** uses the same form too; the only difference is the description "…by gnome-session-service" (baseline). On the D-Bus path there is no scope at all. The scope is created 29-52 ms after EXEC; the cgroup read at EXEC time is gnome-shell's (S3b). |
| 4 | `dbus-:<id>-<AppID>@N.service` and the AppID matching a `.desktop` file | S1, S5 | **Search** starts services with the same name (`org.gnome.Nautilus`, `org.gnome.Calendar`, `org.gnome.Characters`, `org.gnome.clocks`) (S6, S3-search). **Another application** can start them too (`NautilusPreviewer`; S5, S6). Session services (`Identity`, `OnlineAccounts`, `ScreenSaver`, …) are in the same form (baseline). `:<id>` is not always `:1.2` (`:1.20`, AT-SPI). `@N` is a counter. |
| 5 | Parent chain | `gnome-shell` → `gio-launch-desktop` → the application (S3b) | On the D-Bus path the parent is always `systemd --user`, no matter who asked (S1, S5, S6). Also `systemd --user` on autostart (baseline). `bash` in the terminal (S4). This is also the same as the terminal's own shell children (`grep`, `sed`, …). |
| 6 | argv `--gapplication-service` | none (does not distinguish) | The same argv in D-Bus applications opened by the user (S1, S5) and started by the search (S6). |
| 7 | Process lifetime | none (does not distinguish) | Some of the search providers exit within ~10-17 s (Calculator SP, Contacts, clocks, Characters, Nautilus). But Calendar, Settings SP, firefox `--dbus-service` and obexd stay (S6). System Monitor, opened by the user, exited after 3 s (S2b). |
| 8 | New process / `Started` line | none (a completeness problem) | A new window of the same application (S2a, S2b) leaves no trace at all. A second "opening" of an existing D-Bus application most likely leaves no trace either (`Activate` goes to the existing process): **not verified**. |

Summary: the process/systemd signals give a reliable "the user opened it" mark **only on the gnome-shell spawn path** (signals 1+2+3 together). On the D-Bus path (Text Editor, Nautilus, Ptyxis, System Monitor and probably most GNOME core applications), a user opening, a search opening and a service opened by another application **cannot be told apart**.

## Questions that can only be answered with window data

1. Is a `dbus-*-<AppID>@N.service` process an application the user opened, or a service started by search, a previewer or another application? (S1 = S5 = S6, the same on the process side.)
2. How many NORMAL windows does a process have, and when were they opened? (No event on the process side in S2a and S2b; directly related to K5.)
3. Is an application process running without a window (Calendar, firefox `--dbus-service`, gnome-software) visible to the user? Should it be recorded?
4. Which of the processes in the terminal scope opened a GUI window? (S4: `gnome-calculator` and `grep` are in the same scope and have the same parent.)
5. Did the user close the window? (In some applications the process exits (Text Editor, Nautilus). In some, the process may stay after the window closes: **not verified**.)
6. Which window did an activation token match? (`XDG_ACTIVATION_TOKEN` is tied to the window in the compositor. On the D-Bus path the token is only in the D-Bus message, not in `/proc`.)
7. The window's AppID and pid. `Introspect.GetWindows` was rejected over SSH. This information must either come from an extension, or unsafe mode is needed; unsafe mode was not tried in this spike because of the constraints.

## Sources

All sources were downloaded from the upstream tags matching the package versions on the VM (`curl`, 2026-12-11). The patches Fedora applies to these packages were not examined (see "Not verified").

1. **The systemd desktop integration document** — [systemd.io/DESKTOP_ENVIRONMENTS](https://systemd.io/DESKTOP_ENVIRONMENTS/). Copy read: `systemd/systemd` tag `v262`, [`docs/DESKTOP_ENVIRONMENTS.md`](https://github.com/systemd/systemd/blob/v262/docs/DESKTOP_ENVIRONMENTS.md). The relevant rule:
   > Application units should follow the scheme `app[-<launcher>]-<ApplicationID>[@<RANDOM>].service` or `app[-<launcher>]-<ApplicationID>-<RANDOM>.scope` … For scope files `<RANDOM>` is mandatory … The application ID can be retrieved by stripping the prefix and postfix.

   `app.slice`: "Contains all normal applications that the user is running". Observation: gnome-shell's scopes follow this rule (`<RANDOM>` = pid). **dbus-broker's `dbus-<unique>-<name>@N.service` units do not follow this rule** (no `app-` prefix). Still, they are under `app.slice`. Ptyxis's `ptyxis-spawn-<UUID>.scope` name does not follow the rule either.

2. **Where the `app-gnome-<id>-<pid>.scope` name is produced** — gnome-desktop `51.0` (package `gnome-desktop4/3-51.0`), [`libgnome-desktop/gnome-systemd.c#L81`](https://gitlab.gnome.org/GNOME/gnome-desktop/-/blob/51.0/libgnome-desktop/gnome-systemd.c#L81):
   ```c
   /* This needs to be unique, hopefully the pid will be enough. */
   unit_name = g_strdup_printf ("app-gnome-%s-%d.scope", task_data->name, task_data->pid);
   ```
   Name: if it starts with `/`, the basename; a `.desktop` suffix is trimmed; then it is escaped with `systemd_unit_name_escape` ([#L227-L235](https://gitlab.gnome.org/GNOME/gnome-desktop/-/blob/51.0/libgnome-desktop/gnome-systemd.c#L227)). If no description is given, `"Application launched by %s"`, `g_get_application_name()` ([#L237-L244](https://gitlab.gnome.org/GNOME/gnome-desktop/-/blob/51.0/libgnome-desktop/gnome-systemd.c#L237)). The "…by gnome-shell" and "…by gnome-session-service" texts in the journal come from here.

3. **gnome-shell's scope call and the D-Bus exception** — gnome-shell `51.1`, [`src/shell-global.c#L1176-L1203`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-global.c#L1176) (connected to the `GAppLaunchContext::launched` signal, [#L1238](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-global.c#L1238)):
   ```c
   /* If pid == 0 the application was launched through D-Bus
    * activation, therefore it's already in its own unit */
   if (pid == 0)
     return;
   ...
   gnome_start_systemd_scope (app_name, pid, NULL, NULL, NULL, NULL, NULL);
   ```
   The scope is requested **after** the process is spawned, asynchronously. The observed 29-52 ms delay is consistent with this. Spawn: [`src/shell-app.c#L1434-L1446`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/src/shell-app.c#L1434) (`g_desktop_app_info_launch_uris_as_manager_with_fds`; stdout/stderr go to the journal with `sd_journal_stream_fd`).

4. **The D-Bus or spawn decision and the environment variables** — glib `2.90.1`, `gio/gdesktopappinfo.c`:
   - [#L2071-L2084](https://gitlab.gnome.org/GNOME/glib/-/blob/2.90.1/gio/gdesktopappinfo.c#L2071): `app_id` is set only if `DBusActivatable=true` and the file name is a valid D-Bus name.
   - [#L3431-L3440](https://gitlab.gnome.org/GNOME/glib/-/blob/2.90.1/gio/gdesktopappinfo.c#L3431): `if (session_bus && info->app_id)` → `launch_uris_with_dbus` (`Activate`/`Open`, [#L3355](https://gitlab.gnome.org/GNOME/glib/-/blob/2.90.1/gio/gdesktopappinfo.c#L3355)), otherwise spawn.
   - [#L3036-L3056](https://gitlab.gnome.org/GNOME/glib/-/blob/2.90.1/gio/gdesktopappinfo.c#L3036): on the spawn path `GIO_LAUNCHED_DESKTOP_FILE`, and if `StartupNotify` is set, `DESKTOP_STARTUP_ID` + `XDG_ACTIVATION_TOKEN` (the same value).
   - [#L3236-L3237](https://gitlab.gnome.org/GNOME/glib/-/blob/2.90.1/gio/gdesktopappinfo.c#L3236): on the D-Bus path the token is put into `platform-data` (`desktop-startup-id`, `activation-token`), not into the environment.
   - [#L5307-L5325](https://gitlab.gnome.org/GNOME/glib/-/blob/2.90.1/gio/gdesktopappinfo.c#L5307): `.desktop` actions ("New Window" in S2b) are called with `org.freedesktop.Application.ActivateAction` for a DBusActivatable application.
   - [`gio/gio-launch-desktop.c#L256-L266`](https://gitlab.gnome.org/GNOME/glib/-/blob/2.90.1/gio/gio-launch-desktop.c#L256): `GIO_LAUNCHED_DESKTOP_FILE_PID=<its own pid>` is set, then `execvp`. This explains the two EXECs on the same pid.

5. **Where the `dbus-<unique>-<name>@N.service` name is produced** — dbus-broker `v37` (package `dbus-broker-37-9.fc45`), [`src/launch/service.c#L933-L948`](https://github.com/bus1/dbus-broker/blob/v37/src/launch/service.c#L933):
   ```c
   r = sd_bus_get_unique_name(launcher->bus_regular, &unique_name);
   ...
   r = systemd_escape_unit(&escaped_name, service->name);
   ...
   r = asprintf(&service->active_unit, "dbus-%s-%s@%"PRIu64".service",
                unique_name, escaped_name, service->instance++);
   ```
   `:1.2` is the launcher's unique name on the bus. Since the AT-SPI bus has a separate launcher, `:1.20` appears there. `@N` is a counter per service object; the `@4/@5/@6` increase in S1 and `@0` after logging in again are consistent with this. This path is used only if the `.service` file has no `SystemdService=` and has `Exec=` (the `active_data->unit` branch, [#L929](https://github.com/bus1/dbus-broker/blob/v37/src/launch/service.c#L929)). `gnome-software.service` and `obex.service` are examples of the other branch (the unit name comes from the service file).

6. **Introspect access control** — gnome-shell `51.1`. [`js/misc/introspect.js#L7-L10`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/misc/introspect.js#L7) (`APP_ALLOWLIST` = `org.freedesktop.impl.portal.desktop.gtk`, `…gnome`) and [#L135-L144](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/misc/introspect.js#L135) (`GetWindowsAsync` → `checkInvocation`). [`js/misc/util.js#L385-L408`](https://gitlab.gnome.org/GNOME/gnome-shell/-/blob/51.1/js/misc/util.js#L385): if not `global.context.unsafe_mode` and the sender is not in the allowlist, the error `"<method> is not allowed"` is returned. Exactly the same as the observed error text.

7. **The Ptyxis shell scope** — ptyxis `50.1` (`GNOME/ptyxis` archive), [`agent/ptyxis-run-context.c#L1140-L1146`](https://gitlab.gnome.org/GNOME/ptyxis/-/blob/50.1/agent/ptyxis-run-context.c#L1140): `systemd-run … --scope … --unit=ptyxis-spawn-%s.scope` (uuid).

## Not verified

- That the Fedora packages (`gnome-shell-51.1-1`, `gnome-desktop4/3-51.0-1`, `glib2-2.90.1-1`, `dbus-broker-37-9`, `ptyxis-50.1-6`) do not patch these files: **not verified**. The behaviour is consistent with the upstream code.
- Where gnome-session calls `gnome_start_systemd_scope` for autostart: not found in the source (in 51.0 the path `gnome-session/gsm-autostart-app.c` returned 404). That the description "Application launched by gnome-session-service" comes from the `g_get_application_name()` fallback is a **guess**: **not verified**.
- That no trace remains if an application started through D-Bus is clicked again in the grid while it is already running (no new process, `Activate` goes to the existing process): guessed by analogy with S2b, **not verified**.
- Which variables Nautilus leaves when it opens an application that is **not** DBusActivatable with "Open With": **not verified** (in S5 the target was a D-Bus application).
- That `obex.service` is triggered by the search, and that the `bwrap`/`glycin-svg` gnome-shell starts when the grid opens is the icon loader: inferred from the timing coincidence, **not verified**.
- Why `environ` could not be read at the `systemd-executor` stage (non-dumpable guess): **not verified**.
- That the token counter (`2604-13`, `2604-14`) increases with every launch by the shell: two samples, **not verified**.
- The traces of Flatpak applications (`app-flatpak-…`): not tried on the VM, **not verified**.
- The `GetWindows` result with the shell in unsafe mode: not tried because of the constraints.
- Cases where the process of an application the user opened stays after its window is closed (in this spike Text Editor, Nautilus, System Monitor and Ptyxis exited when the window closed): **not verified** as a general rule.

## Suggestion for the whiteboard (the whiteboard was not changed)

1. **Open question "Is the opened-by-hand distinction made from the process or from the window?" → from the window.** On the D-Bus path, the process/systemd side cannot tell a user opening apart from search and from another application (S1 = S5 = S6). Suggested criterion: "an AppID that opens a NORMAL window without `transient_for` during the recording". The process side should be used only for the **context** of that window (exe, argv, cwd, unit).
2. **B · Recording → rewriting the "opened by hand" distinction item is recommended:**
   - The unit name is **not a criterion for the distinction**, but a hint for the AppID. Observed forms:
     - `app-gnome-<AppID>-<PID>.scope`: gnome-shell **and** gnome-session autostart (the description text differs).
     - `dbus-:<bus-id>-<BusName>@<counter>.service`: D-Bus activation (user, search, another application, session services). `<bus-id>` is not fixed, `@N` is a counter.
     - `ptyxis-spawn-<UUID>.scope`: the terminal shell; GUI applications launched from it are here too.
     - A fixed `.service` (e.g. `gnome-software.service`).
   - The scope delay is now **verified** (29-52 ms; at EXEC time the cgroup is gnome-shell's). The cgroup read should be repeated at least ~100 ms after EXEC, or done when the window arrives.
   - `XDG_ACTIVATION_TOKEN` is a candidate for the environment allowlist, but it exists only on the spawn path. Matching it with a window needs the compositor side.
3. **The K5 risk gets stronger:** opening a new window in the same process (S2a, S2b) leaves **no trace at all** on the process side. The window count and opening order can only come from the compositor.
4. **K1 is supported:** `Introspect.GetWindows` returned `AccessDenied` over SSH (allowlist = portals; unsafe mode is restricted). An extension is needed for the window ↔ pid/AppID mapping. This can be added to the Risks table as "the Introspect API cannot be used (Spike 2)".
5. **Note for D · Resolution:** MIME/`.desktop` resolution must be done with the session environment (`XDG_CURRENT_DESKTOP=GNOME`). Without it `gnome-mimeapps.list` is skipped and the wrong default is chosen (S5). Whether this variable will be in the daemon's environment when it runs as a `systemd --user` service: **not verified**.
6. **Windowless D-Bus services:** user actions like search leave long-lived `--gapplication-service` processes without windows (Calendar, firefox `--dbus-service`). The assumption "a process started during the recording = an application to record" gives wrong results. The rule "processes without windows are dropped" is suggested for C · Normalization.
7. **"To verify on the VM":** the `systemd-cgls --user` item can be checked off (Spike 2: unit forms above). Suggested new items: "Nautilus 'Open With' with an application without D-Bus", "unit name of a Flatpak application", "clicking a running D-Bus application again in the grid".

## Changes left on the VM

- `~/Documents/preppy-s5.txt` (32 bytes, created with the user's permission). Not deleted.
- `~/spikes/02-launch-paths/launchwatch` (binary). The stop files were deleted by the program. At the end of the spike `pgrep launchwatch` → empty.
- The user logged out and back in before S6. The applications' own state files (recently opened files etc.) may have changed; not examined.
- No sudo, package installation or setting change was done. Shell unsafe mode was not used.

## Files

- `main.go`, `go.mod`: the listener program (`launchwatch`)
- `scenario.sh`: the scenario script (run on the VM with `bash -s`)
- `raw/S1.txt`, `raw/S2a.txt`, `raw/S2b.txt`, `raw/S3-search.txt`, `raw/S3b.txt`, `raw/S4.txt`, `raw/S5.txt`, `raw/S6-baseline.txt`, `raw/S6.txt`: the complete raw output of the scenarios
- `raw/cgls.txt`: `systemd-cgls --user` (once)
- `raw/introspect.txt`: the `GetWindows` attempt
- VM: `~/spikes/02-launch-paths/launchwatch` (sha256 `c4528f7a…d5d2`)
