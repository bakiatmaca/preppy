# Open documents – Requirements

> **Approved** (2026-12-15, user). Decisions: with `%f`/`%u` and several documents, only the first document + a plan warning; a `documents` key in the plan record (CLI 1.3, `docs/protocol.md` §3.2).
> Sources: `specs/record/requirements.md` (FR-207, FR-209), `specs/restore/requirements.md` (FR-302, FR-311), `docs/protocol.md` §3.2, `docs/design.md` K5.

## Goal

The restore reopens an application with the documents in the recording. The source is the argv and cwd of the process that are already in the recording (record FR-207, masked: FR-209): the files and URIs given to the application in argv are given back to the same application with the `%f %F %u %U` field codes of the `.desktop` (or with `org.freedesktop.Application.Open` for a D-Bus application). The recording format does not change. Single-process applications opened through D-Bus have no documents in argv, so these applications keep opening without documents (a known limit).
## In scope

- Finding the document arguments: the recorded argv of the window process is compared with the `Exec=` line of the `.desktop`; arguments that do not match the fixed parts of Exec and are not options (do not start with `-`) are document candidates.
- Candidate types: an absolute file path; a relative path resolved against the recorded cwd; a URI of the form `scheme://`. A masked argument (containing `***`) is not used.
- Giving them back: on the `Exec=` path `%F`/`%U` take all documents in a single launch, `%f`/`%u` take one document; if there is no field code, no document is given and a note is added to the plan. For a D-Bus application, `org.freedesktop.Application.Open(uris)`. A file is given as a path for `%f`/`%F`, and as a `file://` URI for `%u`/`%U` and `Open`.
- Pre-check: a file that does not exist at restore time → the application opens without the document, a warning in the report.
- The documents to open on each window line of the plan report.
- Only windows launched through `Exec=` and D-Bus; the terminal and Nautilus rules do not change.
## Out of scope

- Other document sources: GTK "recently used" (`recently-used.xbel`), the window title, `/proc/<pid>/fd`. The recording format does not change.
- The documents of single-process applications opened through D-Bus (not in argv).
- In-application state: tabs, cursor/scroll position, unsaved changes.
- Flatpak document portal paths (`/run/user/<uid>/doc/…`): even if seen in argv, they are not used as documents.
- Exactly matching which window a document opens in: each window uses the argv of its own process; windows of the same process are not told apart (design.md K5).
- Checking whether remote/network URIs (`https://`, `sftp://` …) are reachable: they are given as they are.
- Finding document arguments with Layer 1 (LLM).
## Requirements

- **FR-501** Document candidates: for a window that will be launched through `Exec=` or D-Bus and has a process argv in the recording, the daemon must find the document candidates as follows (MUST):
  - (a) The base name of the program word of `Exec=` must match the base name of argv[0] or of argv[1] (interpreter launch, e.g. `python3 /usr/bin/x`); if it does not match, the window has no documents and the note "argv does not match Exec" appears in the plan.
  - (b) From the arguments after the matching word, the fixed words of Exec are removed in order.
  - (c) Of the rest, those starting with `-` are dropped (except those after `--`).
  - (d) Those containing `***` and paths under `/run/user/<uid>/doc/` are dropped.
  - (e) A remaining argument is a document if: it is a URI of the form `scheme://`; the path resolved against the recorded cwd at restore time is an existing file or directory; or it is an absolute path (starts with `/`). A relative argument that does not exist is dropped silently.
- **FR-502** Giving the documents: for a window with documents
  - On the `Exec=` path, if there is `%F`/`%U`, all documents must be given in place of the field code in a single launch (MUST); if there is `%f`/`%u`, only the first document must be given and the remaining documents must appear as a warning in the plan report (user decision 2026-12-15); if there is no field code, no document must be given and the note "application takes no documents" must appear in the plan. `%f`/`%F` take a local path (a `file://` URI is converted to a path; a non-local URI is skipped, with a note); `%u`/`%U` take a URI (a path is converted to a `file://` URI).
  - On the D-Bus path, `org.freedesktop.Application.Open(uris)` must be used instead of `Activate`; all documents in a single call, as `file://` URIs.
  - A window with documents must always be launched with the main `Exec=` or `Open`; the `new-window` rule of restore FR-302 applies only to windows without documents.
- **FR-503** Pre-check: a local file that counts as a document under FR-501 but does not exist at restore time must appear as a warning in the plan report; the window must open without that document, with its remaining documents (MUST). If no document is left, the window opens without documents.
- **FR-504** Plan report: in the plan report (`pprestore`, `--dry-run`) each window line must list the documents to open as a full path or URI (MUST); the display of the command given to the application must include the documents. The documents are carried in the new `documents` key of the plan record (`as`, "absent" `[]`); CLI interface 1.3 (`Version` = 3; `docs/protocol.md` §3.2, §4).
- **FR-505** Compatibility: the recording format must not change (MUST). Records with no argv or whose argv could not be read, terminal and Nautilus windows, and windows whose argv does not match Exec (e.g. Flatpak applications started with `flatpak run`) must open without documents as today; their results must not change.
## Acceptance criteria

- **AC-501** (FR-501) Given: `Exec=evince %U`; recorded argv `[evince, --page-label=3, doc.pdf, /tmp/b.pdf]`, cwd `/home/u`; both files exist. When: plan. Then: documents `[/home/u/doc.pdf, /tmp/b.pdf]`.
- **AC-501b** (FR-501) Given: `Exec=java -jar /opt/x.jar %f`, argv `[java, -jar, /opt/x.jar, a.txt]`. Then: the only document is `<cwd>/a.txt`; `/opt/x.jar` is not a document. Given: `Exec=x %F`, argv `[/usr/bin/python3, /usr/bin/x, a.txt]`. Then: document `<cwd>/a.txt`.
- **AC-501c** (FR-501) Given: argv `[app, ***, /run/user/1000/doc/ab/f.txt, 800x600, --, -file.txt]`; `<cwd>/-file.txt` exists, `<cwd>/800x600` does not. Then: a single document `<cwd>/-file.txt`.
- **AC-501d** (FR-501) Given: `Exec=flatpak run org.x.App %U`, argv `[/app/bin/x, /home/u/a.txt]`. Then: no documents; "argv does not match Exec" in the plan.
- **AC-502** (FR-502) Given: AC-501. When: restore. Then: a single launch, argv `[evince, file:///home/u/doc.pdf, file:///tmp/b.pdf]` (`%U` takes URIs; user decision 2026-12-15).
- **AC-502b** (FR-502) Given: `Exec=app %u`, document `/home/u/a b.txt`. Then: argument `file:///home/u/a%20b.txt`. Given: `Exec=app %f`, document `https://x/y`. Then: no argument is given, a note in the plan.
- **AC-502f** (FR-502) Given: `Exec=app %f`, documents `[/home/u/a.txt, /home/u/b.txt]`. Then: a single launch, argv `[app, /home/u/a.txt]`; a warning in the plan that `/home/u/b.txt` will not be passed.
- **AC-502c** (FR-502) Given: `Exec=app`, a window with documents. Then: argv `[app]`; "application takes no documents" in the plan.
- **AC-502d** (FR-502) Given: `DBusActivatable=true`, document `/home/u/a.txt`. Then: `Activate` is not called; `Open(["file:///home/u/a.txt"], {})` is called.
- **AC-502e** (FR-502, restore FR-302) Given: two windows of the same `.desktop`, a `new-window` action in the `.desktop`, each window with its own document. Then: both are launched with the main Exec and their own document; `new-window` is not used. A third window without documents opens with `new-window`.
- **AC-503** (FR-503) Given: documents `[/tmp/present.pdf, /tmp/missing.pdf]`, the second does not exist at restore time. Then: a warning for `/tmp/missing.pdf` in the report; the launch is with `/tmp/present.pdf` only. Given: none of the documents exist. Then: a launch without documents + a warning.
- **AC-504** (FR-504) Given: AC-501. When: `pprestore --dry-run`. Then: the window line shows both documents with their full paths, and the command display includes the documents too; nothing is started.
- **AC-505** (FR-505) Given: a record without argv, a terminal and a Nautilus window. When: plan and restore. Then: the plan and the launches are the same as before this spec; the existing restore tests pass unchanged; the recording schema has not changed.

## Open questions

- ~~`%f`/`%u` and several documents~~ → decision (2026-12-15): first document + a plan warning (FR-502, AC-502f).
- In a single-process D-Bus application the result of `Open` (a new window, or a tab in an existing window) depends on the application. Whether the file stays in the argv of Text Editor when it is started from a terminal as the first instance with `gnome-text-editor a.txt`: not verified on the VM (tasks T-501).
- Choice of application for the end-to-end test with a real application (Papers, Loupe, Text Editor … on Fedora 45): tasks T-501.
