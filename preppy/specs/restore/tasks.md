# Restore – Tasks

> Sources: `specs/restore/requirements.md` (binding), `docs/protocol.md` (contract: extension 1.1 §2.6, CLI 1.2 §3.2),
> `docs/design.md` §D, §E, `preppy-spikes/spikes/06-placement/RESULT.md` (Spike 06), `AGENTS.md`.
> Repositories: **P** = `preppy` (Go), **E** = `preppy-shell-extension` (GJS; that repository's `AGENTS.md` applies).
> Status: done.

## Rules

- `specs/record/tasks.md` § Rules apply as they are (a task is not done until its verification command passes; the SPDX line; in git only `status`, `diff`, `log`, `show`; on the VM a new directory/script is asked about before first use; the main session is not touched; on a conflict with the requirements, stop and ask).
- `docs/protocol.md` was approved in this spec; the tasks do not change it. If a change is needed, the user is asked first.
- Pure logic (resolution, plan, scaling, matching, report text) uses no bus, clock, process launching or file system; the outside world is given through interfaces (`fs.FS`, a fake `Shell`, a fake launcher, a fake clock).
- Tests do not start real applications; tests that start applications run only in the nested shell (T-312).
- Shared verification (**CHECK** below): `go build ./... && go vet ./... && test -z "$(gofmt -l .)"`

## Tasks

### Prerequisites

#### T-301 · Monitor geometry, schema 2 (= record T-214) — ✅ done (2026-12-14, record T-214)
- **Goal:** the monitor's `x, y`, logical size and scale in the recording, for the FR-303 scaling and the FR-306 relative position.
- **Files/covers/verification:** `specs/record/tasks.md` T-214. When it is done there, it counts as done here too.
- **Depends on:** —

#### T-302 · Extension 1.1: `PlaceWindow` (E) — ✅ done (2026-12-15)
- **Files:** `preppy-shell-extension/extension.js` (+ a separate module, e.g. `placeWindow.js`), `tests/`: `PlaceWindow` in the XML; `Version` = 1; caller check (§2.2); `shell` identity check → `ShellChanged`; `id` → window, otherwise `WindowNotFound`; if not shown, wait for `shown` at most 5 s → `NotShown`; key type check → `InvalidArgs`; the §2.6 application order; unknown/disallowed keys `not_applied`.
- **Covers:** FR-306, FR-308 (extension side); AC-306, AC-306b (extension level).
- **Depends on:** —
- **Verification:** the E repository's own checks + a test script in the nested shell (two `--virtual-monitor`): the Spike 06 steps through `PlaceWindow`; each error name once; the main session unchanged. A new script → the user is asked first.

### Pure logic (P)

#### T-303 · Result table — ✅ done (2026-12-14)
- **Files:** `internal/extproto/classify.go` (+ test): `RecordingMissing` 17, `RecordingInvalid(detail)` 18, `PlanStale` 19, `RestoreActive` 20; classification of the extension errors `ShellChanged`, `WindowNotFound`, `NotShown`, `InvalidArgs` (§5.1).
- **Covers:** FR-301, FR-304, FR-308 (codes).
- **Depends on:** —
- **Verification:** CHECK `&& go test ./internal/extproto/` (including the test that all exit codes differ)

#### T-304 · Reading the recording — ✅ done (2026-12-14)
- **Files:** `internal/record/load.go` (+ test): `Load(data []byte) (Recording, error)`; schema 1 and 2; corrupt JSON, unknown `schema_version` → `RecordingInvalid`; a content digest (sha256) for `PlanStale`.
- **Covers:** FR-301; AC-301 (unit).
- **Depends on:** T-301, T-303
- **Verification:** CHECK `&& go test ./internal/record/` (the T-205 golden files pass through `Load` and give the same bytes with `Encode`)

#### T-305 · Layer 0 resolution — ✅ done (2026-12-15)
- **Files:** `internal/resolve/` (+ test, `.desktop` files in `testdata/`): AppID → `.desktop` (XDG_DATA_DIRS + Flatpak export directories, through `fs.FS`); `OnlyShowIn`/`NotShowIn`/`Hidden`/`TryExec`; `DBusActivatable` → `dbus`; `Exec=` field codes (`%f %F %u %U` empty, `%i %c %k`) → `exec`; terminal (record FR-217 context; if ambiguous, the home directory + a warning) → `terminal` (xdg-terminal-exec if present; otherwise the terminal flag table; otherwise `Exec=` + cwd); Nautilus location → `nautilus`; unresolvable → `skip` + a reason. A `command` for display (masked with redact).
- **Covers:** FR-302; AC-302 (unit).
- **Depends on:** T-304
- **Verification:** CHECK `&& go test ./internal/resolve/`

#### T-306 · Plan and pre-check — ✅ done (2026-12-15)
- **Files:** `internal/restore/plan.go` (+ test, golden): `BuildPlan(rec, resolved, currentMonitors, openWindows) (Plan, warnings)` — FR-303 (missing monitor → primary; scaling relative to the monitor; schema 1 → a warning; no cwd → the home directory), FR-310 (AppIDs that are already open), the FR-305 order; if there is no extension, FR-310 is skipped + a warning. Conversion to the §3.2 plan record.
- **Covers:** FR-303, FR-305 (order), FR-310; AC-303, AC-310 (unit).
- **Depends on:** T-305
- **Verification:** CHECK `&& go test ./internal/restore/`

#### T-307 · Matching — ✅ done (2026-12-15)
- **Files:** `internal/restore/match.go` (+ test): the window id set before the launch + a new `GetWindows` → the K10-filtered new window with the same AppID and the smallest `stable_sequence`; the pid is not used.
- **Covers:** FR-311; AC-311 (unit).
- **Depends on:** T-306
- **Verification:** CHECK `&& go test ./internal/restore/`

### Daemon (P)

#### T-308 · Launchers — ✅ done (2026-12-15)
- **Files:** `internal/launch/` (+ test): `org.freedesktop.Application.Activate` (through bus.Caller), `Exec=` (session environment, cwd, output discarded; the launched application must not stay in preppyd's systemd unit, otherwise it is closed when preppyd restarts → proposal: `app-preppy-<AppID>-<random>.scope` with `org.freedesktop.systemd1.Manager.StartTransientUnit`; **the user is asked at the start of the task**), xdg-terminal-exec, `FileManager1.ShowFolders`. Interface `Launcher`; a fake caller and a fake `exec` in tests.
- **Covers:** FR-302 (execution), FR-307 (`launch_failed`); AC-307 (unit).
- **Depends on:** T-305
- **Verification:** CHECK `&& go test ./internal/launch/`

#### T-309 · Executor — ✅ done (2026-12-15)
- **Files:** `internal/daemon/restorer.go` (+ test): a single restore lock (`RestoreActive`); the last plan + 10 min + a content digest (`PlanStale`); launch in order → match within 20 s (fake clock) → `PlaceWindow` (monitor connector + relative `rect` + workspace + state) → a `GetWindows` check after ≥ 1 s (`partial`) → at the end `activate` in `stacking_index` order, the focused one last, minimized ones excluded; a per-window error does not stop the others; `ShellChanged` → the remaining ones are not started, `ShellRestarted`; extension missing/old → `not_placed` + a warning.
- **Covers:** FR-304 (plan validity), FR-305, FR-306, FR-307, FR-308; AC-304c, AC-305b, AC-306c, AC-307, AC-308, AC-308b (unit).
- **Depends on:** T-302 (contract; the test uses a fake extension), T-306, T-307, T-308
- **Verification:** CHECK `&& go test -race ./internal/daemon/`

#### T-310 · CLI interface 1.2 (daemon side) — ✅ done (2026-12-15)
- **Files:** `internal/service/service.go` (+ test): `Minor` = 2, `RestorePlan`, `RestoreRun`, introspection the same as §3.1; wiring in `cmd/preppyd/main.go`. `internal/cliclient` (+ test): `MinRestoreMinor` = 2, `RestorePlan`, `RestoreRun` (timeout: number of `launch` × 30 s + 30 s).
- **Covers:** FR-301…FR-308 (contract); §3.2.
- **Depends on:** T-309
- **Verification:** CHECK `&& go test ./internal/service/ ./internal/cliclient/` and `tools/vm-bus-test.sh ./internal/service ./internal/cliclient` (introspection the same as §3.1, `RestorePlan` → `RecordingMissing` 17)

### CLI (P)

#### T-311 · `preppy restore` / `pprestore` — ✅ done (2026-12-15)
- **Files:** `cmd/preppy/main.go` (+ `cli_test.go`): `restore [--dry-run] [--yes]`; argv[0] `pprestore`; plan and warnings at once; `Continue? [y/N]` (only `y`/`yes`; empty, EOF, anything else → "Cancelled", 0); `--dry-run` → `RestoreRun` is not called; the result report (human-readable statuses); version < 2 → 7.
- **Covers:** FR-304, FR-309; AC-304, AC-304b, AC-309.
- **Depends on:** T-310
- **Verification:** CHECK `&& go test ./cmd/preppy/`

### End to end

#### T-312 · Nested shell test — ✅ done (2026-12-15)
- **Files:** `tools/vm-restore-test.sh` (new → the user is asked first): the `vm-record-test.sh` layout; two `--virtual-monitor`; the 1.1 extension from the E repository; record (`ppsave`) → close the windows → `pprestore --yes`; checks: AC-301, AC-302 (`--dry-run`), AC-303, AC-304b (EOF), AC-304c, AC-305, AC-306, AC-306b, AC-306c, AC-307, AC-308 (extension disabled), AC-308b, AC-309, AC-310, AC-311; no leftover processes; the main session unchanged.
- **Covers:** all ACs (except maximize/fullscreen: they do not work in the headless shell, Spike 06).
- **Depends on:** T-302, T-311
- **Verification:** `tools/vm-restore-test.sh` → `RESULT: PASS`

#### T-313 · Real session verification — ✅ done (2026-12-15)
- **Goal:** Open questions: maximize and fullscreen; the user tries `ppsave` → restart → `pprestore` in a real session; Claude compares `recording.json` and the `GetWindows` output read-only.
- **Covers:** FR-306 (maximize, fullscreen); AC-306.
- **Depends on:** T-312
- **Verification:** the user's observation + the comparison. If it does not work, the user is asked whether to remove these two states from FR-306.
- **Result (2026-12-15):** maximize and fullscreen come back in a real session (`GetWindows` = recording). In addition, the terminal path was tried in a real session: `ptyxis --new-window -d /tmp`, the window at the recorded position, the `/tmp` tab correct, scope `app-preppy-org.gnome.Ptyxis-<pid>`. **Known limitation (user decision):** when Ptyxis's `restore-session` setting is on and it is started with no window open, it also opens its own saved session; `--new-window -d` is added to the same window as a tab → an extra tab. Half-screen tiling (`maximize_flags` 2) comes back untiled. Both were suggested for the design.md risk table.

#### T-314 · Files: one new window per recorded window (FR-302a) — ✅ done (2026-12-18)
- **Trigger:** Spike 07: `ShowFolders` adds tabs to an open Files window; `org.gtk.Application.Open(uris, "new-window", {})` opens a new window per URI. FR-302a added with the user's approval (2026-12-18).
- **Files:** `internal/resolve/resolve.go` (+ tests): command `Files: <first> (+N tabs)`; a Files window without locations gets `NautilusNoLocation` and no documents from the argv (open-documents FR-505: the argv is of the Files process, i.e. its first window); `internal/launch/launch.go` (+ test): `org.gtk.Application.Open([first], "new-window", {})` on the desktop id's bus name, then `ShowFolders(rest)`; a `ShowFolders` error is a warning (the window is open). `tools/vm-restore-test.sh`: step 10.
- **Covers:** FR-302a; AC-302a, AC-302b.
- **Depends on:** record T-215
- **Verification:** CHECK `&& go test ./...` ✅; `tools/vm-restore-test.sh` RESULT: PASS (2026-12-18: three Files windows `[a]`, `[b, c]`, `[d]` → `OpenWindowsWithLocations` the same three lists, each placed; AC-302b warning on both). **Not verified:** which window `ShowFolders` gives the tabs to in a real session when focus changes between the two calls (Spike 07).
- **Real session (2026-12-18, package 0.3.0-3, extension Version 2):** the user recorded three Files windows (`~/rpmbuild/RPMS/x86_64`, `~/Documents`, `starred:///`) and restored them: each reopened in its own window at its own location (user's observation; `recording.json` and `OpenWindowsWithLocations` read-only: three windows, none ambiguous). No window had a second tab, so the tab case is still verified only in the nested shell.

## To list when done

- Decisions that are hard to change after the lock: the plan/result record keys (§3.2), the `status` values, exit codes 17–20, the `PlaceWindow` keys (§2.6).
- Suggestions for design.md (written to the user, the file is not changed).
