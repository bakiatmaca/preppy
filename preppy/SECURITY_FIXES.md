# Security audit: applied fixes and open items

Date: 2026-12-16. This file follows `SECURITY_AUDIT_DAEMON.md` (preppy) and
`../preppy-shell-extension/SECURITY_AUDIT_EXTENSION.md`. Changes to `docs/protocol.md` and to
the specs were made with the user's approval of 2026-12-16. `docs/design.md` was **not** changed
(AGENTS.md): the proposed text is in "Suggested changes to docs/design.md" below.

Verification:
- **Daemon:** `go build ./...`, `go vet ./...` (also with `-tags 'vmbus devtools'`), `gofmt -l .` (empty) and `go test ./...` all pass on the development machine.
- **Extension:** tests were run on the VM (2026-12-16, with the user's go-ahead):
  - `tools/unit-test.sh` passes: callerCheck 82, placement 45.
  - These nested tests pass: smoke, interface, get-windows, frame-rect, place-window (two monitors), caller-exit, no-outgoing, caller-check (all three modes).
  - place-window failed once: the extension state was read back empty right after enable, so the scenario was skipped. It passed on a re-run, and the `[Preppy] enable` line was in the log both times.
  - The `PREPPY_DEV_DAEMON` warning shows up in the log.
  - The new APIs were also checked read-only: `Meta.Window.is_override_redirect` and `get_window_type` are in `Meta-51.typelib`, `Logger.warn` is at gnome-shell 51.1 `sharedInternals.js:300`, and gnome-shell's exe is `/usr/bin/gnome-shell`.
- **Not run yet:**
  - AC-407 with the installed package (the real `/usr/libexec/preppyd` must now also own the bus name).
  - `tools/vm-bus-test.sh` (the daemon's caller check and `org.gnome.Shell` owner check on a real bus).
  - These are the paths the nested tests do not cover: they use the dev path, which is exempt from the name check.

## Daemon (preppy)

| ID | Status | Change | Tests |
|---|---|---|---|
| V-01 | Fixed | Every method checks the caller: same uid, not in a Flatpak sandbox (`/proc/<pid>/root/.flatpak-info`); otherwise `AccessDenied`. `RestoreRun` is accepted only from the connection that called `RestorePlan`. `internal/service/caller.go`, `service.go`. Protocol §3.2, §3.3 | `internal/service/caller_test.go` |
| V-02 | Fixed | `validDesktopID`: no `/`, `\`, control characters or `.`-parts, must end in `.desktop`, at most 255 bytes. `findDesktop` reads only below `applications/`. `internal/resolve/desktop.go`, `resolve.go` | `TestResolveRejectsTraversal` |
| P-01 | Fixed | FR-209 table extended: short `-p` passwords, `sshpass -p`, `-u user:pass`, credential headers, `NAME=value`, URL tokens and query parameters, `@` inside a password, `--key`/`--otp`. `internal/redact/redact.go` | `TestArgvAuditForms` |
| V-03 | Fixed | `clean()` escapes control characters, bidi characters and invalid UTF-8 in every string the CLI gets from the daemon. `cmd/preppy/clean.go` | `cmd/preppy/clean_test.go` |
| V-04 | Fixed (marking) | The plan warns before the confirmation about network documents, network locations of Files and a terminal opening outside the home directory. No scheme is refused (user decision 2026-12-16). `internal/resolve` `warnRemote` | `TestResolveMarksOutside`, `TestResolveDocuments` (V-04 case) |
| V-05 | Fixed | `record.ReadFile`: `O_NONBLOCK`, regular file only, at most 4 MiB. `internal/record/store.go` | `TestReadFileRefuses` |
| P-02 | Fixed | Schema 3. Removed from the file: `exe`, `comm`, `cgroup_unit`, `tty`, `tpgid`, `parents` and the terminals' `tty`/`tpgid`/`foreground`. The foreground command line is no longer read at all. Kept: argv (masked), cwd, env allowlist, `serial_unmapped`, shell cwd. Old files still load | `TestTerminals*`, golden files, `TestRecorderStop` |
| P-03 | Fixed with V-01 | Plan data goes only to allowed callers | — |
| P-04 | Fixed | The recording moved to `$XDG_STATE_HOME/preppy/recording.json`. Restore still reads the old `~/.config` file, and the next recording removes it. `ppsave forget` / `preppy save forget` removes the file without the daemon. The directory is kept at 0700. No encryption (design K20: it would not protect against other users, who cannot read the 0600 file anyway) | `TestPath`, `TestForget` (record and CLI), `TestPlanLegacyPath`, `TestRecorderStopRemovesLegacy`, `TestWriteRestrictsDir` |
| P-05 | Fixed | `make dist` packs only tracked files (`git ls-files -z`) and leaves out `AGENTS.md` and `SECURITY_AUDIT_*.md`. **New source files must be `git add`ed before `make dist`.** | Manual |
| V-06 | Decided: not hardened | Every unit directive would be inherited by the restored applications, and namespaces would break the F-03 check. Recorded as design K21. Prerequisite: launch through `StartTransientUnit` (a separate spec) | — |
| P-06 | Fixed (partly) | `procctx.Read` reads `stat` again at the end and drops everything if `starttime` changed. Reuse between `GetWindows` and the first read still cannot be seen (no start time in the window record) | `TestReadPidReused` |
| I-01 | Done (manual) | `make vulncheck` runs `govulncheck ./...`. Run on 2026-12-16 with govulncheck v1.11.0 (DB 2026-12-11): no vulnerabilities in the source (also with `-tags 'vmbus devtools'`) or in the installed RPM binaries (`-mode binary`, go1.27.5, only `godbus/dbus/v5 v5.2.4` compiled in). CI (`.github/workflows/ci.yml`, GitHub Actions) runs the AGENTS.md checks and govulncheck v1.11.0 on push, pull request and weekly; the actions are pinned to a commit. Not yet run on GitHub: the repository has no remote | `make vulncheck`, CI |

Also from the extension report, on the daemon side:

| ID | Status | Change | Tests |
|---|---|---|---|
| F-03 | Fixed | Before each call to the shell: `GetNameOwner(org.gnome.Shell)`, then check the owner's process (exe `/usr/bin/gnome-shell`, also ` (deleted)`; same mount namespace; not stopped). The call goes to the owner's unique name. `internal/shellclient/owner.go` | `TestOwnerVerify` |
| F-04 | Fixed | A recorded workspace above 35 is not sent, with a plan warning. `restore.MaxWorkspace` | `TestPlanWorkspaceLimit` |
| F-05 | Fixed | FR-207a: no `process` for password managers / authenticators (a table) and private browser windows (`--private-window`, `--incognito` …). `internal/record/private.go` | `TestNormalizePrivate` |
| F-12 | Fixed | `wm_class` is no longer written (schema 3). The extension still sends it (protocol unchanged). Exception since schema 4 (2026-12-18, user's approval): written only for a window whose process runs in a toolbox container, where restore uses it for matching (specs/toolbox-apps FR-702, FR-707) | golden files |

## Extension (preppy-shell-extension)

| ID | Status | Change |
|---|---|---|
| F-01 | Fixed | For a fixed daemon path, the sender must own `io.github.bakiatmaca.Preppy` (`GetNameOwner`), and the process must not be stopped (`T`/`t`). The `PREPPY_DEV_DAEMON` path is exempt from the name check only. `callerCheck.js` `identityProblem`, `extension.js` |
| F-02 | Fixed | The caller must be in the shell's mount namespace (`/proc/<pid>/ns/mnt`). This replaces the inode comparison the report proposed; it also covers containers |
| F-04 | Fixed | `workspace` > 35 → `InvalidArgs` (`placement.js` `MAX_WORKSPACE`) |
| F-05 | Fixed (option 3) | `GetWindows` leaves out override-redirect windows. FR-104 updated |
| F-06 | Fixed | `disabled` flag: a call still waiting in the caller check ends with `Failed`; `placeWindow` checks again after a wait |
| F-07 | Fixed (in the daemon) | The protocol is unchanged: the extension still sends the serial. The daemon writes it as `h1:` + HMAC-SHA256(`/etc/machine-id`, serial)[:16 hex]. Restore hashes the current serials the same way for schema 3 | `TestHashSerial`, `TestPlanHashedSerials` |
| F-08 | Fixed | A denial is logged once per sender, for at most 64 senders |
| F-09 | Fixed | `PREPPY_DEV_DAEMON` is honoured only in a headless shell (`global.backend.is_headless()`, mutter 51.2 `meta-backend-native.c` L380; present in `Meta-51.typelib`). In a real session it is ignored, with a warning at `enable()`. Design K14 (a dev daemon in a real session) is withdrawn |
| F-10 | Fixed | `PlaceWindow` only for windows that are not override-redirect and are `NORMAL`/`DIALOG`/`MODAL_DIALOG`/`UTILITY`, otherwise `WindowNotFound`. `rect` limited to ±32768 / 0…32768 |
| F-11 | Fixed | `PREPPY_TEST_LOG_RECTS` is honoured only in a headless shell, like F-09 |
| F-13 | Accepted | Info: by design (FR-103) |
| F-14 | Fixed | `make dist`: tracked files only, without `AGENTS.md` and `SECURITY_AUDIT_*.md` |

Still to run on the VM: AC-407 with the installed package (`/usr/libexec/preppyd` owns the name, so it must pass; **this must be checked**, because F-01 now requires it) and `tools/vm-bus-test.sh`.

## docs/design.md

The five suggestions of the first round were applied on 2026-12-16 with the user's approval: K14, K16, B · Recording, E · Plan + confirmation, and the new rows K19 (caller identity), K20 (recording privacy, schema 3) and K21 (no unit hardening, V-06).

## Second round (2026-12-16)

Specs and docs updated:
- record: FR-207, FR-213, FR-216, FR-217, AC-213c, AC-217a, AC-219.
- restore: FR-311a.
- README and INSTALL: the new path and `ppsave forget`.
- VM scripts: `tools/vm-record-test.sh` now writes under `XDG_STATE_HOME` and checks schema 3, hashed serials and the missing fields; `tools/vm-restore-test.sh` and the `vmbus` tests use the new path.

Verified: `go build`, `go vet` (also `-tags 'vmbus devtools'`), `gofmt -l` (empty) and `go test ./...` pass.

Not run: `tools/vm-record-test.sh`, `tools/vm-restore-test.sh`, `tools/vm-bus-test.sh` and AC-407. They change VM state, so ask first.

## Third round (2026-12-16)

VM test results:
- `tools/vm-bus-test.sh ./internal/bus ./internal/cliclient ./internal/service` passes.
  - Before the fix, 7 tests failed for a reason unrelated to the security changes. The installed `preppy-0.1.0` package let the private test bus D-Bus-activate `/usr/libexec/preppyd`, and the tests expect no daemon on that bus.
  - Fix: the test bus now uses its own `bus.conf`, with only an empty service directory.
- `tools/vm-record-test.sh` passes: schema 3, no `exe`/`parents`/`wm_class`, hashed serial.
  - Its extension file list was missing `placement.js` and `placeWindow.js` from before PlaceWindow existed, so the extension failed to load. Fixed.
- `tools/vm-restore-test.sh` passes, with 0 FAIL.
- Extension nested tests after the F-09/F-11 change: get-windows, frame-rect, place-window and caller-check pass.
  - One get-windows run failed: the state read back after disable was still `ACTIVE`. The scenario itself passed, and a re-run passed. This is the same state-read timing problem seen earlier with place-window; it is in `nested-test.sh` and predates these changes.

Not run: AC-407. The installed `preppy-0.1.0-1.fc45` package on the VM was built from code **without** these fixes (no `identityProblem` in its extension, no Flatpak check in its preppyd). Installing a new package needs `sudo`, which only the user can do.
