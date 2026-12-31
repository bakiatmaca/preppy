# Restore – Requirements

> **Approved** (2026-12-14, user). Decisions: the confirmation, waiting, already open, scope, matching, plan file and monitor geometry decisions were made; placement was settled with Spike 06.
> Sources: `docs/design.md` (D · Resolution Layer 0, E · Plan + confirmation, Pre-check, Scope v1, K5, K6, Principle 5, Principle 6),
> `specs/record/requirements.md` (input: `recording.json`), `docs/protocol.md`.

## Goal

With `pprestore` (`preppy restore`) the user opens the applications in the recording (`~/.local/state/preppy/recording.json`; record FR-213) from scratch, even after a cold boot, in the opening order of the recording, and places their windows on the monitor, workspace, position, size and state in the recording. The daemon first produces a plan and a pre-check report; no application is started before the user confirms (Principle 6). The failure of one window does not stop the rest (Principle 5).

## In scope

- The `preppy restore` / `pprestore` command; with `--dry-run`, only the plan and pre-check report.
- Layer 0 resolution: AppID → `.desktop` (Flatpak export directories included), with the session environment (`XDG_CURRENT_DESKTOP`); `DBusActivatable=true` → `org.freedesktop.Application.Activate`; otherwise `Exec=`.
- Terminal: a new terminal with the cwd of the terminal context in the recording (record FR-217): `xdg-terminal-exec --dir=` if installed; otherwise the recorded terminal's own flag (ptyxis `--new-window -d`, gnome-terminal `--window --working-directory=`, kgx `--working-directory=`, konsole `--workdir`); if not in the table, `Exec=` with the cwd given as the process cwd (user decision 2026-12-14: no xdg-terminal-exec on the VM). If "match ambiguous", the home directory + a warning in the plan. Nautilus: the locations in the recording (record FR-218), one new window per recorded window (FR-302a); if the location is "absent", the default + a warning in the plan.
- Pre-check: monitor set, resolution/scale difference, no `.desktop`, no cwd; a single report, continue / cancel.
- Plan: a readable summary; deterministic execution after confirmation.
- Window placement: the extension method `PlaceWindow` (extension 1.1, `docs/protocol.md` §2.6; implemented in the extension repository).
- Daemon ↔ CLI: `RestorePlan`, `RestoreRun` (CLI 1.2, `docs/protocol.md` §3.2).
- Matching the opened window with the window in the recording (AppID + opening order) and the waiting time.

## Out of scope

- Layer 1 (LLM) and in-application state (open documents, tabs).
- Re-running the terminal foreground command (suggestion + explicit confirmation; a later version).
- Exact matching for one process / several windows (K5): a guess by order + a warning in the plan.
- State inside containers, SSH, tmux; processes without windows.
- Automatic restore at login: the user runs `pprestore` themselves; an offer at session start is `specs/autostart-profile` (changed 2026-12-31 with the user's approval).
- The evaluation set (design.md E).
- A separate plan file (design.md E "versioned plan file"): in v1 the plan is produced from `recording.json` every time and only shown; handled together with Layer 1.

## Requirements

- **FR-301** `preppy restore` must read the recording file of the chosen profile (profiles FR-604, FR-605; changed 2026-12-17 with the user's approval) (MUST; only `schema_version` 4 is supported: toolbox-apps FR-702, changed 2026-12-18 with the user's approval); if the file does not exist it must exit with `RecordingMissing` (17), if `schema_version` is not supported or the JSON is corrupt with `RecordingInvalid` (18), without starting any application (`docs/protocol.md` §5.2).
- **FR-302** For each window a launch method (D-Bus activation, `Exec=`, terminal, Nautilus) must be chosen with Layer 0 (MUST); a window that cannot be resolved must be marked "will be skipped" in the plan. If a window of the same `.desktop` was already started earlier in this restore and the `.desktop` defines a `new-window` action (`Actions=` and `[Desktop Action new-window]`), the following windows are started with this action: `org.freedesktop.Application.ActivateAction("new-window")` for a D-Bus activatable application, the action's `Exec=` for the others; "(new-window)" appears at the end of the command in the plan report. If there is no action, the same method as the first window is used (a single-process application may not open a second window; FR-311).
- **FR-302a** A Nautilus window with recorded locations must be opened in its own new window (MUST; added 2026-12-18 with the user's approval; Spike 07: `ShowFolders` adds tabs to an open window instead of opening one): `org.gtk.Application.Open([first location], "new-window", {})` on `org.gnome.Nautilus` `/org/gnome/Nautilus`; if the window had more tabs, then `org.freedesktop.FileManager1.ShowFolders(the other locations, "")` right after it, before the next window is started. The plan command is `Files: <first location>` with `(+N tabs)` when there are more. A Nautilus window without a location (absent or ambiguous) is started by the normal Layer 0 method and opens at the default folder; the plan has a warning "Files location unknown, opens at the default folder". The FR-311a network-location warning applies to every location.
- **FR-303** The pre-check must check the whole plan before any application is started (MUST): windows on a missing monitor go to the primary monitor, never to a monitor that does not exist; with a scale/resolution difference positions are proportional (with the record FR-219 monitor geometry; a `schema_version` 1 recording has no geometry → no scaling, a warning in the report); if the cwd does not exist, the home directory.
- **FR-304** The plan and pre-check report must be shown in the terminal at once and `Continue? [y/N]` must be asked (MUST); every answer other than `y` or `yes` (case-insensitive), including an empty answer and EOF, is a cancellation: no application is started, the CLI prints "Cancelled" and exits with `0`. `--yes` skips the question; `--dry-run` shows the report and exits without starting. The plan that is executed is the plan that was shown: a plan is valid for 10 minutes; if it has expired or the file of the profile changed in the meantime, nothing is started, with `PlanStale` (19) (`docs/protocol.md` §3.2). While a recording is open, no plan is made and nothing is started, with `RecordingActive` (13) (`specs/autostart-profile` FR-1113; changed 2026-12-31 with the user's approval: the windows a restore opens would otherwise be recorded as new).
- **FR-305** Applications must be started in the `stable_sequence` order of the recording (MUST); the next one must be started after the window of the previous one is matched (FR-311) or 20 seconds have passed. A window whose time ran out must be shown as "not opened" in the report.
- **FR-311** The opened window must be matched with the recorded one by AppID and order (MUST): the first new NORMAL window that did not exist before the launch and has the same AppID as the record belongs to that record. The pid is not used for matching (with D-Bus activation the pid of the launcher is not the application's). Exception: a window on the toolbox path is matched by `wm_class` and the container of its pid (toolbox-apps FR-707; changed 2026-12-18 with the user's approval).
- **FR-306** The opened window must be brought to the workspace, monitor, frame rect and state (maximize, fullscreen, minimized, above) in the recording with the extension's placement method (`PlaceWindow`, `docs/protocol.md` §2.6, extension 1.1) (MUST). Rules (Spike 06, GNOME 51):
  - Placement is done after the window is shown (`shown`); a position given at creation time is ignored by mutter.
  - `frame_rect` is a global logical coordinate covering the whole screen. The daemon sends the position relative to the monitor (the recorded `frame_rect` minus the origin of the recorded monitor; the FR-303 scaling is applied to this relative value); the extension adds the origin of the target monitor.
  - If workspaces are only on the primary monitor (`org.gnome.mutter workspaces-only-on-primary`), no workspace and no "on all workspaces" are sent for a window going to a non-primary monitor; for a window that was on a non-primary monitor in the recording and goes to the primary one, "on all workspaces" is sent as off (the recorded value comes from the monitor, not from the user).
  - Order: workspace → monitor → position and size → state flags. A position/size change is asynchronous (client acknowledgement); the daemon checks the result with `GetWindows` at least 1 s later and shows a window that did not take as "partially placed" in the report.
  - After all windows are placed, the windows are activated in ascending recorded `stacking_index` order for the stacking order; the window that had focus in the recording is activated last. Windows minimized in the recording are not activated.
- **FR-307** A launch, matching or placement error of one window must not stop the others (MUST); the result report must show a status per window: placed, partially placed, not placed, not opened, launch failed, skipped, already open (`docs/protocol.md` §3.2 `status`). With per-window errors the exit code is `0`.
- **FR-308** Extension/shell errors must be reported with the protocol.md §5.2 results (MUST); if the extension is missing, old (`Version < 1`, no `PlaceWindow`) or faulty, the applications must still be opened, and the report must show the result name as a warning and the windows as "not placed"; in that case the warning must also say that FR-310 could not be checked. A second restore at the same time must be rejected with `RestoreActive` (20).
- **FR-310** Records belonging to an AppID that has an open window before the restore starts must not be launched or placed (MUST); they must be shown as "already open, skipped" in the report. The open window must not be touched. Exception: the window of the calling terminal (profiles FR-609; changed 2026-12-17 with the user's approval). For a window recorded in a toolbox container the check is toolbox-apps FR-708 (`wm_class` + container instead of the AppID; changed 2026-12-18 with the user's approval). A window of the preppy GUI never counts as open (gui FR-813; changed 2026-12-18 with the user's approval).
- **FR-309** `pprestore <arguments>` must give the same output and exit code as `preppy restore <arguments>` (MUST).
- **FR-311a** The recording is not trusted (security audit V-02, V-05, F-04, V-01, V-03; added 2026-12-16 with the user's approval) (MUST):
  - a desktop id from the recording (`app_id`, or `sandboxed_app_id`/`gtk_application_id` + `.desktop`) that is not a valid desktop file id (no `/` or `\`, no control character, no part starting with `.`, ends in `.desktop`, at most 255 bytes) is skipped with a reason; a `.desktop` file is only read from inside an `applications/` directory;
  - the recording file is read only if it is a regular file of at most 4 MiB;
  - a recorded workspace index above 35 is not sent; the plan has a warning;
  - `RestoreRun` is accepted only from the connection that made the plan, and every method only from a caller of the daemon's uid that is not in a Flatpak sandbox (`docs/protocol.md` §3.3);
  - the CLI escapes control and bidi characters in every string from the daemon.
  - network documents, network locations of Files and a terminal directory outside the home directory are listed in the plan's warnings before the confirmation (security audit V-04);
  - a schema 3 recording has hashed monitor serials: the current monitors are compared with their hashed serials (record FR-207).

## Acceptance criteria

- **AC-301** (FR-301) Given: no `recording.json`. When: `pprestore`. Then: `RecordingMissing`, exit code 17; no process was started.
- **AC-302** (FR-302) Given: an AppID with no `.desktop` in the recording. When: `pprestore --dry-run`. Then: that window "will be skipped"; the others are listed with their methods.
- **AC-303** (FR-303) Given: `HDMI-1` from the recording is not connected. When: `pprestore --dry-run`. Then: that window is planned on the primary monitor; the report contains a warning.
- **AC-304** (FR-304) Given: a valid recording. When: `pprestore`, the user answers "n". Then: "Cancelled", exit code 0; no process was started.
- **AC-305** (FR-305) Given: the recording has Text Editor, then Files. When: `pprestore`, "y". Then: the `stable_sequence` order of the new windows is the same as in the recording.
- **AC-306** (FR-306) Given: a window on workspace 1 in the recording, not maximized, 800×600. When: restore. Then: the same workspace, frame rect and state in the `GetWindows` output.
- **AC-307** (FR-307) Given: the `Exec=` binary of the second application does not exist. When: restore. Then: the first and third were placed; the report says "launch failed" for the second; exit code 0.
- **AC-308** (FR-308) Given: the extension is disabled. When: `pprestore`, "y". Then: the applications were opened; the report says `ExtensionMissing` and "not placed".
- **AC-302a** (FR-302a) Given: no Nautilus window is open; the recording has three Nautilus windows with locations `[a]`, `[b, c]`, `[d]`. When: restore. Then: `OpenWindowsWithLocations` has three windows with `[a]`, `[b, c]`, `[d]`; each new window was placed for its own record.
- **AC-302b** (FR-302a) Given: two Nautilus windows in the recording, both "match ambiguous". When: `pprestore --dry-run`. Then: both are planned with the default method and each has the warning "Files location unknown, opens at the default folder".
- **AC-310** (FR-310) Given: Files is open; the recording has Files and Text Editor. When: `pprestore`, "y". Then: only Text Editor was started; the frame rect and workspace of the Files window did not change; the report says "already open, skipped".
- **AC-304c** (FR-304) Given: `pprestore` showed the plan. When: before the confirmation `recording.json` changed with a new `ppsave stop`, then "y". Then: `PlanStale` (19); no process was started.
- **AC-308b** (FR-308) Given: a restore is running. When: a second `pprestore`. Then: `RestoreActive` (20).
- **AC-304b** (FR-304) Given: a valid recording; stdin is closed (EOF). When: `pprestore`. Then: "Cancelled", exit code 0; no process was started.
- **AC-305b** (FR-305) Given: the first application in the recording does not open a window within 20 s. When: restore. Then: the report says "not opened"; the second application was started when the 20 s were up.
- **AC-306b** (FR-306) Given: two monitors; a window on monitor 2 in the recording, at (50, 60) relative to the monitor. When: restore. Then: the window is on monitor 2, `frame_rect` = the origin of monitor 2 + (50, 60).
- **AC-306c** (FR-306) Given: windows A (below) and B (focused, on top) in the recording. When: restore. Then: in `GetWindows` B's `stacking_index` is greater than A's and `has_focus` is on B.
- **AC-311** (FR-311) Given: two Text Editor windows in the recording; none before the restore. When: restore. Then: the first new window was placed for record 1, the second new window for record 2.
- **AC-309** (FR-309) Given: the cases of AC-301…AC-308. When: `pprestore` and `preppy restore`. Then: stdout, stderr and exit code are the same.

## Open questions

- ~~Do maximize and fullscreen work in a real session?~~ **Answer (2026-12-15, T-313):** yes. In the VM's real session (GNOME 51), with `ppsave` → restart → `pprestore`, maximize and also fullscreen came back; `GetWindows` is the same as the recording. A window tiled to half the screen (`maximize_flags` 2) comes back at the same position and size, untiled (the protocol has no equivalent).
- In a `layout-mode` 2 (physical) session, the unit of `frame_rect` and of the `DisplayConfig` logical monitor sizes is not verified; the FR-303 scaling depends on it.
