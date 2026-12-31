# preppy-gui: security and privacy audit

> The status of each finding is in `../preppy/SECURITY_FIXES.md`, section "Fourth round".

Date: 2026-12-18. Commit: `dc0ccaf` (release 0.4.0).

Scope:
- `src/*.js`, `bin/preppy-gui.in`, `data/*.desktop` and `Makefile`;
- the specification in `../preppy/specs/gui/requirements.md`;
- on the daemon side, only the boundary: `internal/service/{service,caller}.go`, `internal/daemon/restorer.go` (Plan/Run), `internal/record/profile.go` and `cmd/preppy/clean.go`.

Method:
- The code was only read: nothing was changed and nothing was run on the VM. The `make dist` file selection was checked as a dry run (`git ls-files` with the Makefile's regex; no files written).
- The unit tests (`tools/unit-test.sh`) were **not run**: they run on the VM, and there is no `gjs` on the development machine.
- Confidence labels: **CONFIRMED** means shown directly by the cited code. **PLAUSIBLE** means it follows from the code and from library or platform behaviour, but was not reproduced.

## Summary

The confirmation guarantee (V-01, design Principle 6) still holds with the GUI as a client:
- All calls go over a single session-bus connection, so `RestoreRun` comes from the connection that made the plan.
- The plan id is captured together with the plan that is shown, so what the user sees is what gets confirmed.
- A stale page, a back-navigation or a race between two profile clicks can only give `PlanStale`.
- Nothing is restored without a click on "Restore".

Most daemon strings go through `clean()` and are shown in widgets with markup turned off. The weaknesses are two places where text is still parsed as markup, the missing check of who owns the daemon's bus name, and the content of notifications.

| ID | Severity | Category | Title | Location |
|---|---|---|---|---|
| G-01 | Low | Vulnerability | Daemon error text becomes Pango markup in the profile-list error page (`Adw.StatusPage` description) | `src/mainWindow.js:25-27,122-124` |
| G-02 | Low | Vulnerability | Daemon error text in an `Adw.PreferencesGroup` description (Stop dialog) may be markup too | `src/stopWindow.js:84` |
| G-03 | Low | Vulnerability | A Flatpak app with a matching app id could own the daemon's (and the GUI's) bus name; the GUI does not check the owner | `src/daemonClient.js:11,52-60,81-101` |
| G-04 | Low | Privacy | Profile names, warnings and error details go into persistent desktop notifications, visible on the lock screen | `src/main.js:77-109,206-225`; `src/text.js:162-175` |
| G-05 | Low | Vulnerability | `clean()` does not escape U+2028/U+2029, U+061C or invisible characters; Pango breaks the line at U+2028/U+2029 | `src/text.js:10-15` (same set as `../preppy/cmd/preppy/clean.go:54-58`) |
| G-06 | Info | — | Exported GApplication actions: only `app.stop`, which only opens the Stop dialog; not exploitable | `src/main.js:38-65,168-186` |
| G-07 | Info | — | FR-806 asks for `method` in the plan; neither the GUI nor the CLI shows it | `src/text.js:132-152` |
| G-08 | Info | Privacy | The `make dist` exclude pattern is narrow (`SECURITY_AUDIT_[A-Z]+\.md`) | `Makefile:51` |

Counts: Critical 0, High 0, Medium 0, Low 5, Info 3.

---

## G-01: Error text as Pango markup in the profile-list error page (Low, CONFIRMED)

**Description.** When `ListProfiles` fails, `messageFor(e.result, e.detail)` becomes the `description` of an `Adw.StatusPage`, and libadwaita parses that property as markup. `clean()` escapes control and bidi characters but, as intended, not `<`, `>` and `&`. This breaks FR-814 ("no Pango markup").

**Scenario.**
- An error detail containing `&` or `<` is invalid markup. Such a detail can be a path, or the text of a GDBus error. GTK then shows an empty description and logs a warning, so the real error is hidden.
- An impostor that owns the daemon's name (a same-user process, or see G-03) returns an error body containing `<a href="…">`. The GUI would show a link that can be clicked, under its own name.

**Fix suggestion.**
- Pass `GLib.markup_escape_text(text, -1)` as the description.
- Or keep a fixed description and put the error into a plain `label()` as the `child` of the StatusPage.
- Add a `<b>`/`&` case to the AC-814 check.

## G-02: Error text in a PreferencesGroup description (Low, PLAUSIBLE)

**Description.** `this._existing.description = messageFor(e.result, e.detail)` (`stopWindow.js:84`). The title and description labels of `AdwPreferencesGroup` are believed to be built with `use-markup=True`. If so, the impact is the same as G-01.

**Fix suggestion.**
- Check this on the VM, for example with `new Adw.PreferencesGroup({description: '<b>x</b> & y'})`.
- In either case, escape the text, or show it in a plain `label()` inside the group, as `showError()` already does.

## G-03: Bus-name squatting by a Flatpak app (Low, PLAUSIBLE)

**Description.** The Flatpak bus proxy lets a sandboxed app own its own app id and every name under `<app-id>.*`. A Flatpak app with the id `io.github.bakiatmaca` or `io.github.bakiatmaca.Preppy` could therefore own:
- `io.github.bakiatmaca.Preppy` (the daemon's name), while preppyd is not running;
- `io.github.bakiatmaca.Preppy.Gui` (the GUI's application name).

The daemon's caller check (`.flatpak-info`) only protects calls *into* the daemon; it says nothing about who owns the name. The GUI and the CLI call the well-known name directly and never check the owner. By contrast, the daemon checks the owner of `org.gnome.Shell` (F-03), and the extension checks the owner of the daemon's name (F-01). The first audit looked at name squatting only for same-user processes, which are not a boundary; Flatpak apps are.

**Scenario.** A side-loaded or malicious Flatpak app uses such an id.
- With the daemon's name taken:
  - the GUI shows the impostor's profile list and plans, and its error text (with G-01, a clickable link);
  - the impostor learns the profile names the user types;
  - "Restore" does nothing real. The impostor cannot start host applications or call the extension, because F-01 checks the executable path.
- With the `.Gui` name taken: `preppy-gui` sends `Activate` to the impostor and exits, so the impostor's window appears in place of Preppy.

The impact is spoofing and denial of service. It cannot run code outside the sandbox.

**Fix suggestion.**
- At the handshake, resolve the owner with `GetNameOwner` and `GetConnectionUnixProcessID`.
- Refuse the owner if `/proc/<pid>/root/.flatpak-info` exists, or if `/proc/<pid>/exe` is not `/usr/libexec/preppyd` (allow `PREPPY_DEV_DAEMON` for development).
- Then call the verified unique name, as the daemon does for the shell (F-03).
- The CLI has the same gap and needs the same check.
- The `.Gui` name cannot be protected by GApplication: document it.

This would change behaviour described in protocol §3.3, so ask the user first.

## G-04: Session data in persistent notifications (Low; content CONFIRMED, GNOME 51 lock-screen behaviour PLAUSIBLE)

**Description.** The result notification is never withdrawn. It contains:
- the profile name;
- for restore: the counts and every run warning, which are prefixed `#N <app>: …` and can name applications and launch failures;
- for stop: the window count and the recording warnings, which can name folders;
- on error: the full detail, which can contain file paths.

Unless "Lock Screen Notifications" is off, GNOME shows banners on the lock screen. It also keeps them in the message tray and saves GTK notifications under `~/.local/share/gnome-shell/`.

**Scenario.** Someone looks at a locked laptop and sees "Profile job-interview restored", application names, or a document folder named in a warning.

**Fix suggestion.**
- Keep the counts, and replace the warning text with "N warning(s)"; the CLI shows the details.
- Leave path-bearing details out of error notifications.

FR-812 currently asks for the warnings, so this is a product decision and a spec change.

## G-05: Line separators and invisible characters are not escaped (Low; code CONFIRMED, Pango rendering PLAUSIBLE)

**Description.** The GUI's escape set is the same as the CLI's: C0/C1, DEL, LRM/RLM, LRE…RLO and LRI…PDI. It does not cover:
- U+2028 and U+2029. A terminal shows them as one glyph or nothing, but a Pango label breaks the line there, so this matters in the GUI only;
- U+061C ARABIC LETTER MARK, which is also a bidi mark;
- U+200B, U+2060, U+FEFF, U+00AD and U+180E (invisible).

**Scenario.** A document name or URI contains `\u2028document: /home/u/safe.txt`. The plan row then shows a fake extra line, so the plan looks different from what will run. The attacker has to get such a name into the user's session, and the impact is limited to how the plan looks.

**Fix suggestion.**
- Add U+2028, U+2029, U+061C, U+FEFF, U+200B, U+2060 and U+180E to `unsafeCodePoint` (GUI) and to `unsafeRune` (CLI), keeping the two in step.
- Do not add U+200D (ZWJ): it is needed for emoji.
- Add test cases to `tests/unit/text.test.js` and `cmd/preppy/clean_test.go`.

## G-06: Exported GApplication actions (Info, CONFIRMED)

**Description.** GApplication exports `org.gtk.Actions`, `org.gtk.Application` and `org.freedesktop.Application`.
- The only application action is `stop`. Outside RECORDING mode it does nothing; in RECORDING mode it only opens the Stop dialog.
- `Open` and `CommandLine` are not supported.
- No exported action starts `RestoreRun`, `RecordStart`, `RecordStopProfile` or `RecordCancel` without a click in a dialog.

Same-user unsandboxed processes can trigger `stop`, which is not a boundary. Flatpak apps cannot reach the name without `--talk-name` or `--socket=session-bus`.

**Fix suggestion.** None needed. Keep it as an invariant: never add an action that does work (for example `app.restore::<profile>`) or that carries a plan id. Put a comment next to `add_action`.

**Update 2026-12-31 (specs/autostart-profile):** a second action, `autostart-load`, can start a restore, but only with the 128-bit one-time token of the pending offer, once, while the offer is shown (at most 3 minutes); `autostart-cancel` only ends the offer. To be checked again at the next audit.

## G-07: `method` not shown in the plan (Info, CONFIRMED)

**Description.** FR-806 asks for the start method in the plan: D-Bus activation, exec, terminal or Nautilus. Neither the GUI nor the CLI (`cmd/preppy/restore.go:152-177`) shows it; `command` only partly implies it. This is a small loss of transparency, not a vulnerability.

**Fix suggestion.** Show `method`, or correct FR-806. This is a spec question for the user.

## G-08: Narrow `make dist` exclude (Info, CONFIRMED)

**Description.** The dry run lists only `Makefile`, `bin/`, `data/` and `src/`, which is correct. However, `SECURITY_AUDIT_[A-Z]+\.md` would not match a name with digits or underscores, and a `SECURITY_FIXES.md` in this directory would be packed (see P-12 in the daemon report).

**Fix suggestion.** Use `SECURITY_[A-Za-z0-9_]+\.md`.

---

## Checked, nothing found

- **Confirmation guarantee (V-01):**
  - One connection: `Gio.DBus.session` (`daemonClient.js:52`), so the plan owner check holds (`caller.go:123-127`).
  - The `planId` is captured in the same closure as the plan that is shown (`mainWindow.js:157-187`).
  - The daemon keeps one plan, uses each plan once, has a 10-minute TTL and checks the SHA-256 of the recording.
  - A double click on Restore is blocked: the mode is set before the first `await` (`main.js:96-98`).
  - "Restore" is not the default widget, so Enter does nothing.
- **Widgets:**
  - `Adw.ActionRow` has `use_markup: false` (`ui.js:8-10`), which covers the subtitle too.
  - Plain `Gtk.Label`s have `use_markup: false`.
  - `Adw.AlertDialog` heading and body are plain by default.
  - The page title uses a validated profile name.
  - Numbers are only interpolated.
- **Profile names:**
  - A new name is checked with `validProfile` before any call.
  - Existing names come from `ListProfiles`, which filters them with `ValidProfile`.
  - The daemon validates every name again.
- **Logging:** only `logError` for the notification flush and for `GetExtensionInfo` errors. No session data is printed.
- **Launcher `bin/preppy-gui.in`:**
  - It runs `exec gjs -m '<absolute path>/src/main.js' "$@"`, with no change of directory.
  - ESM imports resolve against the module's own URL.
  - `GJS_PATH` affects only the legacy `imports.*`, which is not used.
  - Installed files are root-owned: sources 0644, the launcher 0755.
- **`.desktop` file:** `Exec=preppy-gui` with no field codes, no `MimeType`, no `DBusActivatable` and no D-Bus service file.
- **Enabling the extension:** `EnableExtension` is called only after explicit consent (FR-803), and never while the screen is locked. The GUI never calls the extension's own interface; the daemon does that.
- **Single instance:** a second launch only forwards `Activate`, and does nothing while RESTORING or STOPPING.
