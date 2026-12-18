# Toolbox apps – Requirements

## Goal
Restore windows of applications that run inside toolbox containers: record
which container each window's process runs in, and on restore start the
application in that same container through the user's host `.desktop`
shortcut for it, so that the same application running in several containers
is restored to the right container and place, without any `StartupWMClass`
setup.
## In scope
- Windows whose process runs inside a **toolbox** container (the process's
  `/run/.containerenv` names the container: `name=…`).
- Recording: the container name and `wm_class` of each window (recording
  `schema_version` 4).
- Restore: launch through the host `.desktop` file whose `Exec` is
  `toolbox run --container|-c <name> [--] <program> …` and matches the
  window's container and program. This path takes priority even when GNOME
  maps the window to a `.desktop` file.
- Matching started windows by `wm_class` + container name, so that the same
  application running in several containers is told apart.
- Warn and skip: no matching shortcut, or the container no longer exists.
## Out of scope
- distrobox, plain podman and other container tools.
- Reading recordings with `schema_version` < 4 (no backward compatibility).
- Launching a command taken from the recording (argv): the command always
  comes from a host `.desktop` file.
- Creating or editing `.desktop` files for the user.
- Restoring terminals inside a container: a shell opened in a toolbox is
  restored on the host, as today.
- Starting or creating containers beyond what `toolbox run` does itself.
- Telling toolbox apart from distrobox (user decision 2026-12-18). Accepted
  consequence: a distrobox window also takes the toolbox path and, with no
  `toolbox run` shortcut for it, is skipped with a warning, even if GNOME
  recognizes it through an exported `.desktop` file.
- Reopening documents on the toolbox path (first version; see Open questions).

## Requirements
- **FR-701** On `ppsave stop`, for each recorded window with a `pid`, the
  daemon MUST read `/proc/<pid>/root/run/.containerenv`; if the file exists
  and has a `name=` line, the container name from it MUST be recorded in the
  window's `container` field, otherwise `container` MUST be `null`.
- **FR-702** The recording MUST have `schema_version` 4, and every window MUST
  carry `container` (string or `null`) and `wm_class`. `wm_class` MUST be the
  value sent by the extension only when `container` is non-null, and `null`
  otherwise (data minimization, security audit F-12; user decision
  2026-12-18). `preppy restore` MUST reject any other `schema_version` with
  `RecordingInvalid` (18) without starting any application.
- **FR-703** For a window with a non-null `container`, restore MUST use the
  toolbox path (FR-704…FR-707), even if its `app_id` names a `.desktop` file.
- **FR-704** The toolbox path MUST consider only host `.desktop` files (the
  XDG data directories, as in restore FR-302) whose parsed `Exec` is
  `toolbox run` with `--container <name>`, `--container=<name>` or
  `-c <name>` equal to the window's `container` ("candidates"). Among the
  candidates it MUST select, in this order:
  1. the candidates whose program (the first argument after the `toolbox run`
     options or `--`) has the same base name as the recorded `argv[0]`;
  2. otherwise the candidates whose `StartupWMClass` equals the recorded
     `wm_class`;
  3. otherwise the only candidate, if there is exactly one.
  If a step yields several files, the first in XDG lookup order MUST be used
  and the plan MUST show a warning naming the other files.
- **FR-705** The application MUST be started with the selected file's `Exec`,
  without documents; nothing from the recorded `argv` may be added to the
  command. The plan MUST show the container name and the `.desktop` id.
- **FR-706** The pre-check MUST mark the window "will be skipped" when
  (a) FR-704 selects no file: the reason MUST name the container, the recorded
  `argv[0]` and `wm_class`; or (b) the container does not exist: the reason
  MUST name the container. A stopped container MUST NOT cause a skip.
- **FR-707** On the toolbox path, a started window MUST be matched to the
  record (in place of restore FR-311's AppID rule) when it is the first new
  NORMAL window that did not exist before the launch whose `wm_class` equals
  the recorded `wm_class` and whose process runs in the recorded container
  (FR-701 applied to its `pid`). Among several records waiting for the same
  `wm_class` and container, the one with the smallest `stable_sequence` MUST
  be matched first.

- **FR-708** A window with a non-null `container` MUST be marked "already
  open, skipped" (restore FR-310) only when, before the restore, an open
  NORMAL window has the recorded `wm_class` and its process runs in the
  recorded container (FR-701 applied to its `pid`); its `app_id` MUST NOT be
  used for this check. The window of the calling terminal does not count
  (profiles FR-609). (Added 2026-12-18, user decision.)

### Changes to other documents (approved by the user 2026-12-18)
- `docs/protocol.md` §(window keys) and `specs/protocol`: `wm_class` is no
  longer "never used as an identity": the toolbox path uses it, together with
  the container, for matching (FR-707). The extension does not change.
- `docs/protocol.md` §3.2 plan and result records: `app_id` of a toolbox
  window is the chosen shortcut's id (FR-705), because windows of several
  containers may share one recorded AppID (`StartupWMClass`). Approved
  2026-12-18; no new key, the CLI does not change.
- `specs/record` FR-207: the daemon also reads `/proc/<pid>/root/run/.containerenv`
  (only `name=` is used) and writes `container`; `wm_class` is written only
  for container windows (FR-702) instead of "not written (F-12)".
  `SECURITY_FIXES.md` F-12 gets a note on this exception.
- `specs/restore` FR-301: only `schema_version` 4 is supported (FR-702).
- `specs/restore` FR-310: on the toolbox path the "already open" check is
  FR-708.
- `specs/restore` FR-311: on the toolbox path the matching rule is FR-707, and
  the pid is used to find the window's container.

## Acceptance criteria
- **AC-701** (FR-701) Given: VS Code open from the `dev-vscode` toolbox and
  Text Editor open on the host. When: `ppsave start`, open both, `ppsave stop`.
  Then: the VS Code window has `container: "dev-vscode"`, the Text Editor
  window `container: null`.
- **AC-702** (FR-702) Given: a recording with `schema_version` 3. When:
  `pprestore`. Then: `RecordingInvalid`, exit code 18; no process was started.
- **AC-702b** (FR-702) Given: any new recording. When: reading the file.
  Then: `schema_version` is 4; every window has `container` and `wm_class`;
  `wm_class` is non-null only for windows with a non-null `container`.
- **AC-703** (FR-703) Given: `code-dev-toolbox.desktop` with
  `StartupWMClass=com.microsoft.VSCode`, so the recorded `app_id` is
  `code-dev-toolbox.desktop`. When: `pprestore --dry-run`. Then: the plan
  shows the toolbox path with container `dev-vscode`.
- **AC-704** (FR-704 step 1) Given: shortcuts for VS Code and another program
  in `dev-vscode`, no `StartupWMClass`. When: `pprestore --dry-run`. Then: the
  VS Code window uses the VS Code shortcut.
- **AC-704b** (FR-704 step 2) Given: a shortcut whose program name differs
  from the recorded `argv[0]` base name, with `StartupWMClass` equal to the
  recorded `wm_class`, and a second shortcut for the same container. When:
  `pprestore --dry-run`. Then: the shortcut with the `StartupWMClass` is used.
- **AC-704c** (FR-704 step 3) Given: one shortcut for the container, program
  name and `StartupWMClass` do not match. When: `pprestore --dry-run`. Then:
  that shortcut is used.
- **AC-704d** (FR-704) Given: two shortcuts matching in step 1. When:
  `pprestore --dry-run`. Then: the first in XDG order is used; the plan warns
  and names the other.
- **AC-705** (FR-705) Given: a toolbox window. When: `pprestore --dry-run`.
  Then: the command is the shortcut's `Exec`; container and `.desktop` id are
  shown; no recorded argument is in the command.
- **AC-706** (FR-706a) Given: no shortcut for the container. When:
  `pprestore --dry-run`. Then: "will be skipped" with container, `argv[0]`
  and `wm_class` in the reason.
- **AC-706b** (FR-706b) Given: the recorded container was removed. When:
  `pprestore --dry-run`. Then: "will be skipped" naming the container.
- **AC-706c** (FR-706) Given: the container exists but is stopped. When:
  `pprestore --yes`. Then: the container starts, the window is placed.
- **AC-707** (FR-707) Given: VS Code open in two toolbox containers (separate
  user-data dirs), each with its own shortcut, at different places. When:
  `ppsave start`/`stop`, close both, `pprestore --yes`. Then: each window
  opens in its own container and is placed at its own recorded place.

- **AC-708** (FR-708) Given: shortcuts with `StartupWMClass`; VS Code of
  container `other` is open; the recording has VS Code of `dev-vscode` and of
  `other`. When: `pprestore --dry-run`. Then: the `dev-vscode` window will be
  launched; the `other` window is "already open".

## Open questions
- Reopening documents on the toolbox path ("argv does not match Exec; will
  open without documents"): wanted if the effort is low; not in the first
  version.

## Verified on the VM (2026-12-18, read-only)
- `/proc/<pid>/root/run/.containerenv` of a `dev-vscode` process is readable
  by the user and has `name="dev-vscode"` (quoted).
- `podman container exists <name>` exits 0 for an existing container and 1
  for a missing one: usable for FR-706b.
