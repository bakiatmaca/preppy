# Packaging – Requirements

## Goal

The user installs preppy into the system paths with a single Fedora package (or with the distribution-independent `make install`). After enabling the extension once and logging out and back in, `ppsave` and `pprestore` work without any development setup. The daemon starts by itself through D-Bus activation on the first CLI call. This spec closes the packaging work that the record spec deferred and the end-to-end test with the real `/usr` paths (AC-102b) that protocol K-T2 deferred.

## In scope

- Distribution-independent installation: `make install`; `DESTDIR`, `PREFIX`, `LIBEXECDIR` can be set. In both repositories (P: preppy, E: preppy-shell-extension).
- Installation layout: `preppyd` → `/usr/libexec/preppyd`; `preppy` → `/usr/bin/preppy`; `ppsave` and `pprestore` → symbolic links to `preppy`; the extension → `/usr/share/gnome-shell/extensions/preppy@bakiatmaca.github.io/`.
- D-Bus activation: the D-Bus service file and the systemd user unit (`preppyd.service`).
- Version: embedded at build time; `preppy --version` prints the package version.
- Offline build: the source archive carries its dependencies (`vendor/`; the only dependency is godbus).
- Fedora RPM `.spec`: daemon, CLI and extension in a single package.
- Documentation: installation, enabling the extension and logging out and back in, in the README.
- End-to-end verification: a real installation and AC-102b, with the package the user installed on the VM.

## Out of scope

- Publishing: a COPR repository, an official Fedora package, uploading to extensions.gnome.org. The `.spec` is written to be suitable for this, but publishing is not in this spec.
- Packages for distributions other than Fedora (deb, Arch, Flatpak). They can use `make install`, but it is not tested.
- Enabling the extension automatically at installation; turning it on by default system-wide (a gsettings override or a `%post` script). Enabling it from the CLI without the user's yes; writing gsettings directly for an extension GNOME Shell has not loaded yet (FR-409).
- Automatic restore at login (also out of scope in the restore spec).
- The daemon shutting itself down when idle (idle exit). Once activated, the daemon runs for the whole session.
- Restarting the running daemon on update. The old daemon runs until the session ends or it is stopped by hand; the extension is anyway only updated in a new session.
- Man pages and shell completion.

## Requirements

- **FR-401** Installation layout: `make install` (P and E) with the default `PREFIX=/usr` must install (MUST): `/usr/libexec/preppyd` (0755); `/usr/bin/preppy` (0755); `/usr/bin/ppsave` and `/usr/bin/pprestore` (relative symbolic links to `preppy`); the extension's runtime files under `/usr/share/gnome-shell/extensions/preppy@bakiatmaca.github.io/` (`metadata.json`, `extension.js`, `callerCheck.js`, `placement.js`, `placeWindow.js`; tests and tools excluded). `DESTDIR`, `PREFIX`, `BINDIR`, `LIBEXECDIR`, `DATADIR` must be changeable; the installation must not write files outside these into the tree.
- **FR-402** D-Bus activation: the installation must put `$(DATADIR)/dbus-1/services/io.github.bakiatmaca.Preppy.service` (`Name=io.github.bakiatmaca.Preppy`, `Exec=<LIBEXECDIR>/preppyd`, `SystemdService=preppyd.service`) and the systemd user unit `$(PREFIX)/lib/systemd/user/preppyd.service` (`Type=dbus`, `BusName=io.github.bakiatmaca.Preppy`, `ExecStart=<LIBEXECDIR>/preppyd`) in place (MUST). When the daemon is not running, any `preppy` command must start it and get an answer in the same call. The path in the files must be the same as the `LIBEXECDIR` of the installation.
- **FR-403** Version: `make` must embed the version into the binaries with the `VERSION` variable (MUST); if not given, `git describe`, and if that is not available either, `0.0.0-dev`. `preppy --version` must print this value. In the RPM this value must be the same as the package version.
- **FR-404** Enabling the extension: the package and `make install` must not enable the extension and must not touch the user's GNOME settings (MUST). The CLI may enable it only after the user explicitly agrees (FR-409). The README must give the command `gnome-extensions enable preppy@bakiatmaca.github.io` and say that you need to log out and back in. While the extension is disabled and the user does not enable it, the CLI behaves as in protocol FR-109a (`ExtensionMissing`).
- **FR-405** Offline build: `make dist` (P) must produce `preppy-<VERSION>.tar.gz` (MUST): with `vendor/` inside (`go mod vendor`), without `tools/`, `logs/` and `specs/`. From the archive, `make && make install` must work without network access (`-mod=vendor`). `make dist` (E) must produce `preppy-shell-extension-<VERSION>.tar.gz`. No new external dependency must be added.
- **FR-406** RPM: `packaging/preppy.spec` must build and install from the two archives of FR-405 with `make` (MUST); the Go build is done with the Fedora macro (build-id, PIE, debuginfo): `GOBUILD` can be changed in the Makefile (the default is a `go build` that embeds the version with `-ldflags`); the `.spec` writes a `./gobuild` wrapper that runs `%gobuild "$@"` and builds with `make GOBUILD=./gobuild` (`%gobuild` is multi-line and contains its own quotes, so it cannot be given as a quoted make value); the version is given with the `LDFLAGS` environment variable that `%gobuild` reads; it must list the files of FR-401 and FR-402 under `%files` in a single package (named `preppy`; `preppy-session` if there is a conflict in Fedora; the extension is not a separate subpackage: its version must come together with the daemon); license `GPL-2.0-or-later`, `%license COPYING`; `BuildRequires: golang, go-rpm-macros, gcc, systemd-rpm-macros, make` (`go-rpm-macros`: `%gobuild`; `gcc`: the `-linkmode=external` of `%gobuild`); `Requires: gnome-shell >= 51`. `rpmlint` must give no errors; warnings are noted with a reason.
- **FR-407** End to end with the real paths (protocol AC-102b): with the package installed and the extension enabled, the daemon running as `/usr/libexec/preppyd` must pass the extension's permission check; it must be able to use `GetWindows` and `PlaceWindow` without `PREPPY_DEV_DAEMON` (MUST).
- **FR-408** A shadowing user copy: if the extension has a copy both in the user directory (`gnome-shell/extensions/<uuid>/metadata.json` under `$XDG_DATA_HOME`, or `~/.local/share` if not set) and in a system directory (`$XDG_DATA_DIRS`, or `/usr/local/share:/usr/share` if not set), the output of `preppy`, `ppsave start` and `pprestore` must contain a warning saying that the user copy shadows the system copy and giving the path that must be removed (MUST); the result and exit code of the command do not change. The CLI does the check on the file system; the protocol does not change (K-P1: GNOME Shell 51 scans the user directory first and does not load a second copy of the same UUID, i.e. if there are two copies, the one loaded is the user copy). The README must describe this situation and its fix.
- **FR-409** Enabling the extension from the CLI: before `ppsave start` and `pprestore` (also `--dry-run`) talk to the daemon, the CLI reads the extension state with `org.gnome.Shell.Extensions.GetExtensionInfo` (destination `org.gnome.Shell`) (MUST):
  - `state` INACTIVE (2) or INITIALIZED (6), `enabled` is not `true`, stdin and stdout are terminals and `--yes` is not given → it asks `The preppy GNOME extension is disabled. Enable it now? [y/N]`. On `y`/`yes` (any case) it calls `EnableExtension(uuid)` and waits up to 5 s for `state` ACTIVE (1). If it becomes active, it prints `Extension enabled.` and runs the command; otherwise it prints the state it saw, and the command runs as before.
  - `state` INACTIVE or INITIALIZED while `enabled` is `true` (GNOME Shell disables an extension without `unlock-dialog` in `session-modes` while the screen is locked, and enables it again on unlock) → no question and no output of its own; the daemon reports it (`ExtensionMissing`, "enabled but not running now (is the screen locked?)", `docs/protocol.md` §5.3).
  - INACTIVE or INITIALIZED with `enabled` not `true`, but without a terminal, with `--yes`, or when the answer is not yes → it prints the command `gnome-extensions enable preppy@bakiatmaca.github.io` and runs the command as before; it does not enable anything.
  - No `state` (GNOME Shell does not know the extension) while a system copy exists on disk → it prints that the extension is installed but GNOME Shell has not loaded it yet, and that the user must log out and back in.
  - Any other state, or GNOME Shell cannot be reached → no output; the daemon reports the problem as today.

  The result and exit code of the command do not change. FR-409 changes no user setting without a yes answer. The calls are GNOME Shell's own API, not the daemon–extension contract: `docs/protocol.md` does not change.

## Acceptance criteria

- **AC-401** (FR-401) Given: a clean `DESTDIR`. When: `make install DESTDIR=$D` in both repositories. Then: under `$D` the files of FR-401 exist with the expected permissions, and only those (except the two service files of FR-402); `ppsave` and `pprestore` point to `preppy` as relative links; the extension directory has no `tests/` or `tools/`.
- **AC-401b** (FR-401) Given: `PREFIX=/opt/p LIBEXECDIR=/opt/p/lx`. When: `make install DESTDIR=$D`. Then: the files are at these paths; the service files point to `/opt/p/lx/preppyd`.
- **AC-402** (FR-402) Given: the package is installed, the daemon is not running (`systemctl --user is-active preppyd` → inactive). When: `preppy`. Then: exit 0, the version handshake succeeds; `preppyd.service` is active; the main process is `/usr/libexec/preppyd`.
- **AC-402b** (FR-402) Given: the installation tree. When: the two service files are read. Then: `Exec=` and `ExecStart=` point to the same path, and that path is the installed `preppyd`; `systemd-analyze verify --user` (if available) gives no errors.
- **AC-403** (FR-403) Given: `make VERSION=0.1.0`. When: `preppy --version`. Then: it prints `0.1.0`. In an RPM installation this value is the same as `rpm -q --qf '%{VERSION}' preppy`.
- **AC-404** (FR-404) Given: the package was just installed, the user has not enabled the extension. When: `ppsave start`. Then: the `ExtensionMissing` message and the exit code from protocol §5.2; `org.gnome.shell enabled-extensions` is the same as before the installation.
- **AC-405** (FR-405) Given: the `make dist` archive, network off (`GOFLAGS=-mod=vendor GOPROXY=off`). When: unpack the archive and `make && make install DESTDIR=$D`. Then: success; the archive has `vendor/`, and no `tools/`, `logs/` or `specs/`.
- **AC-406** (FR-406) Given: the two archives. When: the user runs `rpmbuild -ba packaging/preppy.spec` and `rpmlint`. Then: the RPM is produced; the `rpm -qlp` list is the same as the paths in AC-401 and AC-402; `rpmlint` has no errors.
- **AC-407** (FR-407) Given: the package is installed on the VM, the development setup is removed (no `environment.d` and no user copy), the extension is enabled, the session was reopened. When: `ppsave start`, open an application, `ppsave stop`; then `pprestore --yes`. Then: the recording was written, the window was placed; no AccessDenied in the extension log; the daemon's `/proc/<pid>/exe` is `/usr/libexec/preppyd`.
- **AC-408** (FR-408) Given: the package is installed; there is also a copy under `~/.local/share/gnome-shell/extensions/preppy@bakiatmaca.github.io`. When: `ppsave start`. Then: the output has the warning and the path of the user copy; the result and exit code of the command do not change.
- **AC-409a** (FR-409) Given: the extension is disabled (INACTIVE), a terminal. When: `ppsave start`, answer `y`. Then: the extension is ACTIVE and the recording has started (exit 0), without logging out and back in.
- **AC-409b** (FR-409) Given: the extension is disabled. When: `ppsave start` answered `N`, or with stdin not a terminal, or `pprestore --yes`. Then: `org.gnome.shell enabled-extensions` is unchanged; the output contains `gnome-extensions enable preppy@bakiatmaca.github.io`; the exit code is the same as without FR-409 (`ExtensionMissing` 2 for `ppsave start`).
- **AC-409c** (FR-409) Given: the package was just installed in the running session (GNOME Shell has not scanned the extension). When: `ppsave start`. Then: the "log out and log back in" message; no question is asked.
- **AC-409d** (FR-409) Given: the extension is ACTIVE. When: `ppsave start`, `pprestore`. Then: no question and no extra output.
- **AC-409e** (FR-409) Given: the extension is enabled, the screen is locked (`state` INACTIVE, `enabled` true). When: `ppsave start` on a terminal. Then: no question, `EnableExtension` is not called; the output has the daemon's "enabled but not running now (is the screen locked?)" message once; exit 2 (`ExtensionMissing`).

## Open questions

- ~~First version number~~ **Decision:** `0.1.0`; both repositories use the same version.
- Package name `preppy`: is there a conflict in Fedora with a package of the same name or with `/usr/bin/preppy`? **Decision:** if there is, the name becomes `preppy-session`. The check is in the tasks (`dnf repoquery` on the VM, read-only).
- ~~Is the extension a separate subpackage?~~ **Decision:** a single package (the extension and daemon versions must match each other; an installation without the extension makes no sense).
- ~~Go version~~ **Decision (user):** Fedora 45's `golang` package satisfies the `go 1.26.11` in `go.mod`.
- ~~Go build in the RPM~~ **Decision:** with `%gobuild`, through the `make GOBUILD=./gobuild` wrapper (FR-406; the first decision was `make GOBUILD='%{gobuild}'`, which was seen not to work in the first rpmbuild; the user approved on 2026-12-15).
- ~~User copy shadowing~~ **Decision:** the user is warned in the CLI and it is written in the README (FR-408).
- ~~Enabling the extension without a command~~ **Decision (user, 2026-12-16):** the CLI offers it with consent (FR-409); `pprestore --yes` does not answer this question; FR-409 is in this spec. Only a disabled extension (`enabled` not true) is offered; an enabled one that is not running (locked screen) gets a message (user, 2026-12-16, after T-415 round 1). The message moved from the CLI to the daemon (protocol §5.3 change, user 2026-12-16), so it appears once. The `%post` of the package prints a notice only (no setting is changed).
