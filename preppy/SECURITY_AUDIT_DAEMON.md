# preppy daemon and CLI: security and privacy audit

> **Follow-up (2026-12-16):** the status of each finding (fixed, partly fixed, open) is in `preppy/SECURITY_FIXES.md`.
>
> **Second audit (2026-12-18):** changes up to release 0.4.0 (profiles, toolbox apps, Nautilus locations, GUI client). New findings V-07 to V-09 and P-07 to P-12, and a regression check of every earlier fix: see "Second audit" at the end of this file.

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

---

# Second audit (2026-12-18)

Scope: the changes since the last security commit `17947b9`, up to `dc0ccaf` (release 0.4.0):
- profiles (`internal/record/profile.go`, `cmd/preppy/profiles.go`);
- toolbox apps (`internal/resolve/toolbox.go`, `cmd/preppyd/container.go`, `internal/procctx`, `internal/restore/caller.go`, `match.go`);
- multi-instance Nautilus locations (`internal/record/locations.go`);
- the D-Bus methods added for the GUI client (`internal/service/service.go`, `caller.go`);
- Exec quote parsing (`internal/resolve/exec.go`).

The audit also re-checked every earlier fix. It was split into two parts, security and privacy, each done read-only by a separate subagent; the main findings were then checked against the source.

How the findings were checked:
- `go build ./...`, `go vet ./...` and `go test ./...` pass, and `gofmt -l` prints nothing.
- V-07 was reproduced with throwaway overlay tests (`go test -overlay`, outside the repository) and a foreign mount namespace (`unshare -Urm`).
- **govulncheck was not run**: it is not installed on the development machine.

The GUI (`preppy-gui`) was audited at the same time: `../preppy-gui/SECURITY_AUDIT_GUI.md`. The extension and the packaging were re-checked: `../preppy-shell-extension/SECURITY_AUDIT_EXTENSION.md`, section "Second audit". The status of each finding is in `SECURITY_FIXES.md`, section "Fourth round".

## Summary

Every earlier fix still holds; nothing has regressed.
- Every new D-Bus method (`ListProfiles`, `RecordCancel`, `RecordStopProfile`, `RestorePlanProfile`) goes through the V-01 caller check.
- Profile names are checked against `^[a-z0-9]+(-[a-z0-9]+)*$` (at most 64 bytes) at every entry point before any path is built, so they cannot cause path traversal.
- The toolbox launch path never puts recording data into a command line. The argv is the `Exec=` of the user's own host shortcut, and container names are validated and passed after `--`.

The new weaknesses all come from the toolbox and Nautilus features:

| ID | Severity | Category | Title | Location |
|---|---|---|---|---|
| V-07 | Low | Vulnerability | `procctx.Container` reads `/proc/<pid>/root/run/.containerenv` with no FIFO, size or symlink protection: hang, memory exhaustion, read of a host file | `internal/procctx/procctx.go:102,122-124` |
| V-08 | Low | Vulnerability | A crafted profile makes RestorePlan very expensive: no window limit, one `podman` run (up to 5 s) and one full applications scan per toolbox window | `internal/resolve/toolbox.go:91-131,186-203`; `cmd/preppyd/container.go:24`; `internal/record/load.go:34-70` |
| P-07 | Low | Privacy | The legacy `~/.config/preppy/recording.json` can no longer be restored (schema 4 only) but is kept, with the pre-P-02 data | `internal/record/load.go:29`; `internal/daemon/recorder.go:178-181` |
| P-08 | Low | Privacy | The private-app rule (FR-207a / F-05) is bypassed for toolbox windows: `wm_class` is not checked | `internal/record/private.go:42-58`; `normalize.go:211-219` |
| P-09 | Low | Privacy | Over-collection for toolbox windows: full argv, cwd, env and terminals are written, but restore uses only `argv[0]` | `internal/record/normalize.go:211-219`; `internal/resolve/toolbox.go:196-199` |
| P-10 | Low | Privacy | Nautilus locations (every tab of every window) are stored and shown in the plan without masking | `internal/record/locations.go:84-108`; `internal/resolve/resolve.go:162,171` |
| V-09 | Info | Vulnerability | Toolbox matching and the already-open check trust what the process itself declares (`.containerenv`, `wm_class`) | `internal/restore/plan.go:170-177,195-200`; `match.go:57-82` |
| P-11 | Info | Privacy | Retention: `forget` removes one profile; there is no "forget all"; leftover `.recording-*.tmp` files are never removed | `internal/record/profile.go:165-180`; `store.go:188-196` |
| P-12 | Info | Privacy | `make dist` ships `SECURITY_FIXES.md` (`DIST_EXCLUDE` matches only `SECURITY_AUDIT_*.md`) | `Makefile:86` |

Counts: Critical 0, High 0, Medium 0, Low 6, Info 3.

---

## V-07: Unsafe read of `.containerenv` in another process's root (Low, CONFIRMED)

**Description.** `procctx.Container` runs `fs.ReadFile(os.DirFS("/proc"), "<pid>/root/run/.containerenv")`. The file is inside a root filesystem that the target process may control: its own mount namespace, such as a rootless podman or distrobox container, or `unshare`. Unlike `record.ReadFile` (the V-05 fix), this read:
- has no `O_NONBLOCK`;
- has no regular-file check;
- has no size limit;
- follows absolute symlinks, and resolves them against the **daemon's** root.

It is called at three points:
- at recording, for the pid of every recorded window, inside `Recorder.Stop` while `r.mu` is held (`recorder.go:111,146`);
- at RestorePlan, for every open NORMAL window that has a `wm_class` and a pid (`plan.go:175`), including windows unrelated to the recording;
- at RestoreRun, while matching new windows (`match.go:77`).

**Reproduced.** Each case used a process in its own user and mount namespace with a tmpfs on `/run`:
- **FIFO:** `Container()` blocks indefinitely.
- **Symlink to `/dev/zero`:** the call never returns, and the buffer grows until memory runs out.
- **Absolute symlink to a file that exists only on the host:** the `name=` value of the host file is returned.

**Scenario.** An untrusted image runs in a rootless container and shows a window on the host display. Root in the container replaces `/run/.containerenv`. Then, while that window is open:
- RestorePlan (`pprestore` or the GUI) hangs with `active` set, so every later restore returns `RestoreActive` until preppyd restarts. With `/dev/zero`, preppyd is killed by the OOM killer instead.
- If the window is recorded, `ppsave stop` hangs while holding `r.mu`, and every Record* method blocks.

The host-file read returns nothing to the container: the value only ends up in the user's own recording and plan.

**Fix suggestion.**
- Open the file inside the process root without leaving it: `os.OpenRoot("/proc/<pid>/root")`, or `openat2` with `RESOLVE_IN_ROOT|RESOLVE_NO_MAGICLINKS`.
- Use `O_NONBLOCK|O_NOFOLLOW`, then `Fstat`, and require a regular file.
- Read through `io.LimitReader` with a small limit, for example 64 KiB. Podman's file is a few hundred bytes.
- Optionally, call it in `BuildPlan` only for windows whose `wm_class` matches a recorded toolbox window.

## V-08: Cost amplification of RestorePlan from a profile file (Low, CONFIRMED in code; cost PLAUSIBLE)

**Description.** `record.Load` limits the file size (4 MiB, V-05) but not the number of windows; the V-05 fix suggestion had proposed a limit of 256. For each window with a `container` field, `resolveToolbox`:
- runs `podman container exists -- <name>`, with a 5 s timeout each;
- walks every `applications/` directory and parses every `.desktop` file, with nothing cached between windows.

All of this runs inside `Plan` while `active` is held. A toolbox window takes about 30 bytes, so a 4 MiB file can hold over 100,000 of them.

**Scenario.** This is the V-02 threat model: a crafted "recipe" profile is copied into `~/.local/state/preppy/profiles/`. Restoring it, or opening its plan in the GUI, ties up the daemon for a long time and starts a very large number of podman processes. Every other caller gets `RestoreActive` meanwhile.

**Fix suggestion.**
- In `Load`, limit the number of windows (for example 256) and the length of locations and argv.
- Within one Plan, cache `ContainerExists` and `toolboxShortcuts` per container name.

## P-07: Dead legacy recording is kept (Low, CONFIRMED)

**Description.** Since schema 4 (toolbox-apps FR-702, AC-702), `Load` refuses every older file (`minSchemaVersion = SchemaVersion`). The legacy file `~/.config/preppy/recording.json` is always schema 1 or 2, so it can never be restored again.

It still holds exactly what the earlier rounds removed:
- `exe`, `parents` and the terminals' `foreground` command lines;
- monitor serials in clear text;
- argv masked only by the pre-P-01 rules.

Only two things remove it: writing the **default** profile, and `ppsave forget` of the default profile. `preppy profiles` shows it as "default … unreadable", which does not suggest it holds sensitive data.

**Scenario.** A user who upgraded and now saves only named profiles keeps the old file forever, in a directory that is often synced or put in dotfiles (the original P-04 concern).

**Fix suggestion.**
- Remove the legacy file after any successful Stop, whatever the profile, or at daemon start.
- Or have `preppy profiles` say "old format, remove with `ppsave forget`".

This conflicts with AC-603d ("the old file is still there"), so the spec needs the user's decision.

## P-08: The private-app rule is bypassed for toolbox windows (Low; code CONFIRMED, app ids PLAUSIBLE)

**Description.** `isPrivate` checks `app_id`, `sandboxed_app_id` and `gtk_application_id` against the password-manager table, and argv for private-browser flags. For a window from a container these ids are usually `window:N` or a host shortcut id; a Qt app such as KeePassXC has no `gtk_application_id` at all. So for KeePassXC or Bitwarden run in a toolbox, the full process context is written: argv with vault and key-file paths, cwd and the allowlisted environment.

The new `wm_class` field (for example `KeePassXC`) would identify these apps reliably, but `isPrivate` does not look at it.

**Fix suggestion.** In `isPrivate`, also compare `w.WMClass()` (lower-cased) with the table. P-09 would also cover most of this.

## P-09: Over-collection on the toolbox path (Low, CONFIRMED)

**Description.** `normalize.go:211-219` writes the full `process` object for container windows. For such a window, restore reads only `Process.Argv[0]` (`toolbox.go:196-199`, to choose the shortcut) and `wm_class`/`container` (for matching). FR-705 says nothing of the recorded argv is added at launch.

Still, all of this is written and never read:
- the masked argv, which can include document paths, for example VS Code workspaces;
- the cwd;
- the allowlisted environment;
- the terminals' shell cwds.

**Fix suggestion.** When `p.Container != ""`, keep only `argv[0]` (or its base name), `pid` and `start_time`, and write cwd, env and terminals as null. This is a spec change (record FR-207, toolbox-apps FR-701/702), so it needs the user's approval.

## P-10: Nautilus locations are not masked (Low, PLAUSIBLE)

**Description.** Since extension v1.2 (`gtk_window_object_path`), every Nautilus window gets its full list of tab URIs. `attachByPath` (`locations.go:84-108`) copies them unchanged into the recording, and `resolve.go:162,171` prints them in the plan.

GVfs normally keeps passwords in the keyring, so a typical URI carries only `user@host` and a path; that is why this is PLAUSIBLE. A URI with a password in the userinfo or a token in the query, such as `sftp://u:pw@h/` or `davs://h/p?token=…`, would be stored and shown as it is. A scratch copy of `redact.Argv` masks exactly these forms, but locations never go through it.

**Fix suggestion.**
- At record time, drop the password part of the userinfo and the query string from non-`file://` locations; restore does not need them.
- At least pass the strings shown in the plan through `redact.Argv`. Do not store a masked URI itself: restore of that location would then fail.

## V-09: Toolbox identity is self-declared (Info, CONFIRMED in code)

**Description.** Two decisions rest on values the process controls:
- whether a toolbox entry is "already open";
- which new window a toolbox launch is matched to.

Both use `wm_class`, which the client sets itself, and the `name=` line of `/run/.containerenv`, which whoever controls the container root sets.

**Impact.** A window can make a recorded toolbox app count as already open (so it is not launched), or be placed in place of the real window. No code runs. This is the same class as matching by `app_id` (P-06).

**Fix suggestion.** Document it, or take the container identity from the cgroup (`libpod-*.scope`) or from podman rather than from a file inside the container.

## P-11: Retention (Info, CONFIRMED)

This matches FR-607 as written, but three things are left behind:
- `ppsave forget` with no name removes only the default profile, and there is no way to delete all profiles, the `profiles/` directory and the legacy file at once.
- A `.recording-*.tmp` file left by a crash or SIGKILL between create and rename holds a full recording. `Profiles()` ignores it (not `.json`), and nothing ever removes it.
- `restrictDir` tightens only the leaf directory. When a named profile is written, an existing `preppy/` directory with mode 0755 is left as it is. This exposes only file names; `profiles/` itself is 0700.

**Fix suggestion.** Add `preppy save forget --all`, which removes `profiles/*.json`, the `.recording-*.tmp` files in both directories and the legacy file. Mention the named profiles in the output of `forget`. This needs spec approval.

## P-12: `SECURITY_FIXES.md` is in the release tarball (Info, CONFIRMED)

`DIST_EXCLUDE` (`Makefile:86`) matches only `SECURITY_AUDIT_[A-Z]+\.md`, so the tracked `SECURITY_FIXES.md` is packed into `preppy-<ver>.tar.gz` and the SRPM. It is not in the binary RPM (`%doc` is only `README.md`). It holds no secrets, only open items and test notes, but this contradicts the P-05 intent. The extension check reported the same issue as K-01, and the security check as V-10.

**Fix suggestion.** Use `SECURITY_[A-Z_]+\.md` in all three Makefiles, or ship the file on purpose and say so.

---

## Regression check of the first audit

| ID | Result | Notes |
|---|---|---|
| V-01 | Still fixed | Every exported method takes a `dbus.Sender` and checks it. `RestoreRun` still needs both the plan owner (sender's unique name) and the restorer's last plan id. When two callers race, both get `PlanStale`; one can never run the other's plan |
| V-02 | Still fixed | `validDesktopID` is unchanged. The toolbox path does not use the recorded `app_id` as a path. Profile names: `a\n`, `../x`, `a/b`, NUL, upper case and full-width digits were all refused |
| V-03 | Still fixed | Every new daemon string goes through `clean()`. Profile names are printed as they are, but only after `ValidProfile`. See also G-05 in the GUI report: U+2028/U+2029 are not escaped |
| V-04 | Still fixed (marking) | The new Nautilus path warns for every non-`file://` location |
| V-05 | Still fixed for recordings and profiles | `readProfile` adds `Stat` plus a regular-file check. The new `.containerenv` read is not covered: V-07 |
| V-06 | Unchanged (decided) | — |
| P-01 | Still effective | `internal/redact` is unchanged. Toolbox argv goes through the same `procctx.Read`. Gap: locations, P-10 |
| P-02 | Still effective for host windows | Toolbox windows: P-09 |
| P-03 | Still fixed | `ListProfiles` is behind the caller check |
| P-04 | Still fixed | Profiles: `$XDG_STATE_HOME/preppy/profiles/<name>.json`, written atomically with mode 0600. Remaining issues: P-07, P-11 |
| P-05 | Still fixed | Exception: P-12 |
| P-06 | Still partly fixed | `Container` is read before the `starttime` re-check |
| I-01 | Not re-run | govulncheck is not installed. The CI job still runs it |
| F-03, F-04 | Still fixed | `shellclient` changed only its import path. `MaxWorkspace` is unchanged |
| F-05 | Partly | Bypassed for toolbox windows: P-08 |
| F-07 | Still fixed | Serials are hashed for every profile (`recorder.go:173`) |
| F-12 | Still fixed, as specified | `wm_class` is written only when `container` is set |

## Checked, nothing found (second audit)

- **Toolbox argv injection.** No recording data goes into a command line. `validContainerName` requires an alphanumeric first character; `-rm`, a space, a newline, `/`, `..` and `é` were all refused. `podman container exists -- name` runs without a shell, and podman is found with `LookPath`.
- **Exec quote parsing.** Unclosed quotes and a trailing `\` are errors. A field code inside a quoted or concatenated word expands to nothing, which is stricter than GLib.
- **Profile files: symlinks and TOCTOU.**
  - Writes use `CreateTemp` and then `rename`, which replaces a symlink instead of following it.
  - `ForgetProfile` removes a link, not its target.
  - A FIFO or `/dev/zero` placed in `profiles/` is skipped.
- **D-Bus input.** The profile string is validated before `enter()` and before any file access. `ProfileNameError` truncates its output (`%.80q`).
- **Caller pid (FR-609).** `ParentPIDs` reads only `stat`, with a cap and cycle detection. Nothing is stored or returned.
- **Nautilus launch.** The bus name and path are fixed, and the locations are passed as an `as` argument.
- **`.containerenv` content.** Only the `name=` line is kept, and no container environment is collected.
- **`gtk_window_object_path`.** It is used for matching and is not written to the recording.
- **Logging.** There are no `log`/`slog` calls. `podman` runs with null stdio.
- **Packaging.**
  - Modes: binaries 0755, data files 0644.
  - No setuid files.
  - `%post` only prints a notice.
  - `%check` runs offline.
  - The shipped daemon is built without the `devtools` tag.
