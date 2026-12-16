# Open documents – Tasks

> Sources: `specs/open-documents/requirements.md` (binding), `specs/restore/requirements.md` and `tasks.md` (FR-302, FR-311; T-305…T-312),
> `docs/protocol.md` §3.2, §4, `docs/design.md` K5, `AGENTS.md`.
> Repository: only **P** = `preppy` (Go). The extension repository is not affected.
> Status: done (2026-12-15).

## Rules

- `specs/record/tasks.md` § Rules apply as they are (a task is not done until its verification command passes; the SPDX line; in git only `status`, `diff`, `log`, `show`; on the VM a new directory/script is asked about before first use; the main session is not touched; on a conflict with the requirements, stop and ask).
- `docs/protocol.md` changes only in T-502 and only for the approved change: `documents` (`as`) in the plan record, CLI 1.3 (user approval 2026-12-15). If any other change is needed, ask first.
- The recording format (`recording.json`, schema 2) does not change (FR-505). `internal/record` is only read.
- Pure logic (finding documents, placing field codes, the plan) uses no bus, process launching or real file system: the file system is given through `resolve.Env.Root` (`fs.FS`).
- Tests do not start real applications; tests that start applications run only in the nested shell (T-508).
- The existing restore tests (AC-505) must pass unchanged; if the expectation of an existing test has to change, stop and ask.
- Shared verification (**CHECK** below): `go build ./... && go vet ./... && test -z "$(gofmt -l .)"`

## Decisions

- **K-D1 · `%f`/`%u` and several documents** (user decision 2026-12-15): the first document is given, the rest become a plan warning (FR-502, AC-502f).
- **K-D2 · `documents` in the plan record** (user decision 2026-12-15): `as`, "absent" `[]`; CLI 1.3 (`Version` = 3). The CLI's `MinRestoreMinor` becomes 3: because of the §3.2 rule "all keys are required", a 1.3 CLI exits with `7` against a 1.2 daemon (they ship together in the package; packaging FR-406).
- **K-D3 · Where the notes go:** "argv does not match Exec", "application takes no documents", "non-local URI will not be passed", "document missing" (FR-503) and the K-D1 warning are window warnings (`resolve.Launch.Warnings` → plan `warnings`, with the prefix `#<order> <name>: `). No new plan key is added.

- **K-D4 · Plan display** (2026-12-15; the user left it to Claude): `documents` is the readable form: a local file as a full path (a `file://` URI is also converted to a path), a non-local URI as it is (FR-504, AC-504). The form given to the application (a `file://` URI for `%u`/`%U` and `Open`) appears in `command`.
- **K-D5 · AC-502 correction** (user decision 2026-12-15): AC-502 contradicted FR-502 (a plain path with `%U`). `%U` takes URIs; the argv of AC-502 was corrected to `file://` URIs.

## Tasks

### Prerequisite

#### T-501 · Probing applications on the VM (read-only + nested shell) — ✅ done (2026-12-15)
- **Goal:** Open questions 2 and 3: choosing the application for the end-to-end test; whether the file stays in Text Editor's argv.
- **Files:** none. Read-only on the VM: `grep -H '^Exec=\|^DBusActivatable=\|^Actions=' /usr/share/applications/{org.gnome.Papers,org.gnome.Loupe,org.gnome.TextEditor}.desktop`. In the nested shell (the user is asked first) `gnome-text-editor /tmp/x.txt` is started as the first instance and `/proc/<pid>/cmdline` is read.
- **Covers:** Open questions 2, 3.
- **Depends on:** —
- **Verification:** the outputs are written to the task note; for T-508 at least one application with an `Exec=` path (`%U`/`%F`) and, if there is one, a `DBusActivatable` application are chosen. The choice is presented to the user.
- **Interim result (2026-12-15, read-only):** `org.gnome.Papers.desktop`: `Exec=papers %U`, no D-Bus, `Actions=new-window` → candidate for the `Exec=` path. `org.gnome.Loupe.desktop`: `Exec=loupe %U`, `DBusActivatable=true` → candidate for `Open`. `org.gnome.TextEditor.desktop`: `Exec=gnome-text-editor %U`, `DBusActivatable=true`, `new-window` (`gnome-text-editor --new-window`). No Evince; the Flatpak export directory is empty. - **Result (2026-12-15, nested shell, with the user's approval):** all three applications started from a terminal as the first instance keep the document in argv: `papers x.pdf`, `loupe x.png` (`/proc/<pid>/cmdline`, cwd = the file's directory), `gnome-text-editor x.txt` (`comm` in the bus log). Open question 2: yes, it stays. That there is no document in argv when opened through GNOME's D-Bus activation is a known limit (requirements Goal). `Shell.Eval` is disabled → the window check in T-508 is done with `GetWindows`. **T-508 choice:** Papers (`Exec=` path, `%U`, `new-window` → AC-502e) and Loupe (D-Bus `Open`, AC-502d); both are started from a terminal with a document before the recording.

#### T-502 · Protocol: `documents` in the plan record, CLI 1.3 — ✅ done (2026-12-15)
- **Files:** `docs/protocol.md`: in the §3.2 plan record table `documents` | `as` | the documents to open, a full path or URI, in the form they are given (FR-504) | `[]`; "documents included" in the `command` row; in the §4 version list "`3` in v1.3 (`documents` added to the plan record)"; an open-documents row in the implementation status table. No other change.
- **Covers:** FR-504 (contract); K-D2.
- **Depends on:** —
- **Verification:** `git diff docs/protocol.md` is shown to the user; only the lines above changed.

### Pure logic (P)

#### T-503 · Document candidates — ✅ done (2026-12-15)
- **Files:** `internal/resolve/documents.go` (+ `documents_test.go`): `documents(exec []word, argv []string, cwd string, root fs.FS, uid) (docs []string, notes []string)` — FR-501 (a)–(e): the base name of the program word against argv[0] or argv[1] (interpreter); the fixed words of Exec are removed in order (field codes are not fixed); those starting with `-` are dropped, except those after `--` (`--` itself is dropped); those containing `***` and those under `/run/user/<uid>/doc/` are dropped; a URI (`scheme://`), an existing relative path against the cwd (`fs.Stat`, `rel`), an absolute path are documents; a relative path that does not exist is dropped silently. Documents are returned as an absolute path or URI. `splitExec` is reused.
- **Covers:** FR-501; AC-501, AC-501b, AC-501c, AC-501d (unit).
- **Depends on:** —
- **Verification:** CHECK `&& go test ./internal/resolve/`

#### T-504 · Field codes and `Resolve` integration — ✅ done (2026-12-15)
- **Files:** `internal/resolve/exec.go`, `resolve.go` (+ test): `execArgv` takes the documents: `%F`/`%U` → all documents, `%f`/`%u` → the first document + the K-D1 warning; for `%f`/`%F` `file://` → path, a non-local URI is skipped + a note; for `%u`/`%U` path → `file://` URI (percent encoding: `net/url`, AC-502b). If there is no field code, no document is given + "application takes no documents". FR-503: if a local file does not exist in `Root`, a warning, and that document is dropped. `Documents []string` (plan display; in the form they are given) and `URIs []string` (D-Bus `Open`) are added to `Launch`. Documents are looked for only on the `MethodExec` and `MethodDBus` paths, when the record has `Process.Argv`; the terminal and Nautilus paths do not change (FR-505). `Command` includes the documents (with redact). On the D-Bus path `Command` is "D-Bus Open: <name> <uri…>".
- **Covers:** FR-502 (field codes), FR-503, FR-505; AC-502, AC-502b, AC-502c, AC-502f, AC-503 (unit).
- **Depends on:** T-503
- **Verification:** CHECK `&& go test ./internal/resolve/` (the existing `resolve_test.go` expectations unchanged)

#### T-505 · Plan: the `new-window` rule and `documents` — ✅ done (2026-12-15)
- **Files:** `internal/restore/plan.go` (+ test): `ForNewWindow` is not applied to a window with documents (the last item of FR-502); for a window without documents the rule is the same (`started` is also filled by windows with documents). `Records()` adds `documents` to each record (`as`, `[]` if `action` ≠ `launch`).
- **Covers:** FR-502 (new-window), FR-504 (record); AC-502e (unit), AC-505.
- **Depends on:** T-502, T-504
- **Verification:** CHECK `&& go test ./internal/restore/` (the existing golden files change only by adding `documents: []`; any other difference → stop, ask)

### Daemon and CLI (P)

#### T-506 · Launcher: `Open` — ✅ done (2026-12-15)
- **Files:** `internal/launch/launch.go` (+ test): `MethodDBus` and `len(l.URIs) > 0` → `org.freedesktop.Application.Open(as uris, a{sv} {})`, `Activate` and `ActivateAction` are not called; error text "D-Bus Open failed". `MethodExec` does not change (the argv is ready from T-504).
- **Covers:** FR-502 (D-Bus); AC-502d (unit).
- **Depends on:** T-504
- **Verification:** CHECK `&& go test ./internal/launch/`

#### T-507 · CLI interface 1.3 and plan display — ✅ done (2026-12-15)
- **Files:** `internal/service/service.go` (+ test): `Minor` = 3. `internal/cliclient` (+ test): `MinRestoreMinor` = 3; `documents` is read in the plan record. `cmd/preppy/restore.go` (+ `restore_test.go`): under the window line each document on its own line ("document: <path|URI>"); `--dry-run` starts nothing.
- **Covers:** FR-504; AC-504 (unit); K-D2.
- **Note (2026-12-15):** `tools/vm-bus-test.sh ./internal/service ./internal/cliclient`: `service` passed (introspection, `Version` = 3). In `cliclient`, `TestHandshake`, `TestRecordOverBus`, `TestRestoreOverBus` did not pass: the `/usr/share/dbus-1/services/io.github.bakiatmaca.Preppy.service` file of the `preppy-0.1.0` RPM installed on the VM is also read on the private bus of `dbus-run-session`; the "no daemon" test activates the installed preppyd 1.2 (`version 2`), and the following tests cannot get the name. Unrelated to this change; present since the package was installed. The user removed the package (`sudo dnf remove preppy`); re-run: `RESULT: PASS`. If the package is installed on the VM again, the bus tests are affected again.
- **Depends on:** T-505
- **Verification:** CHECK `&& go test ./internal/service/ ./internal/cliclient/ ./cmd/preppy/` and `tools/vm-bus-test.sh ./internal/service ./internal/cliclient` (introspection the same as §3.1, `Version` = 3)

### End to end

#### T-508 · Nested shell test — ✅ done (2026-12-15)
- **Files:** a document scenario is added to `tools/vm-restore-test.sh` (a script change → the user is asked first): the application(s) chosen in T-501 are opened with two test files under `/tmp` → `ppsave` → close → one file is deleted → `pprestore --dry-run` (AC-504: two documents, a warning for the deleted one) → `pprestore --yes`; checks: the remaining document in the `/proc/<pid>/cmdline` of the new process (AC-502, AC-503), a window opened for the D-Bus application (AC-502d), the scenarios without argv/terminal/Nautilus the same as the earlier results (AC-505); no leftover processes; the main session unchanged.
- **Covers:** AC-502, AC-502d, AC-503, AC-504, AC-505 (end to end).
- **Depends on:** T-501, T-506, T-507
- **Verification:** `tools/vm-restore-test.sh` → `RESULT: PASS`
- **Result (2026-12-15):** step 9 was added to the script (the recording, like the other scenarios, is produced from the base recording with Python: Papers argv `[papers, a.pdf, <dir>/b.pdf]`, Loupe `[loupe, c.png]`, a second Papers without documents). `RESULT: PASS` (`logs/vm-restore-20261215-092701.log`): AC-501, AC-502, AC-502d, AC-502e, AC-503, AC-504; steps 1–8 passed unchanged (AC-505). **Finding:** when Papers is opened with a document, it maximizes the window itself after `PlaceWindow` → the result is "partially placed"; the Papers window without documents is placed. Since AC-502 only asks for the argv, the check accepts "placed or partially placed" (user decision 2026-12-15).

## To list when done

- Decisions that are hard to change after the lock: the `documents` key and its form (§3.2), `MinRestoreMinor` = 3.
- Suggestions for design.md (written to the user, the file is not changed):
  - Known limit: single-process applications opened through GNOME's D-Bus activation have no documents in argv (`--gapplication-service`) → they open without documents. Documents come back only if the application was started as the first instance from the command line with a document (T-501).
  - Risk table: an application opened with a document may change its window size itself after placement (Papers: maximize) → "partially placed" (T-508).
  - Risk table: for applications started with `flatpak run`, argv does not match Exec → the warning "argv does not match Exec" in the plan every time (K-D3).
  - Test environment: if the preppy package is installed on the VM, the private bus of `dbus-run-session` reads the package's activation file and the bus tests break (T-507).
