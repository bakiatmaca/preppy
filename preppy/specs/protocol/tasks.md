# Protocol – Tasks

> Sources: `specs/protocol/requirements.md` (binding), `docs/protocol.md` (contract), `AGENTS.md`,
> `../preppy-shell-extension/AGENTS.md`, `../preppy-shell-extension/tools/nested-test.sh`,
> `../preppy-spikes/spikes/05-protocol-checks/` (probe pattern, `caller.js`).
> Repositories: **P** = `preppy` (Go), **E** = `preppy-shell-extension` (GJS).
> Status: done.

## Decisions (2026-12-14, approved by the user)

- **K-T1 · Start/Stop:** the Start/Stop methods of the CLI belong to the record spec (requirements.md → Out of scope). In this spec AC-108a/b and AC-109a…h are verified at daemon level with a fake bus, through the **internal check** (`internal/daemon`) that the daemon will use at Start/Stop. The "message/result code in the CLI output" part is deferred to the record spec; **partial** in the AC table.
- **K-T2 · AC-102b:** there is no sudo on the VM, so no files can be put into `/usr/bin` and `/usr/libexec`. The allow-list matching is verified with a unit test of a pure JS module; end to end in the nested shell only with the development path (`PREPPY_DEV_DAEMON`). The end-to-end test with the real `/usr` paths is deferred to the packaging phase; **partial** in the AC table.

## Rules

- A task does **not count as done until its verification command passes** (AGENTS.md). If the command does not pass, the task stays open and the reason is written down.
- Each task ends in one clean session. If a conflict with requirements.md or protocol.md is seen during a task, stop and ask; these two files are not changed in tasks.
- First line of new source files: `// SPDX-License-Identifier: GPL-2.0-or-later` (`# SPDX-…` in scripts).
- The user makes the commits. In git only `status`, `diff`, `log`, `show`.
- **VM:** `ssh preppy-vm`; no sudo and no package installation. The main session (gnome-shell, dconf, portals, the main session bus) is **not touched**. All shell tests run in the nested headless shell, with the isolation of `nested-test.sh`: `dbus-run-session`, `GSETTINGS_BACKEND=memory`, a separate `XDG_DATA_HOME` and a separate `XDG_RUNTIME_DIR` (0700), `--no-x11`; at the end the FUSE mounts are unmounted, and leftovers and the main session state (`enabled-extensions`, `disabled-extensions`, `xdg-document-portal`) are compared before/after.
- Before a **new directory or script** is used on the VM for the first time, the user is asked (first runs of T-002, T-033, T-041).
- There is no `dbus-daemon`, `dbus-run-session` or `gjs` on the local machine. So:
  - local `go test ./...` runs only with fake interfaces;
  - Go tests that need a real bus are written with the `//go:build vmbus` tag and run on the VM with `tools/vm-bus-test.sh`;
  - GJS unit tests run on the VM with `gjs -m` (without the shell).
- CLI result names, exit codes and messages are written with the **draft** values of `docs/protocol.md` §5.2 and kept in a single table (`internal/extproto`); if they change in the CLI spec, only that table changes.
- In test-writing tasks, tests that expect an error check the type/content of the result.
- If the shared test infrastructure (nested-test.sh, lib.sh, vm-bus-test.sh) changes, the verification commands of the tasks that depend on it are run again.
- If a task changes behaviour that a test of an earlier task expects, it updates that test and runs that task's verification command too.
- When done, list separately the API decisions that are hard to change after the lock and the behaviour the tests do not cover.

## Test-first flow and the lock

The daemon's logic that validates the extension reply (mandatory keys, types, "absent" values, unknown enums, version compatibility, FR-109 results) is gathered as **pure functions** in the `internal/extproto` package. It uses no bus, clock or file system.

1. **T-010, T-011:** tests only + stubs that compile. The stub bodies return `errNotImplemented` (or the zero value); so `go vet ./...` (hook: `.claude/hooks/go-check.sh`) passes.
   - **Every test fails against the stub;** not a single test may pass against the stub. A condition that could pass by chance with the stub's zero value (e.g. "no windows returned", "no panic") is not tested on its own, only together with the expected result.
   - **Tests that expect an error check the type and content of the error:** `errors.Is(err, ErrMissingKey)` / `errors.Is(err, ErrWrongType)` and the name of the missing key (and the record's `id`, if any) in the error text. `err != nil` alone is not enough; the stub's `errNotImplemented` matches none of these sentinels.
2. **T-012 (user):** reviews the tests, checks that no test passes against the stub, approves, commits and creates the `.claude/tests-locked` file. From then on `.claude/hooks/lock-tests.sh` blocks every edit of a `*_test.go` file.
3. **T-013, T-014:** implementation only. If a test looks wrong, the test is not changed; stop and ask.
4. **T-015 (user):** after the implementation is committed, the lock is removed (later tasks write their own tests).

Since the lock covers all `*_test.go` files in the repository, only T-013 and T-014 are done between T-012 and T-015.

## Tasks

### Daemon foundation

#### T-001 · godbus dependency
- **Repository:** P
- **Goal:** add `github.com/godbus/dbus/v5` to go.mod (FR-111: approved) and write the smallest package that uses it, so that it stays after `go mod tidy`.
- **Files:** `go.mod`, `go.sum`, `internal/bus/bus.go` (`ConnectSession()`: a wrapper for the godbus session connection).
- **Covers:** FR-111; AC-111.
- **Depends on:** —
- **Verification:**
  ```
  go mod tidy && go build ./... && go vet ./... && test -z "$(gofmt -l .)" && test "$(go list -m all | grep -i dbus)" = "$(go list -m all | grep '^github.com/godbus/dbus/v5 ')"
  ```

#### T-002 · VM bus test runner + FR-109e
- **Repository:** P
- **Goal:** a script that runs the Go tests that need a real bus on the VM. The first test measures the (e) error name, which is not verified in protocol.md §7.
- **Files:**
  - `tools/vm-bus-test.sh`: builds the given packages with `CGO_ENABLED=0 go test -c -tags vmbus`, copies them to `~/preppy-bustest/` on the VM, runs them inside `dbus-run-session` with a separate `XDG_RUNTIME_DIR` (0700); at the end deletes the directory and compares leftover processes and the main session state before/after (the same checks as `nested-test.sh`). Exit: 0 if all tests and checks pass.
  - `internal/bus/bus_vmbus_test.go`: a call to the `org.gnome.Shell` destination on a bus without gnome-shell → error name `org.freedesktop.DBus.Error.ServiceUnknown` or `NameHasNoOwner`; the observed name is written to the test output.
- **Covers:** FR-109e (real bus); AC-109e (partly, bus level).
- **Depends on:** T-001
- **Verification:** `tools/vm-bus-test.sh ./internal/bus`

### Test first: pure validation (`internal/extproto`)

#### T-010 · Tests: window record
- **Repository:** P
- **Goal:** tests for validating `GetWindows` records (tests + stub only).
- **Files:** `internal/extproto/windows_test.go`; stub `internal/extproto/windows.go`:
  `RequiredKeys(minor uint32) []string`, `ParseWindows(minor uint32, recs []map[string]dbus.Variant) ([]Window, error)`, the `Window` struct, the `WindowType`/`ClientType` types (with an `Unknown` value), `MaximizeFlags`, the sentinel errors `ErrMissingKey`, `ErrWrongType` (defined in the stub, but the stub does not return them).
- **Test coverage** (test names `TestWindows…`):
  - For `minor 0` the mandatory list is the 20 keys of protocol.md §2.3; a `minor` higher than what the daemon knows uses the highest known row.
  - When each mandatory key is removed in turn, `errors.Is(err, ErrMissingKey)`; the error text has that key's name and (if any) the record's `id`. For a wrong variant type, `errors.Is(err, ErrWrongType)` and the key name.
  - On error no windows are returned (no partial data) — checked in the same test together with the error type.
  - An unknown key is ignored.
  - "Absent" values: `pid 0`, `app_id ""`, `gtk_application_id ""`, `sandboxed_app_id ""`, `wm_class ""`, `transient_for ""`, `workspace -1`; `monitor` is "absent" only when `connector == ""`, an empty `vendor`/`product`/`serial` is not "absent".
  - An unknown string in `window_type` and `client_type` → `Unknown` (an unknown `window_type` does not count as NORMAL); unknown bits in `maximize_flags` are ignored.
  - `frame_rect` is carried as is (no conversion); `w ≤ 0` or `h ≤ 0` → "size unknown" (the record is not rejected).
  - Keys outside the table (`title`, `startup_id`) are not carried into `Window`.
- **Covers:** FR-104, FR-106, FR-112, FR-113 (daemon side); AC-104 (daemon side), AC-112a.
- **Depends on:** T-001
- **Verification:** (compiles; at least one test fails, no test passes against the stub)
  ```
  go vet ./... && { out=$(go test ./internal/extproto/ -run '^TestWindows' -v 2>&1); printf '%s\n' "$out" | grep -q -- '--- FAIL' && ! printf '%s\n' "$out" | grep -q -- '--- PASS'; }
  ```

#### T-011 · Tests: version compatibility and FR-109 classification
- **Repository:** P
- **Goal:** tests for the pure functions that turn the results of extension calls into an FR-109 result (tests + stub only).
- **Files:** `internal/extproto/classify_test.go`; stub `internal/extproto/classify.go`:
  `Input` (the error name of the Preppy1 call, `Version`, the `GetExtensionInfo` result or error, its own exe path for `AccessDenied`), `Classify(Input) Result`, `CompareShell(begin, end ShellID) Result`, `Result.Name()`, `Result.ExitCode()`, `Result.Message()`, `MinExtensionMinor`.
- **Test coverage** (test names `TestClassify…`, `TestResult…`; protocol.md §4, §5.2, §5.3):
  - `Version < MinExtensionMinor` → b.
  - The `Preppy1` call returns `UnknownMethod` / `UnknownObject` / `UnknownInterface` **and** `GetExtensionInfo`:
    - empty `a{sv}` → a; `state` 2 / 6 / 99 → a (not installed and disabled give the same result);
    - 1 ACTIVE → b;
    - 3 ERROR → f, the `error` text verbatim in the message (`PREPPY-TEST-ERROR`);
    - 4 OUT_OF_DATE → g, "update the extension" in the message;
    - 8 / 7 / 5 → h, the same result for all three, "wait and try again" in the message;
    - `42` or a type other than `d` → `ExtensionFailed`, the raw value in the message;
    - the `GetExtensionInfo` call returns `Failed` + `PREPPY-TEST-QUERY-ERROR` → `ExtensionFailed`, the error name and text in the message;
    - the `GetExtensionInfo` call returns `ServiceUnknown` / `NameHasNoOwner` → e.
  - `AccessDenied` → c, the daemon's exe path in the message.
  - `ServiceUnknown` / `NameHasNoOwner` → e.
  - `Failed` and unrecognized error names → `ExtensionFailed`.
  - `CompareShell`: different `(pid, starttime)` → d; the same → success.
  - The `enabled` key does not affect the result (only `state` does).
  - The exit codes of all results differ from each other and match the §5.2 draft values; no input causes a panic (the panic check is in the same test as the expected result).
  - The result tests check `Result.Name()` and the message content (e.g. `PREPPY-TEST-ERROR`, "update the extension", the raw `42`); the stub's zero `Result` matches none of the expected values.
- **Covers:** FR-108, FR-109; AC-108a/b and AC-109a…h (pure level).
- **Depends on:** T-001
- **Verification:** (compiles; at least one test fails, no test passes against the stub)
  ```
  go vet ./... && { out=$(go test ./internal/extproto/ -run '^TestClassify|^TestResult' -v 2>&1); printf '%s\n' "$out" | grep -q -- '--- FAIL' && ! printf '%s\n' "$out" | grep -q -- '--- PASS'; }
  ```

#### T-012 · Approval and lock (user)
- **Repository:** P
- **Goal:** the user approves, commits and locks the tests.
- **Steps (user):**
  1. Reviews the tests of T-010 and T-011 (do the tests that expect an error check `errors.Is` and the key name/message content?).
  2. Checks the stub condition: the output of `go test ./internal/extproto/ -v` has `--- FAIL` lines and **no `--- PASS` at all** (the verification commands of T-010 and T-011).
  3. Commit → `touch .claude/tests-locked`.
- **Depends on:** T-010, T-011
- **Verification:**
  ```
  test -f .claude/tests-locked && git ls-files --error-unmatch internal/extproto/windows_test.go internal/extproto/classify_test.go && git diff --quiet HEAD -- internal/extproto/ && ! go test ./internal/extproto/ -v 2>&1 | grep -q -- '--- PASS'
  ```

#### T-013 · Implementation: window record
- **Repository:** P
- **Goal:** an implementation that passes the T-010 tests. The test files are not touched.
- **Files:** `internal/extproto/windows.go`
- **Covers:** the same as T-010.
- **Depends on:** T-012
- **Verification:**
  ```
  go test ./internal/extproto/ -run '^TestWindows' && go vet ./... && test -z "$(gofmt -l .)"
  ```

#### T-014 · Implementation: classification
- **Repository:** P
- **Goal:** an implementation that passes the T-011 tests. The test files are not touched.
- **Files:** `internal/extproto/classify.go`
- **Covers:** the same as T-011.
- **Depends on:** T-012
- **Verification:**
  ```
  go test ./... && go vet ./... && test -z "$(gofmt -l .)"
  ```

#### T-015 · Remove the lock (user)
- **Repository:** P
- **Steps (user):** commits T-013 and T-014 → `rm .claude/tests-locked`.
- **Depends on:** T-013, T-014
- **Verification:** `test ! -e .claude/tests-locked && go test ./...`

### Daemon D-Bus

#### T-020 · Extension client
- **Repository:** P
- **Goal:** the three calls the daemon makes to the extension and to GNOME Shell, and turning godbus errors into `extproto.Input`.
- **Files:** `internal/shellclient/client.go`, `internal/shellclient/client_test.go`.
  - A small `Caller` interface (on top of godbus `BusObject`); a fake `Caller` in the tests.
  - `Version()`: `org.gnome.Shell`, `/org/gnome/Shell/Extensions/Preppy`, `Properties.Get(org.gnome.Shell.Extensions.Preppy1, Version)`.
  - `GetWindows()`: `((ut)aa{sv})` → `ShellID` + raw records (validation in `extproto.ParseWindows`).
  - `ExtensionInfo()`: `/org/gnome/Shell`, `org.gnome.Shell.Extensions.GetExtensionInfo("preppy@bakiatmaca.github.io")`.
  - The `dbus.Error` name is kept; a reply with the wrong signature becomes an `ExtensionFailed` input.
  - If the `GetExtensionInfo` query fails, `Input.ExtInfoErr` is always filled (`extproto.Classify` counts a nil or empty `ExtInfo` with no error as "not installed"; if `ExtInfoErr` is filled, `ExtInfo` is ignored).
- **Covers:** FR-101 (caller side), FR-105, FR-108.
- **Depends on:** T-015
- **Verification:** `go test ./internal/shellclient/ && go vet ./... && test -z "$(gofmt -l .)"`

#### T-021 · Internal check for Start/Stop
- **Repository:** P
- **Goal:** the check that Start/Stop of the record spec will use (K-T1).
- **Files:** `internal/daemon/check.go`, `internal/daemon/check_test.go`.
  - `Begin() (Snapshot, extproto.Result)`, `End(begin Snapshot) (Snapshot, extproto.Result)`.
  - Order: `Version` → if incompatible, **`GetWindows` is not called**; on an `Unknown*` error, classification with `ExtensionInfo`; then `GetWindows` + `ParseWindows`.
  - `End`: a different `ShellID` → d, the recording is invalid, no result data is produced.
  - No panic for any input; the daemon process keeps running.
- **Test coverage:** a fake `shellclient` (records its calls): AC-108a (`GetWindows` not called), AC-108b (Begin compatible, at End only `Preppy2` + ACTIVE → b, recording invalid), AC-109a…h and the unknown/unreadable state, AC-105 (comparison of the shell identity at Begin/End).
- **Covers:** FR-105, FR-108, FR-109; AC-105, AC-108a/b, AC-109a…h (daemon level; the CLI part deferred by K-T1).
- **Depends on:** T-020
- **Verification:** `go test ./internal/daemon/ && go vet ./... && test -z "$(gofmt -l .)"`

#### T-022 · Daemon bus service
- **Repository:** P
- **Goal:** the daemon taking its own name and publishing `Preppy1.Version`.
- **Files:**
  - `internal/service/service.go`: the name `io.github.bakiatmaca.Preppy`, `/io/github/bakiatmaca/Preppy`, the `io.github.bakiatmaca.Preppy1` interface, `Version` (`u`) = 0, introspection (protocol.md §3.1), no signals. Exits with an error if the name cannot be taken.
  - `cmd/preppyd/main.go`: the existing `run` (version output) and its test are kept; `--version` → `run`, otherwise `serve`.
  - `internal/service/service_vmbus_test.go`: the service is started in the test process; `GetNameOwner` + `GetConnectionUnixProcessID` = the pid of the test process; `Preppy1` and `Version` `u` in the introspection.
- **Covers:** FR-110; AC-110a.
- **Depends on:** T-002, T-015
- **Verification:** `tools/vm-bus-test.sh ./internal/service`

#### T-023 · CLI version handshake
- **Repository:** P
- **Goal:** the CLI checking the daemon's interface and version.
- **Files:**
  - `internal/cliclient/client.go`: `Preppy1.Version` is read; if there is no interface, draft code 7 + "Daemon and CLI versions are incompatible"; if the name has no owner, draft code 9 + "preppyd is not running".
  - `cmd/preppy/main.go`: the existing `run` and its test are kept; `--version` → `run`, otherwise the handshake.
  - `internal/cliclient/client_vmbus_test.go`: a fake daemon with the same name that publishes only `Preppy2` → a non-zero code and the version message; no daemon → 9.
- **Covers:** FR-110; AC-110b.
- **Depends on:** T-022
- **Verification:** `tools/vm-bus-test.sh ./internal/cliclient`

### Extension

All verifications in this section run on the VM, in the nested headless shell; the main session is not touched.

#### T-030 · Scenario hook for `nested-test.sh`
- **Repository:** E
- **Goal:** to be able to run the tests of later tasks in the nested shell.
- **Files:** `tools/nested-test.sh`, `tests/smoke.sh`.
  - `SCENARIO=<script>`: runs after enabling, while the extension is `ACTIVE`, inside `dbus-run-session`; its exit code affects the result; its output goes to the log.
  - `SHELL_ENV="K=V …"`: given only to the environment of the nested `gnome-shell` process.
  - `EXT_FILES` can be extended; the `tests/` directory is copied to `~/preppy-nested/src/tests/` on the VM.
  - The existing checks (leftovers, main session state, separate `XDG_RUNTIME_DIR`) stay as they are.
  - `tests/smoke.sh`: `gdbus introspect --dest org.gnome.Shell --object-path /org/gnome/Shell` succeeds on the nested bus.
- **Covers:** infrastructure.
- **Depends on:** —
- **Verification:** `SCENARIO=tests/smoke.sh tools/nested-test.sh`

#### T-031 · Probe pattern caller
- **Repository:** E
- **Goal:** the pattern from Spike 05: a copy of `gjs-console` makes a D-Bus call from the wanted path; so `/proc/<pid>/exe` points to that path.
- **Files:**
  - `tests/caller.js` (adapted from the Spike 05 `caller.js`): calls the given method, prints the reply or the error name; `--unlink-self` (deletes its own file before the call), `--exit-after-send` (exits without waiting for the reply).
  - `tests/lib.sh`: `make_caller <path>` (a copy of `gjs-console`).
  - `tests/caller-smoke.sh`: the copy reads `GetConnectionUnixProcessID` + `/proc/<pid>/exe` for its own unique name and sees its copy path, and with `--unlink-self` the path with the ` (deleted)` suffix.
- **Covers:** infrastructure (for the AC-102 tests).
- **Depends on:** T-030
- **Verification:** `SCENARIO=tests/caller-smoke.sh tools/nested-test.sh`

#### T-032 · Interface + Version
- **Repository:** E
- **Goal:** publish `org.gnome.Shell.Extensions.Preppy1`.
- **Files:** `extension.js`, `tests/interface.sh`.
  - `enable()`: `Gio.DBusExportedObject` with the XML of protocol.md §2.1, at `/org/gnome/Shell/Extensions/Preppy` on `Gio.DBus.session`; no name ownership. `Version` = 0.
  - `disable()`: synchronous `unexport`.
  - At this stage `GetWindows` **always** returns `org.freedesktop.DBus.Error.AccessDenied` (no data leaks).
  - The APIs are checked against the gnome-shell 51.1 / gjs 1.90.2 source (not written from memory).
- **Test coverage (`tests/interface.sh`):** `Preppy1` in the introspection; `Version` `u`, `access="read"`; no `<signal>` in the `Preppy1` interface; no method/property that returns a title; `ListNames` the same before/after enabling; `Properties.Get Version` from gdbus succeeds and the value is 0.
- **Covers:** FR-101, FR-103, FR-106 (introspection), FR-107; AC-101, AC-103a, AC-103b, AC-106 (introspection part), AC-107a.
- **Depends on:** T-030
- **Verification:** `SCENARIO=tests/interface.sh tools/nested-test.sh`

#### T-033 · Pure allow-list module
- **Repository:** E
- **Goal:** the pure part of caller verification (K-T2).
- **Files:**
  - `callerCheck.js`: `trimDeleted(raw)` (trims once if it ends with exactly ` (deleted)`), `isAllowed(exe, devPath)` (`/usr/bin/preppyd`, `/usr/libexec/preppyd`, `devPath` if not empty; byte-for-byte equality). No dependency on the shell or GSettings.
  - `tests/unit/callerCheck.test.js`: the two fixed paths accepted; `…/preppyd (deleted)` trimmed and accepted; `… (deleted) (deleted)` trimmed once; similar but different paths (`/usr/bin/preppyd2`, `/tmp/preppyd`, a trailing `/`) rejected; `devPath` empty/undefined → only the fixed paths.
  - `tools/unit-test.sh`: copies the tests to `~/preppy-unit/` on the VM, runs them with `gjs -m` without the shell, deletes the directory.
- **Covers:** FR-102; AC-102b (**partial**, K-T2), AC-102d and AC-102e (logic).
- **Depends on:** —
- **Verification:** `tools/unit-test.sh`

#### T-034 · Sender verification wired in
- **Repository:** E
- **Goal:** the FR-102 steps on a `GetWindows` call.
- **Files:** `extension.js`, `tests/caller-check.sh`, `tests/caller-check-scenario.sh`.
  - `GetWindowsAsync(params, invocation)`: `invocation.get_sender()` → async `GetConnectionUnixProcessID` (`await Gio.DBus.session.call`) → `GLib.file_read_link('/proc/<pid>/exe')` → `trimDeleted` → `isAllowed(exe, GLib.getenv('PREPPY_DEV_DAEMON'))`. Any error or mismatch → `AccessDenied`, no window data.
  - At this stage the success path returns `org.freedesktop.DBus.Error.Failed: not implemented` (distinguishable from `AccessDenied`).
  - `tests/caller-check.sh` (local): runs `nested-test.sh` three times — `SHELL_ENV=PREPPY_DEV_DAEMON=<dev path>`, without the variable, with an empty value — and checks that the source has no `Gio.Settings`/`getSettings`.
  - Scenario: gdbus → `AccessDenied`; the copy at the dev path → not `AccessDenied` (in the run with the variable) / `AccessDenied` (in the other two runs); the dev path with `--unlink-self` → not `AccessDenied`; a copy at another path → `AccessDenied`.
- **Covers:** FR-102, FR-107; AC-102a, AC-102d, AC-102e, AC-102f, AC-102g (**partial**: the extension has no GSettings schema; static check + a run without the variable).
- **Depends on:** T-031, T-032, T-033
- **Verification:** `tests/caller-check.sh`

#### T-035 · Error path of verification
- **Repository:** E
- **Goal:** a caller that exits during the call (the pid cannot be obtained or the exe cannot be read) → `AccessDenied`.
- **Files:** `extension.js` (a log line with the reason for the rejection: `[Preppy] caller denied: <reason>`), `tests/caller-exit.sh`.
  - Scenario: the copy at the dev path calls with `--exit-after-send`; the extension log has the rejection line, no `JS ERROR`, the shell keeps running.
- **Covers:** FR-102; AC-102c.
- **Depends on:** T-034
- **Verification:** `SHELL_ENV=PREPPY_DEV_DAEMON=/home/preppy-onw/preppy-nested/bin/preppyd-dev SCENARIO=tests/caller-exit.sh tools/nested-test.sh`

#### T-036 · GetWindows data
- **Repository:** E
- **Goal:** return the field table to a verified caller.
- **Files:** `extension.js`, `tests/apps/windows.js`, `tests/get-windows.sh`, `tests/check-windows.js`.
  - `global.display.list_all_windows()` unfiltered; the 20 keys, types and "absent" values of protocol.md §2.3; `stacking_index` from the `sort_windows_by_stacking` order; `has_focus`; `shell` = fields 1 and 22 of `/proc/self/stat`. A getter exception → `Failed`, no partial data.
  - `tests/apps/windows.js` (Gtk4, gjs): N NORMAL windows; the title of one is `PREPPY-SECRET-TOKEN`; a modal dialog linked to one with `transient_for`; a window opened without `Gtk.Application` (`gtk_application_id` null).
  - `tests/check-windows.js`: `GetWindows` from the copy at the dev path; N+1 records; in each record the 20 keys with the right types, no extra keys; no `PREPPY-SECRET-TOKEN` in the serialized reply; the dialog's `transient_for` is the parent's `id`, `""` in the others; the "absent" value in null fields; `shell.pid` = `GetConnectionUnixProcessID("org.gnome.Shell")`, `starttime` = field 22 of `/proc/<pid>/stat`.
- **Covers:** FR-104, FR-105, FR-106, FR-112; AC-104, AC-105, AC-106 (reply part), AC-112b.
- **Depends on:** T-034
- **Verification:** `SHELL_ENV=PREPPY_DEV_DAEMON=/home/preppy-onw/preppy-nested/bin/preppyd-dev SCENARIO=tests/get-windows.sh tools/nested-test.sh`

#### T-037 · `frame_rect` unconverted
- **Repository:** E
- **Goal:** AC-113.
- **Files:** `tests/frame-rect.sh`, `tests/apps/windows.js` (if needed), a test-helper log line (in `extension.js`, only when the `PREPPY_TEST_LOG_RECTS` environment variable is set).
  - A virtual monitor with a scale other than 1: `org.gnome.Mutter.DisplayConfig.ApplyMonitorsConfig` on the nested bus (temporary method). **Not verified:** that the scale can be set in the nested headless shell.
  - `frame_rect` in `GetWindows` = the `get_frame_rect()` logged for the same window (x, y, w, h exactly).
  - **Fallback:** if the scale cannot be set (the method returns an error or `GetCurrentState` shows scale 1), the scenario verifies the same exact equality at scale 1 and prints `MODE: fallback scale=1`. Spike 05 is used as the evidence for scale ≠ 1 (main session, scale 1.25: logical monitor `(0,0,1536,864)`, `get_frame_rect()` of the maximized window `(0,32,1536,832)`; `05-protocol-checks/RESULT.md`). AC-113 then counts as **partial**; the task can still be completed, and the result is written into the task note.
  - If the scale can be set, the scenario prints `MODE: scale=<value>`; AC-113 full.
- **Covers:** FR-113; AC-113 (full, or partial with the fallback).
- **Depends on:** T-036
- **Verification:** `SHELL_ENV="PREPPY_DEV_DAEMON=/home/preppy-onw/preppy-nested/bin/preppyd-dev PREPPY_TEST_LOG_RECTS=1" SCENARIO=tests/frame-rect.sh tools/nested-test.sh`

#### T-038 · No outgoing calls, the daemon is not started
- **Repository:** E
- **Goal:** AC-107b.
- **Files:** `tests/no-outgoing.sh`.
  - `dbus-monitor` is started on the nested bus before enabling; enabling, a 5 s wait, then one `GetWindows` call.
  - In the log, all method calls coming from the shell's unique name go to `org.freedesktop.DBus` and only after the incoming `GetWindows`; `pgrep -x preppyd` is empty.
- **Covers:** FR-107; AC-107b.
- **Depends on:** T-036
- **Verification:** `SCENARIO=tests/no-outgoing.sh tools/nested-test.sh`

### Integration (last)

#### T-040 · preppyd development flag
- **Repository:** P
- **Goal:** while Start/Stop are not in the CLI yet (K-T1), trigger the real preppyd binary to talk to the extension.
- **Files:** `cmd/preppyd/check_devtools.go`, `cmd/preppyd/check_devtools_test.go` (both with `//go:build devtools` on their first lines after the SPDX line), if needed an untagged hook in `cmd/preppyd/main.go` (e.g. an empty `devFlags` variable that the tagged file fills in `init()`).
  - `preppyd --check-extension` exists **only in a binary built with `-tags devtools`**: it runs `internal/daemon.Begin` once; prints the result name, the message, the record count and the shell identity (`shell: <pid> <starttime>`; `0 0` on a failed result; for the AC-105 comparison in T-041) to stdout; exits with the (draft) exit code of the result. A development/test tool; it is not part of the D-Bus contract, the CLI or the distributed binary.
  - The tests use a fake `shellclient`, also with the `devtools` tag.
- **Covers:** infrastructure (for T-041).
- **Depends on:** T-021
- **Verification:**
  ```
  go test -tags devtools ./cmd/preppyd/ && go test ./... && go vet ./... && go vet -tags devtools ./... && test -z "$(gofmt -l .)" && go list -tags devtools -f '{{join .GoFiles " "}}' ./cmd/preppyd | grep -q check_devtools.go && ! go list -f '{{join .GoFiles " "}}' ./cmd/preppyd | grep -q check_devtools.go
  ```

#### T-041 · Real preppyd ↔ real extension
- **Repository:** E
- **Goal:** end-to-end verification; nested shell only.
- **Files:**
  - `tools/integration-test.sh`: from `PREPPY_REPO` (default `../preppy`), `CGO_ENABLED=0 go build -tags devtools -o … ./cmd/preppyd` (the `--check-extension` of T-040 is only built with this tag); copies the binary to the `PREPPY_DEV_DAEMON` path in the nested directory on the VM; uses `nested-test.sh` (`SCENARIO`, `SHELL_ENV`, choice of extension source) for every run. preppyd runs only on the nested bus; no call is made to the main session bus.
  - `tests/ext-error/` (`metadata.json` with the same uuid `preppy@bakiatmaca.github.io`, `enable()` throws `PREPPY-TEST-ERROR`), `tests/ext-out-of-date/` (same uuid, `shell-version: ["50"]`). The variants are installed only into the nested `XDG_DATA_HOME`.
  - The `tests/integration-*.sh` scenarios.
- **Runs:**
  1. The real extension + `tests/apps/windows.js`: `preppyd --check-extension` → success, N+1 records (AC-104), the shell identity the same as `GetConnectionUnixProcessID("org.gnome.Shell")` and `/proc/<pid>/stat` (AC-105). Then `gnome-extensions disable` → result a (AC-109a).
  2. `ext-error` → result f, `PREPPY-TEST-ERROR` in the output (AC-109f).
  3. `ext-out-of-date` → result g, "update the extension" in the output, its code differs from a's (AC-109g).
- **Mandatory checks** (if one fails, the result is FAIL):
  - a separate `XDG_RUNTIME_DIR` in every run;
  - the main session state (`enabled-extensions`, `disabled-extensions`, `xdg-document-portal`) the same before/after;
  - `~/.local/share/gnome-shell/extensions/preppy@bakiatmaca.github.io` **absent before and after the run** (if it exists before, the script exits with FAIL without installing anything);
  - the variants and the real extension only under `~/preppy-nested/data`: this directory is the copy target, and the `path` in the `GetExtensionInfo("preppy@bakiatmaca.github.io")` reply on the nested bus starts with `$HOME/preppy-nested/data/`;
  - at the end of the run no `preppyd`, nested shell or bus processes are left; `~/preppy-nested/{data,runtime}` are deleted.
- **Covers:** AC-104, AC-105, AC-109a, AC-109f, AC-109g (end to end).
- **Depends on:** T-036, T-040
- **Verification:** `tools/integration-test.sh`

## AC → task table

| AC | Task(s) | Status |
|---|---|---|
| AC-101 | T-032 | full |
| AC-102a | T-034 | full |
| AC-102b | T-033 | **partial** — `/usr/bin`, `/usr/libexec` end to end in the packaging phase (K-T2) |
| AC-102c | T-035 | full |
| AC-102d | T-033 (logic), T-034 (end to end, dev path) | full (with the dev path as the path) |
| AC-102e | T-033, T-034 | full |
| AC-102f | T-034 | full |
| AC-102g | T-034 | **partial** — the extension has no GSettings schema; static check + a run without the variable |
| AC-103a | T-032 | full |
| AC-103b | T-032 | full |
| AC-104 | T-010/T-013 (daemon), T-036 (extension), T-041 (end to end) | full |
| AC-105 | T-021, T-036, T-041 | full |
| AC-106 | T-032 (introspection), T-036 (reply) | full |
| AC-107a | T-032 | full |
| AC-107b | T-038 | full |
| AC-108a | T-011/T-014, T-021 | **partial** — CLI output in the record spec (K-T1) |
| AC-108b | T-011/T-014, T-021 | **partial** — CLI output in the record spec (K-T1) |
| AC-109a…h (+ unknown / unreadable state) | T-011/T-014, T-021; e: T-002; a, f, g: T-041 | **partial** — CLI output in the record spec (K-T1) |
| AC-110a | T-022 | full |
| AC-110b | T-023 | full |
| AC-111 | T-001 | full |
| AC-112a | T-010/T-013 | full |
| AC-112b | T-036 | full |
| AC-113 | T-037 | full |

No AC is left uncovered. The remaining part of the partial ones: K-T1 → the record spec; K-T2 → packaging; AC-113 with the fallback → an environment where the scale can be set (a physical machine or a nested setup with several monitors).

## Open risks

- **T-037** — *resolved (close, 2026-12-15): the scale was set to 1.25 with `DisplayConfig`, `MODE: scale=1.25`.* It was not verified that the scale of a virtual monitor can be set with `DisplayConfig` in the nested headless shell. If it cannot: fallback with exact equality at scale 1 + the Spike 05 evidence, AC-113 partial.
- **T-036 / T-041** — *resolved (close, 2026-12-15): `tests/apps/windows.js` opened in the nested shell (T-036, T-041).* That a Gtk4 test application can open in the nested `--no-x11` shell was seen in Spike 03b with Text Editor; it was not tried separately with a gjs + Gtk4 helper.
- **T-030:** failed on the first run because of timing and passed on a retry; the wait/timeout logic in nested-test.sh is to be looked at in a separate task.
