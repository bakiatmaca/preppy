# Record – Requirements

## Goal

The user opens a recording with `Start`, opens applications by hand, and closes the recording with `Stop`. The daemon finds the NORMAL windows (K10) newly opened between these two moments. It writes them to disk as a versioned snapshot, in opening and stacking order, together with their window and process context. This recording will be the input of the later restore spec. No events are listened to during the recording; only two snapshots are taken (K12). If the shell restarts or there is an error with the extension, the recording does not produce corrupt data; the daemon tells the user about the situation.

## In scope

- CLI ↔ daemon methods: Start and Stop. The CLI message and exit code part deferred in the protocol spec (AC-108a/b, AC-109a…h; `specs/protocol/tasks.md` K-T1) is completed here.
- Start: the ids of the windows open at that moment and gnome-shell's `(pid, starttime)`; kept only in the daemon's memory.
- Stop: the windows are read at once → K10 filter → difference with the ids from Start → opening order by `stable_sequence` → stacking order.
- If the shell restarted, the recording counts as invalid and the user is told.
- Process context, only for the pids of the remaining windows, from `/proc/<pid>`: exe, argv, cwd, cgroup unit, tty, `tpgid`, parent chain.
- Monitor topology, from Mutter DisplayConfig: connector, vendor, product, serial.
- Privacy: masking secrets in argv before they are written to disk; an allowlist for environment variables; mapping serial devices to their `/dev/serial/by-id/` path.
- Normalization: a pure function (Start + Stop snapshots → net result), verified with golden file tests.
- Recording file: JSON with a versioned schema, written to a store in the user directory.
- Daemon life cycle: one open recording at a time; Stop without Start; the daemon restarting while a recording is open.

## Out of scope

- Restore: reopening applications, placing windows (a later spec; the extension has no placement method).
- Resolution and plan: design.md D (Layer 0/1) and E (confirmation screen).
- Event model, live monitoring: proc connector, window signals (K8, K12; v2).
- Windows opened and closed during the recording and processes without windows (invisible in the two-snapshot model).
- Matching several windows of the same process on restore (K5). The recording tells these windows apart by `get_id()`.
- Renaming and copying recordings. Several recordings, listing and deleting: `specs/profiles` (changed 2026-12-17 with the user's approval).
- Packaging: the systemd unit file, installation into `/usr/bin`, an end-to-end test with the real `/usr` paths (K-T2).
- Window title: not recorded in v1 (the protocol spec excludes the title; the title may leak secrets).
- A timeout between Start and Stop: none. The open recording is only in the daemon's memory (FR-214).
- Weeding out windows that were open before Start and are hidden and shown again during the recording: they count as "new"; removing them is the job of the E · confirmation screen.

## Requirements

- **FR-201** On a Start call the daemon must run the extension check (`internal/daemon` Begin) (MUST). If it succeeds, it must keep all current window ids and the shell `(pid, starttime)` in memory only and return success. If it fails, it must not open a recording and must return the result from protocol.md §5.2.
- **FR-202** A Start that comes while a recording is open must be rejected with a separate result (MUST); the open recording must not change.
- **FR-203** A Stop that comes with no open recording must be rejected with a separate result (MUST); nothing must be written to disk.
- **FR-204** Stop must call the extension exactly once (`GetWindows`) (MUST) and keep only the windows whose `window_type` is NORMAL, that have no `transient_for` value (K10) and whose id is not in the set from Start. Windows of the preppy GUI (`gtk_application_id` `io.github.bakiatmaca.Preppy.Gui` or `app_id` `io.github.bakiatmaca.Preppy.Gui.desktop`) must be dropped as well (gui FR-813; changed 2026-12-18 with the user's approval).
- **FR-205** The windows in the recording must be in ascending `stable_sequence` order (MUST); each window must carry its stacking order at Stop in a separate field.
- **FR-206** If the shell `(pid, starttime)` at Stop differs from the one at Start, the recording must count as invalid (MUST): no file must be written, the recording must be closed, and a separate result and a "restart the recording" message must be returned.
- **FR-207** The daemon must read `/proc` only for the pids of the windows left in the recording and their parent chain (MUST): exe, argv, cwd, cgroup unit, tty, `tpgid`, parent chain. Only argv (masked, FR-209), cwd, the environment allowlist (FR-210), `serial_unmapped` (FR-211), pid and start time are **written** (schema 3, security audit P-02, changed 2026-12-16 with the user's approval); the other fields are only read. If the pid's start time changed during the read (pid reused), nothing is kept for it. A field that cannot be read must be written with the "absent" value; this must not stop the recording. `wm_class` is not written either (F-12), except for a window whose process runs in a toolbox container (toolbox-apps FR-702). The daemon also reads `root/run/.containerenv` of the pid and writes the container name from its `name=` line (toolbox-apps FR-701; schema 4; changed 2026-12-18 with the user's approval). Monitor serials (in the topology and in each window's monitor) are written as `h1:` + the first 16 hex digits of HMAC-SHA256(key = `/etc/machine-id`, serial); restore hashes the current serials the same way for a schema 3 file (F-07).
- **FR-208** The monitor topology (connector, vendor, product, serial) must be read from DisplayConfig (MUST). If it cannot be read, the recording must still be written, the field must get the "absent" value and the CLI must show a warning.
- **FR-209** argv values that match secret patterns must be replaced with `***` before being written to disk (MUST); the unmasked value must not be in any file or log. The patterns are kept in data tables in `internal/redact` (extended 2026-12-16, security audit P-01, with the user's approval):
  - options whose name contains `password`, `passwd`, `pass`, `token`, `secret`, `apikey`, `api-key`, `api_key`, `auth`, `credential`, `cookie`, `bearer`, `private-key`, `privatekey`, `private_key`, `access-key` or `access_key`, or is exactly `key` or `otp` (case-insensitive; the `--x=value` and `--x value` forms; the next argument is masked unless it is a long option `--…`);
  - `NAME=value` arguments whose `NAME` (an environment variable name) contains one of the names above (`env PGPASSWORD=… cmd`);
  - the password of `-u`/`--user`/`--proxy-user`/`-U` `user:password`;
  - `-pSECRET` of `mysql`, `mysqldump`, `mysqladmin`, `mariadb`, `mariadb-dump`, `mariadb-admin`, and `sshpass -p SECRET`;
  - the value of the HTTP headers `Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key`, `X-Auth-Token`, `Private-Token` anywhere in an argument;
  - in URLs: the password of `user:password@` (up to the last `@` before the path), a token-like user part without password (16 or more token characters: `https://TOKEN@host`), and the values of the query parameters `access_token`, `refresh_token`, `id_token`, `token`, `auth`, `api_key`, `apikey`, `key`, `secret`, `client_secret`, `password`, `passwd`, `sig`, `signature`, `x-amz-signature`, `x-amz-credential`, `code`.
- **FR-207a** For password managers and authenticators (a fixed table of application ids in `internal/record/private.go`, e.g. `org.keepassxc.KeePassXC`, `com.bitwarden.desktop`, `org.gnome.World.Secrets`) and for processes started as a private browser window (`--private-window`, `--incognito`, …), the process context (`process`) must not be written; the window itself is recorded (MUST; security audit F-05, added 2026-12-16 with the user's approval). On restore such an application is started without arguments.
- **FR-210** Only the keys in the allowlist must be recorded from the environment variables (MUST): `LANG`, `LC_*`, `XDG_CURRENT_DESKTOP`, `GDK_BACKEND`, `QT_QPA_PLATFORM`, `MOZ_ENABLE_WAYLAND`, `GTK_THEME`. The list is kept in a single data table.
- **FR-211** Serial device paths in argv (`/dev/ttyUSB*`, `/dev/ttyACM*` etc.) must be mapped to their `/dev/serial/by-id/` counterpart (MUST). If there is no counterpart, the path must be written as is and flagged in the recording.
- **FR-212** Normalization must be a pure function (MUST): it must use no bus, clock or file system; it must produce byte-for-byte the same output for the same input. It must be verified with golden file tests.
- **FR-213** The recording file of the default profile must be `recording.json` under `$XDG_STATE_HOME/preppy/` (`~/.local/state/preppy/` if not set); named profiles: profiles FR-602 (changed 2026-12-17 with the user's approval) (MUST; moved from `$XDG_CONFIG_HOME/preppy/` on 2026-12-16, security audit P-04). Restore reads the old place when the new one has no file; a successful Stop that writes the default profile removes the file at the old place. A new recording overwrites the previous one of the same profile, unless it is added to the profile (profile-edit FR-907; changed 2026-12-21 with the user's approval). The file must be JSON with a `schema_version` field (2 with FR-219, 3 with FR-207 / FR-217 of 2026-12-16) and must be written atomically (temporary file + rename): if writing is interrupted, the previous file must not be corrupted.
- **FR-213a** The recording file must be written deterministically (MUST): 2-space indentation, fixed key order, UTF-8, a trailing newline. The only time-dependent field is the top-level `recorded_at`; the same input must give a byte-for-byte identical file except for `recorded_at`.
- **FR-213b** If the recording file cannot be written (the directory could not be created, disk full, no permission, rename error), a separate result (`RecordWriteFailed`) must be returned (MUST); the message must contain the operating system error, the previous recording must not be corrupted, no temporary file must be left and the recording must be closed.
- **FR-214** If the daemon restarts while a recording is open, the open recording must be lost (MUST); the next Stop must return the result of FR-203.
- **FR-214a** If no window is left after FR-204 at Stop, a separate result (`NothingRecorded`) must be returned (MUST); no file must be written, the previous recording must not be corrupted and the recording must be closed.
- **FR-217** Stop must read the child processes of each window process in the recording that have a controlling terminal (MUST): tty, cwd and `tpgid`; only the shell pid and its cwd are written. The command line of the foreground process is **not** read (schema 3, security audit P-02). If a process has several windows and several terminal child processes, all of them must be recorded and flagged as "match ambiguous". This is the only exception to the `/proc` reading limit of FR-207 (pid and parent chain only).
- **FR-218** If there is a window with the AppID `org.gnome.Nautilus`, Stop must read the `org.freedesktop.FileManager1.OpenWindowsWithLocations` property (MUST); if the locations can be matched to the window, they must be written to that window. If the property does not exist or cannot be read, the recording must still be written, the location must get the "absent" value and the CLI must show a warning. Matching (changed 2026-12-18 with the user's approval; Spike 07):
  - With extension `Version ≥ 2` a window gets the list whose key equals its `gtk_window_object_path` (`docs/protocol.md` §2.3), with any number of Nautilus windows. The list is the window's tabs in tab order and is written as it is.
  - With an older extension, the list is assigned only when there is exactly one Nautilus top-level window and exactly one list; otherwise every Nautilus window is "match ambiguous".
  - A Nautilus window that gets no list (ambiguous, or no list with its path) has no location; Stop then gives one warning that names the number of such windows and says that they will open at the default folder. The `gtk_window_object_path` itself is not written to the recording (no schema change).
- **FR-219** For each monitor the monitor topology must also carry the logical position (x, y), the logical size, the scale, the rotation and whether it is primary (MUST; DisplayConfig `GetCurrentState` logical monitors). With these fields `schema_version` becomes 2. If it cannot be read, as in FR-208: "absent" + a warning.
- **FR-220** Cancel (added 2026-12-18 with the user's approval; gui FR-816): the daemon must publish `RecordCancel()` (CLI interface v1.6) (MUST). It closes the open recording without calling the extension and without writing or removing any file; with no open recording the result is `NoRecording` (14). `ppsave cancel` (`preppy save cancel`) must call it and print "Recording discarded." (exit 0); against a daemon older than 1.6 it exits with 7 and calls nothing.
- **FR-215** For Start and Stop, the CLI must give a separate exit code and message for every result (FR-201…FR-206, FR-213b, FR-214a, protocol.md §5.2) (MUST). Finalizing the codes: Open questions.
- **FR-216** Start must be called with the command `preppy save start` and Stop with `preppy save stop` (MUST). `preppy save forget` removes the recording file at the new and at the old place (FR-213), without the daemon; it prints each removed path, or "No recording to remove.", exit code 0 (security audit P-04). The shortcut `ppsave <arguments>` must give the same output and exit code as `preppy save <arguments>`. `preppy save stop` and `preppy save forget` take an optional profile name (profiles FR-603, FR-607). (`preppy restore` / `pprestore` for restore are defined in the restore spec.)

## Acceptance criteria

Test environments:
- Daemon logic: unit tests with a fake extension and a fake `/proc`.
- Tests that need a bus: `tools/vm-bus-test.sh`.
- End to end: nested headless shell (K11).

- **AC-201a** (FR-201)
  - Given: the extension returns 2 windows.
  - When: Start.
  - Then: success is returned; 2 ids and the shell `(pid, starttime)` are in memory; no file was written to disk.
- **AC-201b** (FR-201)
  - Given: the extension is not installed.
  - When: Start.
  - Then: `ExtensionMissing` is returned; a following Stop gives the result of FR-203.
- **AC-202** (FR-202)
  - Given: a recording is open.
  - When: Start.
  - Then: a separate result is returned; the id set in memory did not change.
- **AC-203** (FR-203)
  - Given: no recording is open.
  - When: Stop.
  - Then: a separate result is returned; the content of the recording directory is the same as before.
- **AC-204a** (FR-204)
  - Given: {1,2} open at Start; {1,2,3,4} open at Stop; 3 NORMAL, 4 DIALOG.
  - When: Stop.
  - Then: only 3 is in the recording.
- **AC-204b** (FR-204)
  - Given: at Stop the new window 5 is NORMAL but has `transient_for` filled.
  - When: Stop.
  - Then: 5 is not in the recording.
- **AC-204c** (FR-204)
  - Given: the fake extension counts calls.
  - When: Stop.
  - Then: `GetWindows` was called exactly once.
- **AC-205** (FR-205)
  - Given: the new windows come in the order seq 9, 5, 7; the stacking order is different.
  - When: Stop.
  - Then: the recording order is 5, 7, 9; the stacking order field of each record matches the order in the extension.
- **AC-206** (FR-206)
  - Given: the shell's starttime changed between Start and Stop.
  - When: Stop.
  - Then: a separate result and a "restart the recording" message are returned; no file was written; the next Stop gives the result of FR-203.
- **AC-207a** (FR-207)
  - Given: pid 100 is in the recording; the fake `/proc` has pid 100, 200 and 100's parent 50.
  - When: Stop.
  - Then: 100 and 50 were read, 200 was not (checked with a read log).
- **AC-207b** (FR-207)
  - Given: the `cwd` field of pid 100 cannot be read (EACCES).
  - When: Stop.
  - Then: the recording was written; `cwd` has the "absent" value; the other fields are filled.
- **AC-208** (FR-208)
  - Given: DisplayConfig returns an error.
  - When: Stop.
  - Then: the recording was written; the monitor field has the "absent" value; the CLI showed a warning, exit code 0.
- **AC-209** (FR-209)
  - Given: argv contains `--password=s3cr3t`, `--API-Key k3y` and `https://u:p4ss@host/x`.
  - When: Stop.
  - Then: `s3cr3t`, `k3y`, `p4ss` do not appear in the recording file or the daemon log; argv has `--password=***`, `--API-Key`, `***`, `https://u:***@host/x`.
- **AC-210** (FR-210)
  - Given: the process environment has `PATH`, `SECRET_KEY`, `WAYLAND_DISPLAY`, `LANG` and `LC_TIME`.
  - When: Stop.
  - Then: only `LANG` and `LC_TIME` are in the recording.
- **AC-211a** (FR-211)
  - Given: argv contains `/dev/ttyUSB0` and its by-id counterpart exists.
  - When: Stop.
  - Then: the by-id path is written in the recording.
- **AC-211b** (FR-211)
  - Given: argv contains `/dev/ttyUSB0`, with no by-id counterpart.
  - When: Stop.
  - Then: `/dev/ttyUSB0` was written as is and flagged.
- **AC-212** (FR-212)
  - Given: golden input files (Start + Stop JSON).
  - When: normalization is run twice.
  - Then: both outputs are byte-for-byte identical to the expected golden file.
- **AC-213a** (FR-213)
  - Given: a successful recording.
  - When: Stop.
  - Then: the file is valid JSON and has a `schema_version` field.
- **AC-213b** (FR-213)
  - Given: a previous recording file exists; a write error is injected before the rename.
  - When: Stop.
  - Then: the previous file stayed byte-for-byte the same; no temporary file was left behind.
- **AC-213c** (FR-213)
  - Given: `XDG_STATE_HOME` is not set; there is a previous recording under `~/.local/state/preppy/` and an old one under `~/.config/preppy/`.
  - When: a successful Stop.
  - Then: the recording was written to the same file under `~/.local/state/preppy/`; there is no other recording file in the directory; the content is the new recording; the file under `~/.config/preppy/` was removed.
- **AC-213d** (FR-213a)
  - Given: the same golden input.
  - When: the recording is written twice.
  - Then: the two files are byte-for-byte identical except for the `recorded_at` line; indentation is 2 spaces; the file ends with a newline.
- **AC-213e** (FR-213b)
  - Given: a previous recording file exists; the recording directory is read only.
  - When: Stop.
  - Then: `RecordWriteFailed` is returned, the message contains the operating system error; the previous file is byte-for-byte the same; there is no temporary file; the next Stop gives the result of FR-203.
- **AC-214** (FR-214)
  - Given: a recording is open.
  - When: the daemon is restarted, then Stop.
  - Then: the result of FR-203 is returned.
- **AC-214a** (FR-214a)
  - Given: a previous recording file exists; no new NORMAL window was opened between Start and Stop.
  - When: Stop.
  - Then: `NothingRecorded` is returned; the previous file is byte-for-byte the same; the next Stop gives the result of FR-203.
- **AC-217a** (FR-217)
  - Given: the window's process is 100; the child process 101 has tty `pts/0` and cwd `/x`.
  - When: Stop.
  - Then: the terminal context of that window in the recording has the shell pid 101 and `/x` (no tty, `tpgid` or foreground command, schema 3).
- **AC-217b** (FR-217)
  - Given: process 100 has two windows and two terminal child processes.
  - When: Stop.
  - Then: both terminal contexts were recorded and are flagged "match ambiguous".
- **AC-218a** (FR-218)
  - Given: the fake FileManager1 returns `{"/w1": ["file:///home/u/Documents"]}`; there is a Nautilus window in the recording.
  - When: Stop.
  - Then: `file:///home/u/Documents` is in the recording.
- **AC-218b** (FR-218)
  - Given: `OpenWindowsWithLocations` returns an error.
  - When: Stop.
  - Then: the recording was written; the location is "absent"; the CLI showed a warning, exit code 0.
- **AC-218c** (FR-218)
  - Given: extension `Version` 2; three Nautilus windows with `gtk_window_object_path` `/w1`, `/w2`, `/w3`; the fake FileManager1 returns `{"/w1": ["file:///a"], "/w2": ["file:///b", "file:///c"], "/w3": ["file:///d"]}`.
  - When: Stop.
  - Then: each window has its own list (`/w2` → `["file:///b", "file:///c"]` in this order); no window is ambiguous; no warning.
- **AC-218d** (FR-218)
  - Given: extension `Version` 1; two Nautilus windows; the fake FileManager1 returns two lists.
  - When: Stop.
  - Then: both windows are "match ambiguous" and have no location; the CLI showed one warning naming 2 windows, exit code 0.
- **AC-219** (FR-219)
  - Given: DisplayConfig returns one logical monitor: (0,0), scale 1.25, primary, `Virtual-1` 1920×1080.
  - When: Stop.
  - Then: `schema_version` 3 in the recording; the monitor has x 0, y 0, scale 1.25, primary true and the logical size 1536×864.
- **AC-220** (FR-220)
  - Given: an open recording; a new window was opened after Start; profile files exist.
  - When: `ppsave cancel`.
  - Then: exit 0, "Recording discarded."; no profile file changed; the extension was not called; the next `ppsave stop` gives `NoRecording` (14) and the next `ppsave start` succeeds. Given: no open recording. Then: `ppsave cancel` gives `NoRecording` (14).
- **AC-215** (FR-215)
  - Given: each result of FR-201…FR-206 and protocol.md §5.2 is produced in turn.
  - When: CLI Start or Stop.
  - Then: the exit codes of all results differ from each other and no message is empty.
- **AC-216** (FR-216)
  - Given: each result case of AC-215.
  - When: `ppsave start|stop` and `preppy save start|stop` are run in the same case.
  - Then: the stdout, stderr and exit code of the two commands are the same.

## Open questions

- ~~**FR-218:** matching the window paths in the `OpenWindowsWithLocations` output (`/org/gnome/Nautilus/window/N`) with the compositor's window ids.~~ **Answer (2026-12-18, Spike 07):** `Meta.Window.get_gtk_window_object_path()` returns the same path on Wayland; the extension sends it from v1.2 (`gtk_window_object_path`). With an older extension the match stays ambiguous with several Nautilus windows.
