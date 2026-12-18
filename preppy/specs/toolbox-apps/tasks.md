# Toolbox apps – Tasks

> Sources: `specs/toolbox-apps/requirements.md` (binding), `specs/record/requirements.md` (FR-207),
> `specs/restore/requirements.md` (FR-301, FR-302, FR-311), `docs/protocol.md` §2.3, `AGENTS.md`.
> Repository: only **P** = `preppy` (Go). The extension does not change.
> Status: done (2026-12-18). VM (0.2.0-2): AC-707 passed by hand; `tools/vm-record-test.sh` and `tools/vm-restore-test.sh` PASS (logs/vm-record-20261218-163923.log, logs/vm-restore-20261218-164029.log).

## Rules

- `specs/record/tasks.md` § Rules apply as they are (a task is not done until its verification passes; the SPDX line; in git only `status`, `diff`, `log`, `show`; anything that changes the VM is asked about first; on a conflict with the requirements, stop and ask).
- **Before any test on the VM, stop and tell the user** (user request 2026-12-18: they prepare a second toolbox container with VS Code first).
- Document changes only in T-701 and only the approved ones (requirements.md § "Changes to other documents"). `docs/design.md` is not changed: the suggested text goes to the user (T-708).
- Pure logic (container parsing, `Exec` parsing, shortcut selection, matching) uses no bus, clock or real file system; the outside world is given as `fs.FS` or functions.
- Shared verification (**CHECK** below): `go build ./... && go vet ./... && go vet -tags vmbus ./... && test -z "$(gofmt -l .)"`

## Decisions

- **K-T1 · Container in `procctx.Read`:** `<pid>/root/run/.containerenv` is read with the other `/proc` files, inside the existing pid-reuse guard (P-06). Only the `name=` line is used; its value may be quoted (`name="dev-vscode"`, verified on the VM).
- **K-T2 · Container exists:** `podman container exists <name>` (exit 0 = exists, 1 = missing; verified on the VM), 5 s timeout. podman is an external program, not a Go dependency. Any other result (podman missing, timeout) does not skip the window: the plan gets a warning "could not check container", and a failing `toolbox run` shows as "launch failed" (restore FR-307).
- **K-T3 · No new protocol key for the plan:** the command is the shortcut's `Exec`, which names the container (`toolbox run --container dev-vscode -- code`). The `.desktop` id is shown through the existing `app_id`: on the toolbox path it is the chosen shortcut's id (T-710; §3.2 wording changed with the user's approval 2026-12-18).
- **K-T4 · Parsing a `toolbox run` Exec:** after the existing `Exec` parsing, `argv[0]` has base name `toolbox` and `argv[1]` is `run`. Options with a value: `-c`/`--container`, `-d`/`--distro`, `-r`/`--release`, `--preserve-fds` (also `--opt=value`). `--` ends the options. The first other argument is the program. An unknown option makes the file not a candidate. No `--container` → not a candidate (toolbox's default container is out of scope).
- **K-T5 · Candidate files:** every `*.desktop` under `applications/` of the data directories (subdirectories give `a-b.desktop` ids, as `findDesktop`); for the same id the first data directory wins (XDG). Files that `Resolve` would skip (Hidden, Type ≠ Application, not shown in this desktop, TryExec not found) are not candidates. "XDG lookup order" of FR-704 = data directory order, then file id in byte order.
- **K-T6 · Several windows of one shortcut:** the restore FR-302 `new-window` rule applies unchanged. A single-instance application (VS Code) opens its second window only through a `new-window` action in the user's shortcut; without it the second window is "not opened" (as today).
- **K-T7 · Schema 4 only:** `minSchemaVersion` = `SchemaVersion` = 4. A file at the legacy config path is still read and is then rejected with `RecordingInvalid` (FR-702).

## Tasks

#### T-701 · Approved document changes — ✅ done (2026-12-18)
- **Files:** `docs/protocol.md` (§2.3 `wm_class` row), `specs/protocol/requirements.md` (`wm_class` row), `specs/record/requirements.md` (FR-207), `specs/restore/requirements.md` (FR-301, FR-311), `SECURITY_FIXES.md` (F-12 note).
- **Covers:** requirements.md § "Changes to other documents".
- **Verification:** `git diff` of these files contains only the approved changes.

#### T-702 · Container of a process — ✅ done (2026-12-18)
- **Files:** `internal/procctx/procctx.go` (`Process.Container`, `Container(proc, pid)`) (+ tests with `fstest.MapFS`: quoted and unquoted name, no file, no `name=`, pid reused).
- **Covers:** FR-701 (reading), K-T1.
- **Verification:** CHECK `&& go test ./internal/procctx/`

#### T-703 · Recording schema 4 — ✅ done (2026-12-18)
- **Files:** `internal/record/store.go` (`SchemaVersion` = 4), `load.go` (K-T7), `normalize.go` (`Window.Container`, `Window.WMClass`: only with a container), `testdata/*` (golden files) (+ tests).
- **Covers:** FR-701, FR-702; AC-701, AC-702, AC-702b (unit).
- **Depends on:** T-702
- **Verification:** CHECK `&& go test ./internal/record/`

#### T-704 · Shortcut selection (Layer 0) — ✅ done (2026-12-18)
- **Files:** `internal/resolve/toolbox.go` (new: K-T4, K-T5, FR-704 steps), `resolve.go` (`Launch.Container`; FR-703 priority; `Env.ContainerExists`; FR-706 reasons), `desktop.go` (listing the candidate files) (+ tests).
- **Covers:** FR-703…FR-706; AC-703, AC-704, AC-704b, AC-704c, AC-704d, AC-705, AC-706, AC-706b (unit).
- **Depends on:** T-703
- **Verification:** CHECK `&& go test ./internal/resolve/`

#### T-705 · Matching by wm_class + container — ✅ done (2026-12-18)
- **Files:** `internal/restore/match.go` (`MatchToolbox(before, now, wmClass, container, containerOf)`), `plan.go` (`Entry` chooses the rule) (+ tests: two containers, same `wm_class`; wrong container; old window).
- **Covers:** FR-707; AC-707 (unit).
- **Depends on:** T-703, T-704
- **Verification:** CHECK `&& go test ./internal/restore/`

#### T-706 · Daemon — ✅ done (2026-12-18)
- **Files:** `internal/daemon/recorder.go` (container to the recording), `restorer.go` (toolbox matching through `procctx` on `/proc`), `cmd/preppyd/main.go` (`ContainerExists` with `podman container exists`, K-T2) (+ tests).
- **Covers:** FR-701, FR-706b, FR-707; AC-706c (unit part).
- **Depends on:** T-702…T-705
- **Verification:** CHECK `&& go test ./...`

#### T-707 · VM test scripts and VM test — ✅ done (2026-12-18)
- **Files:** `tools/vm-record-test.sh`, `tools/vm-restore-test.sh` (schema 4; `wm_class` only on container windows).
- **Covers:** AC-701, AC-703…AC-707 on the VM.
- **Depends on:** T-706
- **Before starting:** stop and tell the user (second toolbox container with VS Code). Build, copy and install steps follow `INSTALL.md`; `sudo` steps are done by the user.
- **Verification:** the scripts pass on the VM; AC-707 checked by hand with two containers.

#### T-709 · Already open on the toolbox path — ✅ done (2026-12-18)
- **Files:** `internal/restore/plan.go` (`Open.ContainerOf`, FR-708 check), `internal/daemon/restorer.go` (passes `ContainerOf`), `specs/restore/requirements.md` (FR-310 note) (+ tests).
- **Covers:** FR-708; AC-708 (unit; on the VM with 0.3.0-1, 2026-12-18: `dev-vscode` launched and placed, `dev-vscode-for-gcc` "already open, skipped" while both shortcuts have `StartupWMClass=com.microsoft.VSCode`).
- **Verification:** CHECK `&& go test ./internal/restore/ ./internal/daemon/`

#### T-710 · Shortcut id in the plan and result — ✅ done (2026-12-18)
- **Files:** `docs/protocol.md` §3.2 (`app_id` row), `internal/restore/plan.go` (`Entry.AppID`, `Entry.Label`), `result.go`, `internal/daemon/restorer.go` (warning prefix) (+ tests).
- **Covers:** FR-705 (the plan shows the `.desktop` id). Found on the VM: with `StartupWMClass` both containers' windows were listed as `code-dev-toolbox.desktop`. Verified on the VM with 0.3.0-2 (2026-12-18): `pprestore --dry-run` lists `code-dev-toolbox.desktop` (will launch) and `code-dev-for-gcc-toolbox.desktop` (already open).
- **Verification:** CHECK `&& go test ./internal/restore/ ./internal/daemon/ ./cmd/preppy/`

#### T-708 · User documentation and design.md suggestion — ✅ done (2026-12-18)
- **Files:** `README.md` (toolbox apps: one shortcut per container and application, `toolbox run --container <name> -- <program>`; optional `StartupWMClass`; `new-window` action for a second window).
- **Covers:** —
- **Verification:** the shortcut example in `README.md` is the one tested in T-707. The `docs/design.md` suggestion is given to the user in the chat, not written to the file.
