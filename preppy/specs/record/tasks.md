# Record – Tasks

> Sources: `specs/record/requirements.md` (binding), `docs/protocol.md` (contract), `docs/design.md` §B, §C,
> `specs/protocol/tasks.md` (K-T1, rules), `AGENTS.md`.
> Repository: **P** = `preppy` (Go). This spec does not change the extension repository.
> Status: done.

## Rules

- `specs/protocol/tasks.md` § Rules apply as they are: a task is not done until its verification command passes; the SPDX line; in git only `status`, `diff`, `log`, `show`; before a new directory or script is used on the VM for the first time, the user is asked; the main session is not touched.
- If a conflict with `requirements.md` is seen, stop and ask.
- `docs/protocol.md` changes only in T-201, after the user approves the text.
- Pure logic (normalization, masking, encoding) uses no bus, clock or file system; the outside world is given through interfaces (`fs.FS`, a fake `Shell`, a fake caller).
- Tests that expect an error check the type and content of the result (`errors.Is`, result name, exit code).
- Shared verification (**CHECK** below): `go build ./... && go vet ./... && test -z "$(gofmt -l .)"`

## Tasks

### Contract

#### T-201 · protocol.md proposal (user approval) — ✅ done (2026-12-14, user approval: A)
- **Goal:** add the recording methods to the CLI interface and finalize §5.2. The proposed text is shown to the user first; `docs/protocol.md` is updated after approval.
- **Proposal content:**
  - `io.github.bakiatmaca.Preppy1` `Version` 0 → 1 (minor version bump, §4).
  - `RecordStart()` → `()`; `RecordStop()` → `(s path, u windows, as warnings)`.
  - Errors `io.github.bakiatmaca.Preppy1.Error.<Result>`; new results and proposed exit codes:
    `RecordingActive` 13 (FR-202), `NoRecording` 14 (FR-203, FR-214), `NothingRecorded` 15 (FR-214a), `RecordWriteFailed` 16 (FR-213b).
  - The existing §5.2 codes (2–12) become final instead of draft; the "Draft" marks are removed.
- **Covers:** FR-215, FR-216 (contract part).
- **Depends on:** —
- **Verification:** user approval + `git diff docs/protocol.md` contains only the approved changes.

### Pure logic

#### T-202 · Result table — ✅ done (2026-12-14)
- **Files:** `internal/extproto/classify.go` (+ test): the four results of T-201 are added to the `results` table; constructors `RecordingActive()`, `NoRecording()`, `NothingRecorded()`, `RecordWriteFailed(detail)`.
- **Covers:** FR-215 (distinct codes).
- **Depends on:** T-201
- **Verification:** CHECK `&& go test ./internal/extproto/` (including a test that checks that all exit codes in the table differ from each other)

#### T-203 · Masking and serial device paths — ✅ done (2026-12-14)
- **Files:** `internal/redact/redact.go` (+ test): `Argv(argv []string) []string` (FR-209 pattern table), `SerialPath(p string, byID map[string]string) (string, bool)` (FR-211; the by-id mapping is passed in from outside).
- **Covers:** FR-209, FR-211; AC-209, AC-211a/b (unit level).
- **Depends on:** —
- **Verification:** CHECK `&& go test ./internal/redact/`

#### T-204 · Process context — ✅ done (2026-12-14)
- **Files:** `internal/procctx/procctx.go` (+ test): `Read(fsys ProcFS, pid uint32) Process` — exe, argv (masked with T-203), cwd, cgroup unit, tty, `tpgid`, parent chain, allowlisted environment (FR-210 table). The `ProcFS` interface is `ReadFile` + `Readlink`; the real implementation is `/proc`, a fake in tests. A field that cannot be read is "absent"; the pids read can be logged (for AC-207a).
- **Covers:** FR-207, FR-210, FR-211 (reading the by-id mapping); AC-207a/b, AC-210.
- **Depends on:** T-203
- **Verification:** CHECK `&& go test ./internal/procctx/`

#### T-205 · Normalization — ✅ done (2026-12-14)
- **Files:** `internal/record/normalize.go` (+ test, `testdata/*.golden.json`): `Normalize(beginIDs []string, end []extproto.Window, procs map[uint32]procctx.Process, monitors []Monitor) Recording` (does not import `internal/daemon`; the daemon uses this package) — K10 filter, difference with Start, `stable_sequence` order, the `stacking_index` field. Pure.
- **Covers:** FR-204 (filter and difference), FR-205, FR-212; AC-204a/b, AC-205, AC-212.
- **Depends on:** T-204
- **Verification:** CHECK `&& go test ./internal/record/`

#### T-206 · Recording file — ✅ done (2026-12-14)
- **Files:** `internal/record/store.go` (+ test): `Path(getenv) string` (`$XDG_CONFIG_HOME/preppy/recording.json`, fallback `~/.config/preppy/`), `Encode(Recording) []byte` (deterministic: 2 spaces, fixed key order, trailing `\n`, `schema_version`, `recorded_at`), `Write(dir, data)` (temporary file + fsync + rename; a writer interface for error injection).
- **Covers:** FR-213, FR-213a, FR-213b; AC-213a/b/c/d/e.
- **Depends on:** T-205
- **Verification:** CHECK `&& go test ./internal/record/`

#### T-212 · Terminal context — ✅ done (2026-12-14)
- **Files:** `internal/procctx/terminal.go` (+ test): `Terminals(fsys ProcFS, pid uint32) []Terminal` — among the child processes of the pid (`/proc/*/stat` ppid), those with a controlling terminal: tty, cwd, `tpgid`, the masked argv of the foreground process. If the window count > 1 and the terminal count > 1, the "ambiguous" flag (in Normalize).
- **Covers:** FR-217; AC-217a/b.
- **Depends on:** T-204
- **Verification:** CHECK `&& go test ./internal/procctx/ ./internal/record/`

### Daemon

#### T-207 · Monitor topology — ✅ done (2026-12-14)
- **Files:** `internal/display/display.go` (+ test): the `org.gnome.Mutter.DisplayConfig.GetCurrentState` call (tested with a fake caller) → connector, vendor, product, serial. Error → `nil` + a warning text.
- **Covers:** FR-208; AC-208.
- **Depends on:** T-205
- **Verification:** CHECK `&& go test ./internal/display/`

#### T-213 · Nautilus locations — ✅ done (2026-12-14)
- **Files:** `internal/filemanager/filemanager.go` (+ test): reads the `org.freedesktop.FileManager1` `OpenWindowsWithLocations` (`a{sas}`) property with a fake caller; called only if there is a Nautilus window in the recording; the call is made with the `NoAutoStart` flag so as not to trigger D-Bus activation. Error → "absent" + a warning.
- **Covers:** FR-218; AC-218a/b. That the property exists at runtime is verified in T-211.
- **Depends on:** T-205
- **Verification:** CHECK `&& go test ./internal/filemanager/`

#### T-208 · Recording state machine — ✅ done (2026-12-14)
- **Files:** `internal/daemon/recorder.go` (+ test): `Recorder` — `Start()` (Checker.Begin, one open recording), `Stop()` (Checker.End → Normalize → NothingRecorded → procctx → display → store). No state outside memory. A fake `Shell`, a fake `ProcFS`, a fake display, a temporary directory.
- **Covers:** FR-201…FR-206, FR-214, FR-214a; AC-201a/b, AC-202, AC-203, AC-204c, AC-206, AC-214, AC-214a.
- **Depends on:** T-202, T-206, T-207, T-212, T-213
- **Verification:** CHECK `&& go test ./internal/daemon/`

#### T-209 · D-Bus methods — ✅ done (2026-12-14)
- **Files:** `internal/service/service.go` (+ `service_vmbus_test.go`): `RecordStart`, `RecordStop` are exported, `Minor` = 1; `cmd/preppyd/main.go` wires up the Recorder. Errors `io.github.bakiatmaca.Preppy1.Error.<Result>`.
- **Covers:** FR-201…FR-206 (bus level), FR-214.
- **Depends on:** T-201, T-208
- **Verification:** CHECK `&& go test ./... && tools/vm-bus-test.sh ./internal/service`

### CLI

#### T-210 · `preppy save` and `ppsave` — ✅ done (2026-12-14)
- **Files:** `internal/cliclient/client.go` (+ test), `cmd/preppy/main.go` (+ test): `preppy save start|stop`; first the handshake (FR-110), then the method; error name → result → exit code and message; `stop` prints the path, the window count and the warnings. If the base name of `argv[0]` is `ppsave`, the `save` subcommand is assumed (the shortcut = a symbolic link to `preppy`).
- **Covers:** FR-215, FR-216; AC-215, AC-216.
- **Depends on:** T-209
- **Verification:** CHECK `&& go test ./... && tools/vm-bus-test.sh ./internal/cliclient`

### End to end

#### T-211 · Recording in the nested shell — ✅ done (2026-12-15)
- **Status (2026-12-14):** `tools/vm-record-test.sh` → RESULT: PASS; FR-218 verified live for the first time (Nautilus 51.1 `OpenWindowsWithLocations`). **Open:** FR-217 cannot be verified in the headless environment (Ptyxis gets no size, so it does not start a shell; the script prints SKIP, not PASS) → to be verified by hand in the VM's real session. The task is done after this verification.
- **Status (2026-12-15):** FR-217 verified in the VM's real session: `ppsave start` → a new Ptyxis window, `cd /tmp` → `ppsave stop` in the same window; the recording has a single terminal context `pts/1`, cwd `/tmp`, foreground `ppsave stop`, not ambiguous (AC-217a). The daemon ran detached from the terminal (`setsid`); had there been another shell in the same Ptyxis process, the recording would have been "match ambiguous" (AC-217b; Ptyxis opens all windows in one process).
- **Files:** `tools/vm-record-test.sh` (a new script; the user is asked before the first run): nested headless shell (the isolation of `../preppy-shell-extension/tools/nested-test.sh`), the extension, `preppyd-devtools` (`PREPPY_DEV_DAEMON`), `ppsave start` → open `gnome-text-editor`, Nautilus (`rec/docs`) and a terminal (cwd `/tmp`) → `ppsave stop` → three windows in `recording.json` under a separate `XDG_CONFIG_HOME`; the Nautilus location and the terminal cwd in the recording (live verification of FR-217, FR-218); then `ppsave stop` without opening a new window → exit 14, `ppsave start` + `stop` → exit 15 and the file unchanged.
- **Covers:** FR-201, FR-204, FR-213, FR-214a, FR-216, FR-217, FR-218 end to end.
- **Depends on:** T-210
- **Verification:** `tools/vm-record-test.sh` exits 0; the main session state is the same before/after.

#### T-214 · Monitor geometry (schema 2) — ✅ done (2026-12-14; CHECK + `go test ./...` + `tools/vm-record-test.sh` PASS, AC-219 in the nested shell)
- **Files:** `internal/display/display.go` (+ test): logical monitors (`a(iiduba(ssss)a{sv})`) → x, y, scale, rotation, primary; logical size = mode size / scale (layout-mode 1; not verified → measure on the VM as in T-211). `internal/record`: the `Monitor` fields, `SchemaVersion` = 2, golden update.
- **Covers:** FR-219; AC-219.
- **Depends on:** T-207
- **Verification:** CHECK `&& go test ./internal/display/ ./internal/record/`

#### T-215 · Nautilus locations with several windows (extension 1.2) — ✅ done (2026-12-18)
- **Trigger:** a user test on the VM: three recorded Files windows were all "match ambiguous" and reopened at the home folder. Spike 07 (`preppy-spikes/spikes/07-nautilus-windows/RESULT.md`): `get_gtk_window_object_path()` is the `OpenWindowsWithLocations` key. FR-218, protocol.md §2.3/§4 changed with the user's approval (2026-12-18).
- **Files:** `docs/protocol.md` (§2.3 `gtk_window_object_path`, §4 v1.2, §6); `internal/extproto/windows.go` (+ test): rows per minor (1 = 0, 2 = 0 + `gtk_window_object_path`), `MinWindowObjectPathMinor`, `GtkWindowObjectPath()`; `internal/record/locations.go` (+ test): `AttachLocations(…, minor, …)` matches by path from 1.2, the old rule below; `UnmatchedLocations`, `UnmatchedLocationsWarning`; `internal/daemon/recorder.go` (+ test): the Stop warning. **E:** `extension.js` (`VERSION` 2, the key), `tests/check-windows.js`, `tests/interface.sh`, `tests/caller-exit.sh`. `tools/vm-record-test.sh`: two Files windows.
- **Covers:** FR-218; AC-218c, AC-218d (AC-218a/b unchanged).
- **Depends on:** T-213
- **Verification:** CHECK `&& go test ./...` ✅; E: `SCENARIO=tests/interface.sh tools/nested-test.sh`, `SCENARIO=tests/get-windows.sh …`, `SCENARIO=tests/caller-exit.sh …`, `tools/unit-test.sh` ✅ (2026-12-18); `tools/vm-record-test.sh` RESULT: PASS (2026-12-18: two Files windows, each with its own folder, no warning).

## To list when done

- Decisions that are hard to change after the lock: the `recording.json` schema (`schema_version` 1), the CLI method signatures, the exit codes.
- Behaviour the tests do not cover (e.g. an empty serial on real monitors, the `/proc` view of Flatpak processes).
