# preppy daemon and CLI: security and privacy audit

> **Follow-up (2026-12-16):** the status of each finding (fixed, partly fixed, open) is in `preppy/SECURITY_FIXES.md`.

Scope: the Go code in `preppy` (`cmd/preppy`, `cmd/preppyd`, `internal/...`), `data/`, `Makefile`, `packaging/preppy.spec`, `go.mod`. The extension (`preppy-shell-extension`) was read only where the protocol boundary required it. No code was changed. `go vet ./...` and `go test ./...` pass. `govulncheck` is not installed on this machine, so it was not run.

Date: 2026-12-16. Commit: `8f3e310` (working tree has uncommitted `README.md` and the untracked `ins_out_on_encapsule_f45.txt`).

## Summary

The daemon is small and generally careful. It never runs a shell. Programs are started from an argv array built from the `.desktop` `Exec=` key, not from the recorded command line. Window titles are not collected. Environment variables go through an allowlist. The recording is written atomically with mode 0600. There is no logging of session data. The extension response is type-checked before use.

The main weaknesses:

1. **The daemon's D-Bus API has no caller check.** Any peer on the session bus can call `RestorePlan` and then `RestoreRun`. That launches applications without the CLI's "Continue? [y/N]" step (design Principle 6), and the plan (document paths, terminal cwds, Nautilus folders) is returned to that peer.
2. **The desktop id taken from `recording.json` is joined into a path without validation.** An `app_id` such as `../../../../../tmp/x.desktop` makes the daemon load any file as the `.desktop` entry and run its `Exec=`. A tampered or shared recording therefore becomes arbitrary command execution, gated only by the plan confirmation.
3. **Secret masking (FR-209) misses common forms**, such as `-pSECRET`, `-H "Authorization: Bearer …"`, `curl -u user:pass`, `TOKEN=… cmd`, URL query tokens and `https://TOKEN@host`. Terminal foreground command lines are stored as well.

| ID | Severity | Category | Title | Location |
|---|---|---|---|---|
| V-01 | Medium | Vulnerability | No caller authentication on `io.github.bakiatmaca.Preppy1`: any session-bus peer can run a restore without the user's confirmation | `internal/service/service.go:61-77,140-177`; `internal/daemon/restorer.go:230-251` |
| V-02 | Medium | Vulnerability | Path traversal: `app_id` / `sandboxed_app_id` / `gtk_application_id` from `recording.json` choose any file as the `.desktop` whose `Exec=` is run | `internal/resolve/resolve.go:239-251`; `internal/resolve/desktop.go:80-96`; `internal/record/load.go:180-221` |
| P-01 | Medium | Privacy | Secret masking (FR-209) misses common secret forms; unmasked secrets are written to `recording.json` | `internal/redact/redact.go:369-420` |
| V-03 | Low | Vulnerability | The CLI prints untrusted strings (paths, `Exec`, URIs, D-Bus error bodies) to the terminal unescaped: escape-sequence injection and spoofing of the confirmation plan | `cmd/preppy/restore.go:143-160,193-196`; `cmd/preppy/main.go:134-137` |
| V-04 | Low | Vulnerability | A tampered recording passes attacker-chosen URIs, folders and a terminal cwd to applications (network fetches such as `smb://`, shell started in a hostile directory) | `internal/resolve/documents.go:309-319`; `internal/resolve/resolve.go:146-151,209-235`; `internal/launch/launch.go:99-104` |
| V-05 | Low | Vulnerability | `recording.json` is read with no size limit and no regular-file check (a FIFO hangs `RestorePlan` and keeps `RestoreActive` set) | `internal/daemon/restorer.go:171,245`; `cmd/preppyd/main.go:131` |
| P-02 | Low | Privacy | Over-collection: terminal foreground command lines, exe, parent chain, tty, cgroup unit and monitor serials are stored, but restore never uses them | `internal/record/normalize.go:105-139,237-279`; `internal/procctx/terminal.go:61-66` |
| P-03 | Low | Privacy | `RestorePlan` and `RecordStop` return document paths, cwds, folders and the home path to any session-bus peer | `internal/service/service.go:61-67,93-103` |
| P-04 | Low | Privacy | Recording stored unencrypted in `$XDG_CONFIG_HOME` (often synced/backed up), kept forever, and the mode of an existing directory is not enforced | `internal/record/store.go:31-44,105-115` |
| P-05 | Low | Privacy | `make dist` packs untracked, non-ignored files into the release tarball (currently `ins_out_on_encapsule_f45.txt`; this report too) | `Makefile:84-95` |
| V-06 | Info | Vulnerability | systemd user unit has no hardening; directives on it would also be inherited by restored applications | `data/preppyd.service.in:7-10`; `internal/launch/launch.go:208-224` |
| P-06 | Info | Privacy | PID reuse between `GetWindows` and the `/proc` read can record an unrelated process's command line and cwd; `start_time` is stored but not checked | `internal/daemon/recorder.go:252-268`; `internal/procctx/procctx.go:72-99` |
| I-01 | Info | Vulnerability | Supply chain: one direct dependency; `golang.org/x/sys v0.27.0` is old but unused by the build; `govulncheck` not run | `go.mod:5-7` |

Counts: Critical 0, High 0, Medium 3, Low 7, Info 3.

---

## V-01: No caller authentication on the daemon's D-Bus API (Medium, CONFIRMED in code; Flatpak reachability PLAUSIBLE, depends on the app's permissions)

**Description.** `service.Start` exports `RecordStart`, `RecordStop`, `RestorePlan` and `RestoreRun` on the session bus. None of them looks at the sender (`dbus.Sender`), checks a uid or pid, or uses polkit. The only protection on `RestoreRun` is the plan id, and `RestorePlan` returns that id to whoever calls it. The confirmation the design depends on ("the daemon starts nothing without seeing a confirmation", `docs/protocol.md` §3.2, Principle 6) is enforced only by the CLI, not by the daemon.

**Who can reach it.**
- Other local users: no. The session bus socket is in `$XDG_RUNTIME_DIR` (0700), and dbus-broker's session policy admits only the owning uid. Root can.
- Any unsandboxed process of the same user: yes. That is not a security boundary (`docs/protocol.md` §2.2 says the same for the extension).
- Flatpak apps: the default filtered bus (xdg-dbus-proxy) cannot reach `io.github.bakiatmaca.Preppy`. Apps with `--socket=session-bus` (unfiltered) or `--talk-name=io.github.bakiatmaca.*` can. D-Bus activation (`data/io.github.bakiatmaca.Preppy.service.in`) means the caller does not need the daemon to be running already.
- Name squatting: any same-user process can own `io.github.bakiatmaca.Preppy` before preppyd starts (`RequestName` with `DoNotQueue`, `service.go:170`). The CLI would then talk to the impostor (see V-03 for what an impostor can print).

**Exploit scenario.** A peer with session-bus access calls `RestorePlan()` and then `RestoreRun(<id>)`. Every application in the recording is launched and every recorded document is opened, with no prompt. The peer can also call `RestorePlan` repeatedly: each call replaces the stored plan (`restorer.go:222-225`), so a user's `RestoreRun` fails with `PlanStale` (a nuisance DoS). It can also call `RecordStart` and `RecordStop` to overwrite the user's `recording.json` with the current windows. Combined with V-02, a peer that can also write `recording.json` gets arbitrary command execution outside a sandbox without any visible prompt. A Flatpak app that already has `--socket=session-bus` and home write access can usually escape by other means, so the increase in risk is mainly that the design's confirmation guarantee does not hold.

**Evidence.**
```go
// internal/service/service.go:71-72
func (m methods) RestoreRun(planID string) (results []map[string]dbus.Variant, warnings []string, err *dbus.Error) {
	rs, warns, r := m.res.Run(planID)
// internal/daemon/restorer.go:239-244 — the only checks
	case sp == nil || sp.id != id:
		return nil, nil, extproto.PlanStale("unknown plan")
	case r.deps.Now().Sub(sp.at) > PlanTTL:
```

**Fix suggestion.**
- Add a `dbus.Sender` parameter to the methods. Resolve it with `GetConnectionUnixUser` and `GetConnectionUnixProcessID` (or better, `GetConnectionCredentials`, which includes the pidfd on recent dbus-broker).
- Reject other uids.
- Reject peers whose `/proc/<pid>/root` is not `/`, or whose cgroup is `app-flatpak-*`, or that are identified as sandboxed via `/.flatpak-info`.
- Bind the plan id to the sender's unique name: `RestoreRun` should be accepted only from the connection that called `RestorePlan`.
- Optionally allowlist the CLI executable, like the extension does. That is not a boundary against same-user code, but it does exclude sandboxed peers.

This changes the daemon's own contract (`docs/protocol.md` §3), so it needs the user's approval (AGENTS.md).

---

## V-02: Desktop id from the recording is used as a path, with traversal (Medium, CONFIRMED)

**Description.** At restore, `desktopID` takes `app_id`, or else `sandboxed_app_id`/`gtk_application_id` + `.desktop`, straight from `recording.json`. `findDesktop` joins it with `path.Join(apps, cand)`. `path.Join` cleans `..`, so the result can leave the `applications/` directory, and `rel()` turns it into a valid `os.DirFS("/")` path. `record.Load` validates only `schema_version`, `recorded_at` and `order`. The file's `Exec=` then becomes `l.Argv` and is started by `StartProcess`.

I checked the path arithmetic with Go:
`path.Join("/home/u/.local/share/applications", "../../../../../tmp/evil.desktop")` → `/tmp/evil.desktop` → `rel` → `tmp/evil.desktop`.

In a live recording, `app_id` comes from `Shell.WindowTracker.get_window_app().get_id()` (`preppy-shell-extension/extension.js:157`), which is a real desktop id or `window:N`. Only a **modified or imported** recording can contain a traversal id. Sharing or restoring a session file from elsewhere is a natural use of a "recipe".

**Exploit scenario.**
1. The attacker gets a victim to use a crafted `recording.json` (for example "my dev setup", copied into `~/.config/preppy/`), or uses any process that can write that file (see V-01 for the no-prompt path).
2. The file contains `"app_id": "../../../../../../home/victim/Downloads/x.desktop"`, and the attacker also delivers `x.desktop` with `Exec=sh -c "…"`.
3. `pprestore --yes`, or a peer as in V-01, runs it. With the interactive prompt, the command is shown, but V-03 lets the attacker hide it.

**Evidence.**
```go
// internal/resolve/resolve.go:240-244
	if w.AppID != nil && *w.AppID != "" {
		...
		return *w.AppID, ""
// internal/resolve/desktop.go:84-85
			p := path.Join(apps, cand)
			data, err := fs.ReadFile(root, rel(p))
```

**Fix suggestion.**
- Validate the desktop id before use. It must not contain `/`, must not start with `.`, and must end in `.desktop`. Ideally it should match the desktop-file-id grammar (D-Bus well-known name characters plus `-`).
- After joining, check that the cleaned path still has the `applications/` directory as its prefix.
- Validate `sandboxed_app_id` and `gtk_application_id` the same way, as D-Bus names.
- Also consider `os.OpenRoot` (Go 1.24+) on each data directory, which rejects escapes, symlinks included.

---

## P-01: Secret masking misses common forms (Medium, CONFIRMED; matches spec FR-209 as written, so the gap is in the spec)

**Description.** `redact.Argv` masks only:
- values of options whose name contains one of 8 substrings (`--name=value` and `--name value`);
- the password part of `scheme://user:password@`.

Everything else in a process's argv, and in each terminal's foreground process argv (FR-217), is written to disk as is.

Forms that are not masked (all confirmed by reading `isSecretOption` and `urlCredentials`):
- short options: `mysql -uroot -pHunter2`, `sshpass -p Hunter2`. `-p` has the name `p`, which does not contain any of the substrings.
- secrets inside a value whose option name is innocent: `curl -H "Authorization: Bearer eyJ…"`, `--header=Authorization:…`, `curl -u user:pass`, `--cookie session=…`, `--key`, `--private-key`, `--credentials`, `--bearer`, `--otp`.
- environment-style assignments in argv: `env AWS_SECRET_ACCESS_KEY=… cmd`, `PGPASSWORD=x`. These do not start with `-`, so they are not treated as options.
- tokens in URLs outside userinfo: `https://host/?access_token=…`, `https://ghp_xxx@github.com/…` (userinfo with no colon), `https://user:p@ss@host` (an unencoded `@` leaves part of the password).
- a secret value that starts with `-`: `--password -x9!` (`maskNext` is skipped).

**Leak scenario.** The user has `mysql -pProdPass` or `curl -H 'Authorization: Bearer …'` running in a terminal, or a GUI app started with a token on its command line, when running `ppsave stop`. The secret is stored in `recording.json` under `terminals[].foreground` or `process.argv`. The file is then kept indefinitely (P-04) and returned to any bus peer through the plan `command` (P-03; `Command` is masked by the same function).

**Evidence.**
```go
// internal/redact/redact.go:369,373
var secretNames = []string{"password", "passwd", "pass", "token", "secret", "apikey", "api-key", "auth"}
var urlCredentials = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://[^/@:\s]*):[^/@\s]*@`)
// :385 — the next argument is not masked if it starts with "-"
		if maskNext && !strings.HasPrefix(a, "-") {
```

**Fix suggestion.**
- Prefer data minimization: restore uses only `process.argv` (for documents) and `process.cwd` and terminal `cwd` (see P-02). Do not store `terminals[].foreground` at all. Store argv only for windows whose `.desktop` `Exec` has a `%f/%F/%u/%U` code, and store only the parts that `documents()` would keep.
- If argv must be stored, extend the table. Add `NAME=value` arguments with secret-like names, header values (`Authorization:`, `Cookie:`), `-u user:pass`, the query parameters `token|key|secret|sig|password|auth`, userinfo without a password, and `-p<value>` for known tools.
- Make the userinfo regex match up to the last `@` before the host.

Both changes alter FR-209, so ask the user and update `specs/record/requirements.md`.

---

## V-03: Terminal escape and control-character injection in CLI output (Low, CONFIRMED)

**Description.** The CLI prints these strings directly with `%s`, with no filtering of control characters:
- plan `command`;
- `documents` (file paths and URIs);
- `reason` and `detail`;
- warnings, which include `.desktop` paths, cwd paths, D-Bus error bodies from other applications (`callError`) and Nautilus URIs;
- the `RecordStop` path.

File names may contain ESC, CR and newlines, and so may URIs and `.desktop` `Exec` values (after `\n` unescaping in `unescape`).

**Exploit scenario.** A document named `report\r\x1b[2K  1. org.gnome.TextEditor.desktop: will launch (gnome-text-editor)` is open when recording, or appears in a crafted recording or `.desktop` file (V-02). The plan shown before "Continue? [y/N]" can then hide or rewrite entries. "The plan shown is the plan that runs" (protocol §3.2) no longer holds for the user. Escape sequences can also set the terminal title, write OSC 8 links, or abuse terminal-specific sequences. A daemon impostor (see V-01) controls all of this text.

**Evidence.**
```go
// cmd/preppy/restore.go:143-146
			fmt.Fprintf(&b, "will launch (%s)\n", e.Command)
			...
				fmt.Fprintf(&b, "       document: %s\n", d)
```

**Fix suggestion.** Pass every daemon-supplied string through a sanitizer before printing. For example, use `strconv.Quote` for strings that contain any non-printable rune, or replace C0/C1 controls (`unicode.IsControl`) with `\xNN`. Do this in `planReport`, `resultReport`, the warning loops and `fail`.

---

## V-04: A tampered recording steers what applications open (Low, PLAUSIBLE)

**Description.** Apart from V-02, three recorded values are passed to programs:
- `documents()` accepts any `scheme://` argument from `process.argv` as a document. They are passed to the app via `%u/%U` or `org.freedesktop.Application.Open`.
- `locations` are passed to `org.freedesktop.FileManager1.ShowFolders`.
- `terminals[0].cwd` becomes the new terminal's working directory.

No option injection is possible: documents are absolute paths or `scheme://` URIs, and directories must be absolute (`isDir`). The values themselves are not limited, however.

**Exploit scenario.**
- A crafted recording makes Nautilus open `smb://attacker-host/share` or `sftp://…`, or makes a browser or editor open `http(s)://` URLs. The result is outbound network requests (tracking, or credential prompts for an attacker's server).
- A terminal opened in an attacker-controlled directory: shell prompt integrations (git prompts, direnv, starship) can run code from a hostile repo's `.git/config` (`core.fsmonitor`) or `.envrc`.
- All of this is shown in the plan, but see V-03 and V-01.

**Evidence.**
```go
// internal/resolve/documents.go:310-311
		case uriRE.MatchString(a):
			docs = append(docs, a)
// internal/launch/launch.go:100
		_, err := s.Caller.Call(ctx, fileManagerName, fileManagerPath, showFolders, 0, l.Locations, "")
```

**Fix suggestion.**
- Limit document URIs to an allowlist of schemes (`file`, maybe `http`/`https`). Limit Nautilus locations to `file://` by default.
- In the plan, mark non-local URIs and non-home cwds clearly.
- Consider storing a keyed MAC (key in `$XDG_STATE_HOME` or the keyring) over `recording.json` that the daemon writes and verifies. A file the daemon did not write would then need an explicit "import" step with a stronger warning.

---

## V-05: Unbounded read of the recording file; FIFO blocks the restorer (Low, CONFIRMED; same-user self-DoS only)

**Description.** `Plan` and `Run` use `os.ReadFile(path)` with no `Lstat`/regular-file check and no size limit, and they do this while holding the `active` flag. If `recording.json` is a FIFO, `RestorePlan` blocks forever and every later `RestorePlan`/`RestoreRun` returns `RestoreActive` until the daemon restarts. A very large file is read fully into memory and parsed. The resulting `aa{sv}` reply can exceed the D-Bus message limit.

**Evidence.**
```go
// internal/daemon/restorer.go:171
	data, err := r.deps.ReadFile(path)
```

**Fix suggestion.** Open with `O_NOFOLLOW|O_NONBLOCK`, `Fstat`, and require a regular file. Read through `io.LimitReader` with a cap such as 4 MiB, and limit the number of windows, for example to 256.

---

## P-02: Over-collection of process context (Low, CONFIRMED)

**Description.** The recording stores the following fields:
- `process.exe`, `comm`, `argv`, `serial_unmapped`, `cwd`, `cgroup_unit`, `tty`, `tpgid`;
- the full parent chain (`parents[].pid/comm`, up to 128);
- the env allowlist;
- `terminals[].foreground` (the command line the user is running in each terminal: `ssh host`, `vim secret.txt`, database clients);
- monitor `vendor/product/serial` (a hardware fingerprint).

A grep of every non-test consumer shows that restore uses only `process.argv`, `process.cwd`, `terminals[].cwd`, `terminals_ambiguous`, `locations` and the window and monitor geometry. `Exe`, `Parents`, `Env`, `TTY`, `TPGID`, `CgroupUnit`, `Comm`, `SerialUnmapped` and `Foreground` are never read after being written. Monitor serial and identity are used for matching monitors (FR-303).

**Leak scenario.** Anyone who gets `recording.json` (backup, dotfile sync, bug report attachment, a bus peer via P-03) learns which hosts the user ssh'd to, which files were open in terminal editors, and the process tree.

**Evidence.**
```go
// internal/procctx/terminal.go:61-64
		if st.tpgid > 0 && uint32(st.tpgid) != c {
			...
				t.Foreground, _ = redact.Serial(redact.Argv(splitNUL(b)), byID)
```

**Fix suggestion.** Drop fields that are not used, or keep them behind an explicit debug option. At least drop `foreground`, `parents`, `exe`, `tty`, `tpgid` and `cgroup_unit`. This changes FR-207 and FR-217 and the file schema, so ask the user first.

---

## P-03: Session data returned to any bus peer (Low, CONFIRMED in code)

**Description.** This follows from V-01, on the privacy side. `RestorePlan` returns, for every recorded window:
- the expanded `command`, including document paths or URIs;
- `documents`;
- the terminal cwd (`"terminal (" + dir + ")"`);
- Nautilus folders (`"Files: " + …`);
- warnings that name missing document paths and cwds.

`RecordStop` returns the absolute recording path, which includes the user name. No caller check applies (see V-01).

**Evidence.** `internal/service/service.go:61-67` returns `p.Records()`. `internal/resolve/resolve.go:149,234` and `documents.go:384,399` build these strings.

**Fix suggestion.** Same as V-01 (sender check). In addition, return only what the CLI needs to display.

---

## P-04: Storage location, encryption and retention (Low, CONFIRMED)

**Description.**
- Location: `$XDG_CONFIG_HOME/preppy/recording.json`. Config directories are often synced or committed (dotfile repositories, Syncthing, backups), while this file is machine state. The XDG spec puts state data in `$XDG_STATE_HOME`.
- Permissions: `os.CreateTemp` gives 0600 and the rename keeps it, which is good. `MkdirAll(dir, 0o700)` applies the mode only when it creates the directory. An existing `~/.config/preppy` with 0755 is left as is. That only exposes file names, but a later sidecar file could end up readable.
- Encryption: none. The data is plaintext: paths, URLs, cwds, argv.
- Retention: the file is overwritten on each `ppsave stop` but never expires and is never deleted. There is no command to clear it. Temporary files are cleaned up on error (`store.go:120-127`).

**Evidence.**
```go
// internal/record/store.go:43,111
	return filepath.Join(base, "preppy", FileName), nil
	if err := ops.mkdirAll(dir, 0o700); err != nil {
```

**Fix suggestion.**
- Move the file to `$XDG_STATE_HOME/preppy/` (default `~/.local/state`).
- After `MkdirAll`, check that the directory is owned by the user (`Lstat`) and `chmod` it to 0700.
- Add `preppy forget` / `ppsave clear`, and document what the file contains.
- Optionally encrypt with a key from the Secret Service, or at least keep a MAC as in V-04.
- Moving the file changes FR-213 and `docs/design.md`, so ask the user first.

---

## P-05: `make dist` includes untracked files (Low, CONFIRMED)

**Description.** `git ls-files -z -co --exclude-standard` adds **untracked** files that are not ignored. Only `tools/`, `logs/`, `specs/`, `.claude/` and `.gitignore` are excluded. A warning is printed but the archive is still built. Right now `ins_out_on_encapsule_f45.txt` (a dnf transaction log of the user's machine) and this report would be shipped, and so would any local notes or dumps (for example a `--dump-windows` JSON or a copied `recording.json`).

**Evidence.**
```make
# Makefile:91-92
	git ls-files -z -co --exclude-standard | grep -zEv '$(DIST_EXCLUDE)' | \
		xargs -0 tar -cf - | tar -C ./$(DISTTMP)/$(DIST) -xf -
```

**Fix suggestion.** Use only tracked files (`git ls-files -z` without `-o`, or `git archive HEAD`). Alternatively, fail instead of warning when the tree is not clean.

---

## V-06: No systemd hardening on `preppyd.service` (Info, CONFIRMED)

**Description.** The unit has no `NoNewPrivileges`, `ProtectSystem`, `PrivateTmp`, `RestrictAddressFamilies`, `SystemCallFilter` or `UMask=0077`. The daemon's own needs are small: the session bus, `/proc` read, `/dev/serial/by-id` read, `~/.config/preppy` write, and exec of `gsettings`.

**Caveat.** Restored applications are started as **children of preppyd** (`StartProcess`, `exec.Command` + `Setsid`) and only then moved to a scope (`launch.go:113`). Mount namespaces, `NoNewPrivileges` and seccomp filters set on `preppyd.service` would be inherited by every restored application. For example, `sudo` in a restored terminal would break under `NoNewPrivileges`. This explains the lack of hardening, but it also prevents it.

**Fix suggestion.**
- Launch command lines through the user manager instead of forking: `StartTransientUnit` of an `app-preppy-…-<n>.service` with `ExecStart` (or `systemd-run --user`), or GIO's `g_app_info_launch` path in gnome-shell.
- Then harden the unit: `UMask=0077`, `NoNewPrivileges=yes`, `ProtectSystem=strict`, `ReadWritePaths=%h/.config/preppy`, `PrivateTmp=yes`, `RestrictAddressFamilies=AF_UNIX`, `LockPersonality=yes`, `MemoryDenyWriteExecute=yes`, `SystemCallFilter=@system-service`.
- Add `UMask=0077` in any case; it is not inherited in a harmful way.

---

## P-06: PID reuse between the window read and `/proc` read (Info, PLAUSIBLE)

**Description.** `RecordStop` takes pids from the End `GetWindows` reply and then reads `/proc/<pid>/…`. If a window closes and its pid is reused in between, the new process's argv, cwd and terminal descendants are recorded under the window. `start_time` is recorded but not compared with anything. For X11 (XWayland) clients, mutter may fall back to the client-supplied `_NET_WM_PID`, which lets such a client point the daemon at another same-user process (not verified).

**Evidence.** `internal/daemon/recorder.go:252-268`; `internal/procctx/procctx.go:72-99`.

**Fix suggestion.** Read `stat` first and then again after the other files, and discard the result if `starttime` changed. Optionally open a pidfd (`pidfd_open`) and read `/proc` through it. Ignore the pid of X11 windows, or mark it as untrusted.

---

## I-01: Supply chain (Info)

- `go.mod` has a single direct dependency, `github.com/godbus/dbus/v5 v5.2.4`, a well-known pure-Go library. `go.sum` pins hashes. `make dist` vendors modules for offline RPM builds.
- `golang.org/x/sys v0.27.0` (indirect) is from late 2024. `go mod why golang.org/x/sys` reports that the main module does not need it, so it is not compiled in.
- `govulncheck` is not installed on this machine and, per instructions, was not installed. **Not run.** Run `govulncheck ./...` in CI. Go toolchain 1.26.11 is in use.
- The RPM uses `%gobuild` (PIE, external link, distribution flags), which is good. Binaries are installed 0755, unit and service files 0644, and there are no setuid files or `%post` actions that change state.

---

## Checked, nothing found

- **Shell use / command injection:**
  - No `sh -c` anywhere in the daemon. `StartProcess` uses `exec.Command(argv[0], argv[1:]...)`, and argv comes from the `.desktop` `Exec` parsed by an Exec-spec tokenizer (`exec.go:332-376`). Quoted `%f` stays literal.
  - Documents are inserted as separate argv elements and are always absolute paths or `scheme://` URIs, so they cannot be read as options.
  - The terminal directory is a separate argv element or `--flag=dir`, and is always absolute.
- **PATH lookup:** `lookPath` skips empty and relative `PATH` entries (`launch.go:239-241`) and requires a regular executable file. Without a `PATH` in the environment, Go's `exec.LookPath` (which refuses `.`-relative results) is used. `gsettings` is looked up the same way.
- **Environment passed to children:** systemd unit variables (`NOTIFY_SOCKET`, `LISTEN_*`, etc.) are removed (`launch.go:171-195`). The rest is the user manager's environment, as for any app launched by the session.
- **Scope name injection:** `ScopeName` uses systemd-escape (`launch.go:151-167`).
- **Environment allowlist (FR-210):** `/proc/<pid>/environ` is read but only `LANG`, `LC_*`, `XDG_CURRENT_DESKTOP`, `GDK_BACKEND`, `QT_QPA_PLATFORM`, `MOZ_ENABLE_WAYLAND` and `GTK_THEME` are kept. The full environment is never stored or logged.
- **Window titles:** not requested from the extension and not stored (`extproto/windows.go:85`; the extension's record has no title key).
- **Logs:** preppyd writes nothing to stdout or journald during normal operation. Only a fatal startup error goes to stderr (`cmd/preppyd/main.go:48,52`), and it does not contain session data. The `--check-extension` and `--dump-windows` debug flags exist only with `-tags devtools` (`cmd/preppyd/*_devtools.go:2`) and are not in the shipped binary. The CLI prints warnings to the user's terminal only.
- **Atomic write / temp files:** `CreateTemp` (O_EXCL, 0600) in the target directory, then write, `fsync`, `close`, `rename`, and finally a directory `fsync`. The temp file is removed on any error. No predictable names, no use of `/tmp`. `rename` replaces a symlink at the target instead of following it.
- **XDG paths:** `XDG_CONFIG_HOME` and `HOME` must be absolute (`store.go:35-41`), and relative `XDG_DATA_DIRS` entries are dropped (`desktop.go:41-46`).
- **Plan integrity / TOCTOU between plan and run:** `RestoreRun` re-reads the file and compares its SHA-256 with the digest taken at plan time (`restorer.go:245-247`). The plan id is 128-bit `crypto/rand`, single use, with a 10-minute TTL. The stored plan (not the re-read file) is what runs.
- **Parsing of the extension reply:**
  - Every key's D-Bus signature is checked before the type assertion (`extproto/windows.go:298-303`), so there are no panics on wrong types.
  - `bodySignature` recovers from panics.
  - `DisplayConfig` and `FileManager1` replies are checked with `dbus.Store` and type assertions.
- **JSON parsing of the recording:** `encoding/json`, with no `interface{}` decoding into executable data. Unknown schema versions are refused, and `order` is validated. `scale()` guards against division by zero.
- **`/proc` walks:** the parent chain is limited to 128 entries with cycle detection, and the descendant walk to 1024. Only pids of recorded windows and their descendants are read. Unreadable fields are skipped.
- **`.desktop` parsing:** `bufio.Scanner` with a 1 MiB line cap, and candidate expansion limited to ids with at most 8 dash parts (at most 128 candidates).
- **Other local users:** they cannot reach the daemon (session bus is per uid), and the daemon has no system bus or network listener.
- **Install files:** binaries 0755, D-Bus service and unit 0644 (`Makefile:66-73`). The D-Bus service file only activates the user unit. No `[Install]` section, no `%post` that changes state.
- **`go vet ./...`:** clean. **`go test ./...`:** all packages pass.
