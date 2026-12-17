# Profiles – Tasks

> Sources: `specs/profiles/requirements.md` (binding), `specs/record/requirements.md` (FR-213, FR-216), `specs/restore/requirements.md` (FR-301, FR-304, FR-310),
> `docs/protocol.md` §3, §4, §5.2, `AGENTS.md`.
> Repository: only **P** = `preppy` (Go). The extension is not affected.
> Status: done (2026-12-17).

## Rules

- `specs/record/tasks.md` § Rules apply as they are (a task is not done until its verification passes; the SPDX line; in git only `status`, `diff`, `log`, `show`; anything that changes the VM is asked about first; on a conflict with the requirements, stop and ask).
- `docs/protocol.md` changes only in T-601 and only for the approved change (user approval 2026-12-17): CLI 1.4.
- The recording format does not change (FR-602).
- Tests never read or write the user's recordings: `cmd/preppy` sets `XDG_STATE_HOME` and `XDG_CONFIG_HOME` in `TestMain`.
- Shared verification (**CHECK** below): `go build ./... && go vet ./... && go vet -tags vmbus ./... && test -z "$(gofmt -l .)"`

## Decisions

- **K-P1 · New methods, not a new argument:** `RecordStopProfile` and `RestorePlanProfile`; the old methods keep their signatures and mean `default` (FR-608, protocol §4).
- **K-P2 · The CLI needs 1.4 for every stop and restore**, also for `default`: it always calls the new methods. `MinRestoreMinor` is replaced by `MinProfileMinor` = 4. `ppsave start` still needs only 1.1.
- **K-P3 · The CLI lists, the daemon checks:** the list and the questions need no daemon method; the daemon checks the name again because it becomes a file name (FR-601).
- **K-P4 · A name starting with `-`** is read as an option on the command line: usage error, not `ProfileInvalid` (user decision 2026-12-17, FR-601). The daemon answers `ProfileInvalid`.

## Tasks

#### T-601 · Protocol: CLI 1.4 — ✅ done (2026-12-17)
- **Files:** `docs/protocol.md` §3.1, §3.2, §3.3, §4, §5.2, §6.
- **Covers:** FR-608 (contract).
- **Verification:** `git diff docs/protocol.md` contains only the approved change.

#### T-602 · Names, files, list — ✅ done (2026-12-17)
- **Files:** `internal/record/profile.go`, `internal/extproto/classify.go` (`ProfileInvalid`, 21) (+ tests).
- **Covers:** FR-601, FR-602, FR-606, FR-607; AC-601, AC-606, AC-607 (unit).
- **Verification:** CHECK `&& go test ./internal/record/ ./internal/extproto/`

#### T-603 · Calling terminal — ✅ done (2026-12-17)
- **Files:** `internal/procctx/procctx.go` (`ParentPIDs`), `internal/restore/caller.go`, `plan.go` (`Open.Caller`) (+ tests).
- **Covers:** FR-609; AC-609, AC-609b, AC-609d (unit).
- **Verification:** CHECK `&& go test ./internal/procctx/ ./internal/restore/`

#### T-604 · Daemon — ✅ done (2026-12-17)
- **Files:** `internal/daemon/recorder.go`, `restorer.go`, `cmd/preppyd/main.go` (+ tests).
- **Covers:** FR-602, FR-603, FR-604, FR-608 (`PlanStale`), FR-609; AC-603, AC-603d, AC-604, AC-608b, AC-609, AC-609c (unit).
- **Depends on:** T-602, T-603
- **Verification:** CHECK `&& go test ./internal/daemon/ ./cmd/preppyd/`

#### T-605 · Bus methods — ✅ done (2026-12-17)
- **Files:** `internal/service/service.go` (`Minor` = 4), `caller.go`; `internal/cliclient/client.go`, `restore.go` (+ tests).
- **Covers:** FR-608; AC-608 (unit).
- **Depends on:** T-601, T-604
- **Verification:** CHECK `&& go test ./internal/service/ ./internal/cliclient/`

#### T-606 · CLI — ✅ done (2026-12-17)
- **Files:** `cmd/preppy/profiles.go`, `main.go`, `restore.go`, `enable.go` (+ tests).
- **Covers:** FR-601, FR-603…FR-608; AC-601, AC-602…AC-608 (CLI side, unit).
- **Depends on:** T-605
- **Verification:** CHECK `&& go test ./cmd/preppy/`

#### T-607 · User documentation — ✅ done (2026-12-17)
- **Files:** `README.md`, `INSTALL.md`.
- **Verification:** the commands shown exist in `preppy`'s usage text.

#### T-608 · Bus test on the VM — ✅ done (2026-12-17)
- Run with the user's approval: the script creates and deletes `~/preppy-bustest` on the VM.
- **Covers:** FR-601, FR-608 on a real bus (introspection, `ProfileInvalid`, `RecordingMissing`).
- **Depends on:** T-605
- **Verification:** `tools/vm-bus-test.sh ./internal/service ./internal/cliclient` → `RESULT: PASS`
- **Result (2026-12-17):** `RESULT: PASS`: `Version` 4, introspection as in protocol §3.1, `../x` → `ProfileInvalid`, a missing profile → `RecordingMissing` with its path; no leftovers, main session unchanged.

#### T-609 · Real session on the VM — ✅ done (2026-12-17)
- Needs the user: RPM rebuild and installation (sudo), `systemctl --user stop preppyd`.
- **Steps:** save two profiles, one with two Ptyxis windows; reboot; open one Ptyxis window; `pprestore`, choose by number; check AC-605, AC-609. Then the open questions of the requirements: is there a needless scope warning for `ptyxis --new-window`.
- **Covers:** AC-602, AC-603, AC-605, AC-609 (end to end).
- **Depends on:** T-608
- **Verification:** the user confirms the result; the output of `pprestore` is written here.
- **Result (2026-12-17):** RPM built from `c7b389e`, installed by the user; VM rebooted at 19:22. The user reports that everything worked as expected. Seen on the VM afterwards (read-only): three profiles, `default` (the recording made before the upgrade, unchanged; AC-602), `test-two` and `coding-work`, files 0600, `profiles/` 0700 (AC-603).
- **Second run (2026-12-17 19:28, `pprestore default`: two Ptyxis windows, Files, Text Editor; run in the only Ptyxis window):** seen on the VM afterwards (read-only): two new shells in the running Ptyxis (19:28:20, 19:28:22), then Files and Text Editor; the calling shell (19:27:29) still runs. So both Ptyxis records were launched and not skipped (AC-609, launching). systemd started both `app-preppy-org.gnome.Ptyxis-*.scope` units: the move to a scope did not fail in this run. From SSH, `pprestore default --dry-run` then said "already open" for all four (AC-609c).
- **Placement:** confirmed by the user for the second run ("the windows were placed correctly"); that the calling window stays in place was part of the expected result the user confirmed for the first run.
- **Output of the second run** (pasted by the user; plan shortened): no scope warning; the two pre-check warnings are the known rule for several terminals with an ambiguous match (they open in the home directory).

  ```
  $ pprestore default
  Profile: default
  Restore plan (4 window(s), 4 to launch):
    1. org.gnome.Ptyxis.desktop: will launch (terminal (~): ptyxis --new-window -d ~)
    2. org.gnome.Ptyxis.desktop: will launch (terminal (~): ptyxis --new-window -d ~)
    3. org.gnome.Nautilus.desktop: will launch
    4. org.gnome.TextEditor.desktop: will launch
  Pre-check warnings:
    - #1, #2 org.gnome.Ptyxis.desktop: terminal match is ambiguous; will open in the home directory
  Continue? [y/N] y
  Result:
    1. org.gnome.Ptyxis.desktop: placed
    2. org.gnome.Ptyxis.desktop: placed
    3. org.gnome.Nautilus.desktop: placed
    4. org.gnome.TextEditor.desktop: placed
  ```

## To list when done

- `docs/design.md`: decision row K22, named profiles (added 2026-12-17 with the user's permission).
