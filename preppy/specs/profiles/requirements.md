# Profiles – Requirements

> **Approved** (2026-12-17, user). "User decision" marks the points the user chose between alternatives.
> Sources: `specs/record/requirements.md` (FR-213, FR-216), `specs/restore/requirements.md` (FR-301, FR-304, FR-310), `docs/protocol.md` §3, §4, §5.2.

## Goal

The user keeps several recordings, each under a name (a *profile*), and chooses one when restoring. Main use (user decision 2026-12-17): after every boot the user opens a terminal, runs `pprestore` and picks the profile for that day. Without a name, everything works as with the single recording of today.

The word is "profile", not "workspace": in the plan output "workspace" is a GNOME workspace.

## In scope

- Saving to the default profile or to a named one; restoring a given or a chosen profile.
- Listing the profiles with their modification time; removing one.
- Restoring another profile in the same session after the windows have been closed.
- The terminal in which `pprestore` runs no longer prevents the recorded terminal windows from opening (FR-609).

## Out of scope

- Changing profiles while windows are open (user decision 2026-12-17): the open windows are the user's responsibility. Open applications are skipped (restore FR-310); preppy closes nothing.
- Adding windows to an existing profile on the command line; the GUI can do it (`specs/profile-edit`; changed 2026-12-21 with the user's approval).
- Renaming, copying or merging profiles; a description or other metadata.
- Restoring a profile at login: an offer at session start is `specs/autostart-profile` (changed 2026-12-31 with the user's approval).
- Finding the calling terminal through SSH, tmux or a container (FR-609).

## Requirements

- **FR-601** Names: a profile name must match `[a-z0-9]+(-[a-z0-9]+)*` (kebab-case; user decision 2026-12-17) and have at most 64 characters (MUST). Any other name must be refused with `ProfileInvalid` (21) and nothing must be read, written or started; if a valid name can be derived from it, the message must suggest it (`Coding Work` → `coding-work`). The name becomes a file name, so both the CLI and the daemon must check it. `default` is the name of the default profile. Exception (user decision 2026-12-17): on the command line a word that starts with `-` is read as an option; an unknown one is a usage error, and nothing is read, written or started either.
- **FR-602** Files: the default profile must stay `recording.json` (record FR-213), so an existing recording is the default profile without a migration (MUST). Every other profile must be `profiles/<name>.json` in the same state directory. The rules of record FR-213, FR-213a and FR-213b (format, atomic writing, errors) apply to every profile; the directory has mode 0700, the files 0600. The recording format does not change.
- **FR-603** Saving: `preppy save stop [<name>] [--yes]` must write the recording to the given profile (MUST).
  - Without a name it must write `default` and must not ask (user decision 2026-12-17). `default` given as the name is the same.
  - If another named profile already exists, the CLI must ask `Overwrite? [y/N]` before it calls the daemon (user decision 2026-12-17). Every answer other than `y` or `yes` (case-insensitive), including EOF, must write nothing, print "Cancelled", exit with `0` and leave the recording open, so that the user can run `ppsave stop` with another name. `--yes` skips the question.
  - Saving a named profile must not change any other profile. The recording at the old place (record FR-213) must be removed only when `default` is written.
- **FR-604** Restoring: `preppy restore [<name>] [--dry-run] [--yes]` must restore the given profile (MUST). If it does not exist: `RecordingMissing` (17), with the name in the message. The output must say which profile is used before the plan is shown.
- **FR-605** Choosing: `preppy restore` without a name must work as follows (MUST):
  - No profile: `RecordingMissing` (17), as today.
  - One profile: it is used, whatever its name, without a question.
  - Several profiles: the list of FR-606 is shown with numbers and the user chooses one (user decision 2026-12-17). The answer is a number or a name; an empty answer is `default` if it exists, otherwise a cancellation; EOF is a cancellation ("Cancelled", exit `0`). After an invalid answer the question is asked again. Then FR-304 applies: the plan and `Continue? [y/N]`.
  - Several profiles and `--yes`: no question; `default` is used (user decision 2026-12-17). If there is no `default`: `RecordingMissing` (17), and the message lists the names.
  - `--dry-run` without `--yes` chooses in the same way.
- **FR-606** Listing: `preppy profiles` must list the profiles without the daemon (MUST): name, modification time of the file in local time (`YYYY-MM-DD HH:MM`; user decision 2026-12-17) and number of windows. `default` is first, the others follow with the newest first. A file that cannot be read as a recording is listed as "unreadable" and does not stop the list. Files whose name is not a valid profile name, and anything that is not a regular file, are not listed. A recording at the old place counts as `default` if there is no `recording.json`. Without profiles: "No profiles.", exit code `0`.
- **FR-607** Removing: `preppy save forget [<name>]` must remove only the given profile; without a name it removes `default`, as today (MUST). It prints the removed path, or "No recording to remove.", exit code `0`.
- **FR-608** Daemon interface: the existing methods of `io.github.bakiatmaca.Preppy1` must keep their signatures and mean the default profile (MUST; `docs/protocol.md` §4). The profile name is passed with new methods, in CLI interface 1.4 (`Version` = 4). With an older daemon the CLI must exit with `7` and must not fall back to the default profile. `PlanStale` (restore FR-304) applies to the file of the planned profile.
- **FR-609** Calling terminal (changes restore FR-310; user decision 2026-12-17): if a parent process of the caller of the plan owns exactly one open NORMAL window, that window must not count as already open (MUST). It must not be moved, changed or closed, and must not be matched with a recorded window.
  - If that process has several NORMAL windows, or no parent process has a window, restore FR-310 applies unchanged.
  - Recorded windows of that application must open as new windows, as if one of its windows had already been started in this restore (restore FR-302, `new-window`).
  - To find the window, the daemon reads only the parent chain (pid, parent pid) of the caller from `/proc`; nothing of it is written or shown.

## Acceptance criteria

- **AC-601** (FR-601) Given: an open recording. When: `ppsave stop` with each of `Coding Work`, `../x`, `a--b`, `-a`, `a-`, `iş`, an empty name and a name of 65 characters. Then: each is refused (`-a` with a usage error, the others with `ProfileInvalid`), no file is written and the recording is still open; for `Coding Work` the message suggests `coding-work`. When: the same names are sent to the daemon directly. Then: `ProfileInvalid`.
- **AC-602** (FR-602) Given: a `recording.json` written by the previous version. When: `preppy profiles` and `pprestore default --dry-run`. Then: it is listed as `default` and its plan is shown; the file is unchanged.
- **AC-603** (FR-603) Given: profiles `default` and `writing`, an open recording. When: `ppsave stop coding-work`. Then: `profiles/coding-work.json` is written with mode 0600; the other two files are byte for byte unchanged.
- **AC-603b** (FR-603) Given: `coding-work` exists, an open recording. When: `ppsave stop coding-work`, answer "n" (and again with EOF). Then: "Cancelled", exit code 0, the file is unchanged; a following `ppsave stop other-name` writes the recording. When: the answer is "y", or `--yes` is given. Then: the file is replaced.
- **AC-603c** (FR-603) Given: several profiles, `default` among them, an open recording. When: `ppsave stop`. Then: `default` is replaced without a question.
- **AC-603d** (FR-603) Given: a recording only at the old place (`~/.config/preppy/`). When: `ppsave stop coding-work`. Then: the old file is still there and is listed as `default`.
- **AC-604** (FR-604) Given: `coding-work` exists, `writing` does not. When: `pprestore coding-work`. Then: the output names the profile and shows its plan. When: `pprestore writing`. Then: exit code 17, the message contains `writing`, nothing is started.
- **AC-605** (FR-605) Given: `default` and `coding-work`. When: `pprestore`, answers "2" and "y". Then: `coding-work` is restored. With an empty answer: the plan of `default`. With "9": the question again. With EOF: "Cancelled", exit code 0.
- **AC-605b** (FR-605) Given: only `coding-work`. When: `pprestore`. Then: no list; the output names `coding-work` and shows its plan.
- **AC-605c** (FR-605) Given: `default` and `coding-work`. When: `pprestore --yes`. Then: `default` is restored without a question. Given: only `coding-work` and `writing`. Then: exit code 17, both names in the message, nothing is started.
- **AC-606** (FR-606) Given: `default`, an older `writing`, a newer `coding-work`, a corrupt `broken.json`, and `Not Valid.json` in `profiles/`; preppyd is not running. When: `preppy profiles`. Then: `default` is first, the others are ordered newest first; `broken` is "unreadable"; `Not Valid` is not listed; exit code 0; preppyd was not started.
- **AC-607** (FR-607) Given: `default` and `coding-work`. When: `ppsave forget coding-work`. Then: only that file is removed. When: `ppsave forget`. Then: `default` is removed.
- **AC-608** (FR-608) Given: a 1.3 daemon is running. When: `pprestore coding-work`. Then: exit code 7; nothing is started.
- **AC-608b** (FR-608) Given: the plan of `coding-work` is shown. When: `coding-work` is saved again before the confirmation, then "y". Then: `PlanStale` (19). When: another profile is saved instead. Then: the restore runs.
- **AC-609** (FR-609) Given: a profile with two Ptyxis windows; one Ptyxis window is open and `pprestore` runs in it. When: "y". Then: two new Ptyxis windows are opened and placed; the place, size and workspace of the calling window are unchanged.
- **AC-609b** (FR-609) Given: as AC-609, but two Ptyxis windows are open. Then: both records are "already open, skipped".
- **AC-609c** (FR-609) Given: one Ptyxis window is open; `pprestore` runs over SSH. Then: the records of Ptyxis are "already open, skipped".
- **AC-609d** (FR-609) Given: as AC-609; Files is open too and is in the profile. Then: the record of Files is "already open, skipped".

## Changes to other specs

Applied on 2026-12-17 with the approval of this spec: record "Out of scope", FR-213, FR-216; restore FR-301, FR-304, FR-310.

## Open questions

- ~~A terminal with one window and several tabs~~ → decision (2026-12-17): FR-609 applies; only windows are counted.
- `ptyxis --new-window` hands over to the running Ptyxis and exits at once. Moving it to its own systemd scope may then fail and print a needless warning. Tried on the VM (2026-12-17, T-609): both scopes were started, so it did not fail there; that it never does is not shown.
- Whether the parent chain from the shell to the window's process is complete in terminals other than Ptyxis (seen there on 2026-12-17: `bash` → `ptyxis-agent` → `ptyxis`). Not verified.
