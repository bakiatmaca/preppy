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
| F-05 | Fixed (host windows; bypassed for toolbox windows, see P-08) | FR-207a: no `process` for password managers / authenticators (a table) and private browser windows (`--private-window`, `--incognito` …). `internal/record/private.go` | `TestNormalizePrivate` |
| F-12 | Fixed | `wm_class` is no longer written (schema 3). The extension still sends it (protocol unchanged). Exception since schema 4 (2026-12-18, user's approval): written only for a window whose process runs in a toolbox container, where restore uses it for matching (specs/toolbox-apps FR-702, FR-707) | golden files |

## Extension (preppy-shell-extension)

| ID | Status | Change |
|---|---|---|
| F-01 | Mitigated (partly), see F-15 | For a fixed daemon path, the sender must own `io.github.bakiatmaca.Preppy` (`GetNameOwner`), and the process must not be stopped (`T`/`t`). The `PREPPY_DEV_DAEMON` path is exempt from the name check only. `callerCheck.js` `identityProblem`, `extension.js` |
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

## Fourth round: second audit (2026-12-18)

Changes up to release 0.4.0 (`dc0ccaf`) were audited by four read-only subagents: daemon security, daemon privacy, GUI, and extension plus packaging. **No code was changed in this round.** The details are in these files:
- `SECURITY_AUDIT_DAEMON.md`, section "Second audit";
- `../preppy-gui/SECURITY_AUDIT_GUI.md` (new; the GUI's first audit);
- `../preppy-shell-extension/SECURITY_AUDIT_EXTENSION.md`, section "Second audit".

Regression check: every earlier fix is still in place. F-01 is still bypassable (F-15), so its status above is now "Mitigated (partly)". F-05 does not cover toolbox windows (P-08).

Verification:
- `go build`, `go vet`, `gofmt -l` (empty) and `go test ./...` pass.
- V-07 was reproduced with throwaway tests outside the repository.
- Not run: govulncheck (not installed), the GUI and extension unit tests (they need the VM), and any VM test.

The VM now runs the `preppy-0.4.0-1.fc45` package, built from this tree, so it includes every fix:
- the extension is `ACTIVE` from `/usr/share`, and the daemon runs from `/usr/libexec/preppyd`;
- `rpm -V` is clean;
- the user tested save and restore by hand.

AC-407 has not been run as a separate test.

The findings were Open when this round was written; the fifth round below fixed some of them (Status column). Items marked "approval" change a spec, `docs/protocol.md` or user-visible behaviour, so they need the user's decision first (AGENTS.md).

| ID | Severity | Project | Summary | Suggested fix | Approval | Status |
|---|---|---|---|---|---|---|
| V-07 | Low | preppy | `.containerenv` read without FIFO, size or symlink protection: hang, OOM, read of a host file | `os.OpenRoot`/`openat2(RESOLVE_IN_ROOT)`, `O_NONBLOCK`, regular file only, 64 KiB limit | No | Fixed (fifth round) |
| V-08 | Low | preppy | No window limit; one `podman` run and one applications scan per toolbox window | Window limit in `Load`; cache per container within one Plan | Spec (limit) | Partly fixed (cache); window limit open |
| P-07 | Low | preppy | The legacy `~/.config` recording can no longer be restored but is kept | Remove it at any Stop or at daemon start | Yes (AC-603d) | Open |
| P-08 | Low | preppy | The private-app rule does not check `wm_class` (toolbox windows) | Also compare `wm_class` with the table | No | Fixed (fifth round) |
| P-09 | Low | preppy | Toolbox windows: argv, cwd, env and terminals written but unused | Keep only `argv[0]`, pid and start time | Yes (FR-207, FR-701/702) | Open |
| P-10 | Low | preppy | Nautilus locations not masked | Drop the password and query of non-`file://` URIs; mask in the plan | Plan text: no; stored URI: yes (FR-218) | Partly fixed (plan text); stored URI open |
| G-01 | Low | preppy-gui | Error text as markup in `Adw.StatusPage` (against FR-814) | `GLib.markup_escape_text` or a plain label | No | Fixed (fifth round) |
| G-02 | Low | preppy-gui | Same for the `Adw.PreferencesGroup` description (to be checked on the VM) | Same as G-01 | No | Fixed (fifth round) |
| G-03 | Low | preppy-gui, preppy | A Flatpak app can own the daemon's name; the GUI and the CLI do not check the owner | Check the owner's pid, exe and `.flatpak-info`, then call the unique name | Yes (protocol §3.3) | Open |
| G-04 | Low | preppy-gui | Profile name, warnings and paths in persistent notifications | Counts only, no paths | Yes (FR-812) | Open |
| G-05 | Low | preppy-gui, preppy | `clean()` misses U+2028/U+2029, U+061C and invisible characters | Extend the escape set in both, with tests | No (yes if protocol lists the set) | Fixed (fifth round) |
| F-15 | Low | preppy-shell-extension | F-01 bypass: own the name, exec preppyd, block it on a full pipe | Document it in protocol §2.2; optional `MainPID`/cgroup check | Yes (protocol) | Open |
| V-09 | Info | preppy | Toolbox identity is self-declared (`wm_class`, `.containerenv`) | Document it, or use the cgroup or podman | No | Accepted, documented (sixth round) |
| P-11 | Info | preppy | `forget` removes one profile; leftover `.recording-*.tmp`; parent dir mode | `forget --all` | Yes (FR-607) | Open |
| P-12 / K-01 | Info | all | `SECURITY_FIXES.md` is in the source archive | `SECURITY_[A-Z_]+\.md` in all three Makefiles | No | Fixed (fifth round) |
| G-06 | Info | preppy-gui | Exported actions: only `app.stop` (not exploitable) | Invariant comment next to `add_action` | No | Fixed (fifth round) |
| G-07 | Info | preppy-gui, preppy | FR-806 `method` is not shown in the plan | Show it, or correct FR-806 | Yes (spec) | Open |
| G-08 | Info | preppy-gui | Narrow dist exclude pattern | Same as P-12 | No | Fixed (fifth round) |
| F-16 | Info | preppy-shell-extension | "Unfiltered" in the interface comment and protocol §2.1 | Correct the wording | Yes (protocol) | Open |
| K-02 | Info | preppy | VM alias and home path in shipped docs | Placeholders, or accept | No | Partly fixed (sixth round); protocol.md open |

Suggested order: V-07, then P-08 and P-10, then G-01, G-02 and G-05, then P-12 (small changes that need no approval). After that, the decisions: G-03, P-07, P-09, G-04 and F-15.

## Fifth round: fixes that need no approval (2026-12-18)

These fixes change no spec, no `docs/protocol.md` and no user-visible behaviour beyond the fix itself.

| ID | Change | Tests |
|---|---|---|
| V-07 | `procctx.Container` reads `.containerenv` safely:<br>• with `procctx.OS()` (the daemon's `/proc`), through `os.OpenRoot("/proc/<pid>/root")`, so neither `..` nor a symlink (absolute ones included) leaves the process root;<br>• `O_NONBLOCK\|O_NOFOLLOW`, regular file only, at most 64 KiB.<br>Through any other `fs.FS` (tests): regular file only, bounded read. `cmd/preppyd/main.go` uses `procctx.OS()` everywhere it read `os.DirFS("/proc")`. Checked first in a foreign mount namespace (`unshare -Urm`): FIFO → "not a regular file", link to `/dev/zero` or to a host file → "path escapes from parent" | `TestContainerFSRefuses`, `TestReadContainerEnvIn` (FIFO, absolute link, `/dev/zero`, relative link out, `run` as a link, too large), `TestOS` |
| V-08 (part) | `resolve.ResolveAll` resolves all windows of a recording with a shared cache: `podman container exists` once per container, the applications directories scanned once. `Restorer` deps `Resolve` now takes the window list. **Open:** a limit on the number of windows (needs a spec decision) | `TestResolveAllSharesToolboxLookups` (100 windows: one podman question per container, one scan; same result as `Resolve`) |
| P-08 | `isPrivate` also compares `wm_class` with the table (FR-207a), so KeePassXC/Bitwarden in a toolbox are recognized. Container and `wm_class` are still written | `TestNormalizePrivateByWMClass` |
| P-10 (part) | The plan text (`command` and the network-location warning) shows a Nautilus location masked like argv (FR-209). `Locations`, given to Files, are unchanged. **Open:** the stored URI is still written as it is (FR-218 says "written as it is": needs approval) | `TestResolveNautilusMasksLocation` |
| G-05 | Same escape set in the CLI (`cmd/preppy/clean.go` `unsafeRune`) and the GUI (`src/text.js` `unsafeCodePoint`): added U+00AD, U+061C, U+180E, U+200B, U+2028, U+2029, U+2060, U+FEFF. ZWJ (U+200D) is kept for emoji | `TestClean` (new cases), `tests/unit/text.test.js` (new cases, **not run yet**) |
| G-01 | `status()` in `src/mainWindow.js` escapes the description with `GLib.markup_escape_text`. Checked on the VM: libadwaita 1.10 `adw-status-page.ui` has `use-markup=True` on `description_label`; `GLib.markup_escape_text` works in gjs 1.90.2 | Manual (no GTK test harness) |
| G-02 | Confirmed on the VM: `adw-preferences-group.ui` (libadwaita 1.10) has `use-markup=True` on title and description. The Stop dialog now shows a fixed description and puts the daemon's error into a plain `label()` (`use_markup: false`) | Manual |
| P-12 / K-01 / G-08 | `DIST_EXCLUDE` in all three Makefiles: `SECURITY_[A-Za-z0-9_]+\.md`. Dry run: `SECURITY_AUDIT_DAEMON.md`, `SECURITY_FIXES.md`, `SECURITY_AUDIT_EXTENSION.md` and `SECURITY_AUDIT_GUI.md` are left out | Manual (dry run with `git ls-files`) |
| G-06 | Comment at `add_action` in `src/main.js`: application actions are exported on the bus and must stay harmless | — |

Verification:
- `go build ./...`, `go vet ./...` (also `-tags 'vmbus devtools'`), `gofmt -l .` (empty) and `go test ./...` pass.
- **Not run:**
  - the GUI unit tests (`tools/unit-test.sh` copies files to the VM, so it needs the user's go-ahead);
  - any test of the changed GUI windows in a real session;
  - a VM test of V-07 with a real toolbox container (`tools/vm-restore-test.sh`).

The GUI JavaScript changes have **not** been parsed or run yet: there is no `gjs` or `node` on the development machine.

Still open, and they need the user's decision: G-03, P-07, P-09, G-04, F-15, P-11, G-07, F-16, the window limit of V-08 and the stored-URI part of P-10. Also open but needing no approval: V-09 (document it) and K-02 (optional).

### Suggested change to docs/design.md (not applied: AGENTS.md)

K16, sentence "`AGENTS.md` and `SECURITY_AUDIT_*.md` are left out (security audit P-05, F-14)". Suggested text: "`AGENTS.md` and the security notes `SECURITY_*.md` (audits and `SECURITY_FIXES.md`) are left out (security audit P-05, F-14, P-12)".

## Sixth round: rest of the no-approval items, GUI tests (2026-12-18)

| ID | Change |
|---|---|
| V-09 | Accepted and documented where the decision is made: the comments at `restore.MatchToolbox` (`internal/restore/match.go`) and at the toolbox already-open check in `BuildPlan` (`internal/restore/plan.go`). A window can only be placed instead of another, or make an entry count as open; nothing is run |
| K-02 (part) | `INSTALL.md` uses `<vm>` in place of the ssh alias. The comments in `internal/resolve/resolve_test.go` and `toolbox_test.go` say "test VM". **Open:** `docs/protocol.md:513,528` (the `ssh` alias and the VM home path) need approval to change |

Verification:
- **Go:** `go build ./...`, `go vet ./...`, `gofmt -l .` (empty) and `go test ./...` pass.
- **GUI unit tests:** `tools/unit-test.sh` passes on the VM: 43 passed, 0 failed, including the new G-05 cases. The temporary directory was removed.
- **GUI modules:** `src/mainWindow.js`, `src/stopWindow.js` and `src/main.js` (without its final `run()` line) load in gjs 1.90.2 on the VM, so their syntax and imports are valid. The temporary directory was removed.
- **Not run:**
  - the G-01/G-02 windows in a real session (no GTK test harness);
  - a VM test of V-07 with a real toolbox container (`tools/vm-restore-test.sh`).

  Both need a rebuilt package or a development setup on the VM.

## Seventh round: VM verification of the fixes (2026-12-18)

The package `preppy-0.4.0-1.fc45` was rebuilt from the working tree with the fifth- and sixth-round fixes and reinstalled on the VM (`dnf reinstall`, run by the user).

Build and package:
- `rpmbuild` exit 0; `%check` passes, including `containerenv_test.go`, `private_test.go` and `resolveall_test.go`.
- `rpmlint`: 0 errors, the 7 expected warnings.
- None of the three source archives contains a `SECURITY_*` file or `AGENTS.md` (P-12).
- The installed files contain the new code: `markup_escape_text` in `mainWindow.js`, `OpenRoot` in `preppyd`.

Checks run over ssh, without opening any window:
- `rpm -V` is clean, and the extension is `ACTIVE` from `/usr/share`.
- `preppy` exits 0, and the daemon runs from `/usr/libexec/preppyd`.
- `pprestore --dry-run` builds the plan without blocking. This exercises the new `.containerenv` read on every open window, and the location masking.

Tested by the user in the graphical session, all as expected:
- **V-07 / V-08:** a VS Code window from the `dev-vscode` toolbox was recorded to a test profile, restored into the container at its place, and shown as "already open" while it ran. The test profile was then removed.
- **G-01 / G-02:** with `~/.local/state/preppy/profiles` unreadable, the profile list showed "Could not read the profiles" with the error as plain text. The Stop dialog showed the fixed description with the error in a plain label. The directory mode was then restored; 0700 was checked afterwards.
- **GUI restore:** restoring a profile from the GUI works as before.

Still open: the items that need the user's decision (see the fourth-round table), and the `docs/design.md` K16 suggestion.
