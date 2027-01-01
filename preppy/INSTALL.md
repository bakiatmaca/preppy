# Building and installing the preppy RPM

This guide builds the Fedora package from the three projects of this repository
(`preppy`, `preppy-shell-extension`, `preppy-gui`), installs it
on the test VM (Fedora 45, GNOME 51) and checks that the extension, the
daemon and the CLI work. For a source install without RPM, see `README.md`.

The package holds the daemon, the CLI, the GNOME Shell extension and the GUI (Preppy). Installing
it does **not** enable the extension, and it does not change any user setting
(specs/packaging FR-404).

> **After installing, log out and log back in, then enable the extension.**
> You do not need to reboot. GNOME Shell on Wayland finds a new or updated
> extension only at login: in the session in which the package was installed,
> `gnome-extensions enable` fails with "does not exist" (step 6).

## 1. Make the source archives (dev machine)

In the `preppy` directory of the repository:

```sh
# The version must match "Version:" in packaging/preppy.spec.
grep '^Version:' packaging/preppy.spec          # -> 0.7.0

# The tree should be clean: "make dist" packs the working tree,
# uncommitted changes included (it only prints a warning).
# This lists the changes of the whole repository, all projects included.
# New files must be staged (git add) to be packed: make dist packs tracked files only.
git status --short

make VERSION=0.7.0 dist                               # preppy-0.7.0.tar.gz, with vendor/
make -C ../preppy-shell-extension VERSION=0.7.0 dist  # preppy-shell-extension-0.7.0.tar.gz
make -C ../preppy-gui VERSION=0.7.0 dist              # preppy-gui-0.7.0.tar.gz
```

`make dist` runs `go mod vendor`, which needs network access or a Go module
cache that already holds the dependencies. The RPM build itself is offline.

## 2. Copy the archives and the spec to the VM (dev machine)

```sh
scp preppy-0.7.0.tar.gz \
    ../preppy-shell-extension/preppy-shell-extension-0.7.0.tar.gz \
    ../preppy-gui/preppy-gui-0.7.0.tar.gz \
    packaging/preppy.spec \
    <vm>:
```

`<vm>` is the ssh host of the test VM.

## 3. Build the RPM in a toolbox (VM)

Run the rest in a terminal on the VM. The build runs in a toolbox container,
so the build tools are not installed on the host. Toolbox shares your home
directory, so `~/rpmbuild` is the same inside and outside the container.

Create the container once. If `toolbox list` already shows `preppy-build`,
skip `toolbox create`.

```sh
toolbox list
toolbox create --assumeyes --distro fedora --release 45 preppy-build

# BuildRequires of the spec (gcc is needed: %gobuild links with
# -linkmode=external; desktop-file-utils checks the GUI's .desktop file),
# plus rpm-build and rpmlint.
toolbox run -c preppy-build sudo dnf install -y \
    rpm-build rpmlint golang go-rpm-macros systemd-rpm-macros make gcc desktop-file-utils
```

Put the sources in place and build:

```sh
mkdir -p ~/rpmbuild/SOURCES ~/rpmbuild/SPECS
mv ~/preppy-0.7.0.tar.gz ~/preppy-shell-extension-0.7.0.tar.gz ~/preppy-gui-0.7.0.tar.gz ~/rpmbuild/SOURCES/
mv ~/preppy.spec ~/rpmbuild/SPECS/

toolbox run -c preppy-build rpmbuild -ba ~/rpmbuild/SPECS/preppy.spec 2>&1 \
    | tee ~/rpmbuild/build.log; echo "rpmbuild exit: ${PIPESTATUS[0]}"
```

If your toolbox setup gives the container another `HOME` than the host's,
`rpmbuild` looks for the sources in the container's `~/rpmbuild` and stops
in `%prep` with "No such file or directory". Give it the host directory
(`$HOME` and `~` below are expanded on the host):

```sh
toolbox run -c preppy-build rpmbuild --define "_topdir $HOME/rpmbuild" \
    -ba ~/rpmbuild/SPECS/preppy.spec 2>&1 \
    | tee ~/rpmbuild/build.log; echo "rpmbuild exit: ${PIPESTATUS[0]}"
```

The exit status must be `0`. (`tee` always succeeds, so the pipeline's own
status says nothing about the build; `PIPESTATUS[0]` is the status of
`rpmbuild`.) The `%check` section runs the Go tests; every package must
report `ok`. It also runs `desktop-file-validate` on the GUI's `.desktop` file.

Output in `~/rpmbuild/RPMS/x86_64/`: `preppy-0.7.0-1.fc45.x86_64.rpm`, plus
`-debuginfo` and `-debugsource` packages, which you do not need to install.
The source package is in `~/rpmbuild/SRPMS/`.

## 4. Check the package (VM)

```sh
RPM=~/rpmbuild/RPMS/x86_64/preppy-0.7.0-1.fc45.x86_64.rpm

toolbox run -c preppy-build rpmlint ~/rpmbuild/SPECS/preppy.spec "$RPM"
rpm -qlvp "$RPM"
rpm -qp --requires "$RPM"
```

`rpmlint` must report **0 errors**. These warnings are expected:

| Warning | Reason |
|---|---|
| `no-manual-page-for-binary` (preppy, ppsave, pprestore, preppy-gui) | man pages are out of scope |
| `invalid-url Source0`, `Source1`, `Source2` | the archives are local `make dist` output, not downloads |

GTK 4 and libadwaita are not named in `Requires`: `gnome-shell >= 51` brings
them, and naming them is the rpmlint error `explicit-lib-dependency`.

`rpm -qlvp` must list these files with these permissions, plus only the
license, the README and `/usr/lib/.build-id/` links:

| Path | Mode |
|---|---|
| `/usr/bin/preppy` | 0755 |
| `/usr/bin/ppsave`, `/usr/bin/pprestore` | links to `preppy` |
| `/usr/libexec/preppyd` | 0755 |
| `/usr/share/dbus-1/services/io.github.bakiatmaca.Preppy.service` | 0644 |
| `/usr/lib/systemd/user/preppyd.service` | 0644 |
| `/usr/share/gnome-shell/extensions/preppy@bakiatmaca.github.io/` (`metadata.json`, `extension.js`, `callerCheck.js`, `placement.js`, `placeWindow.js`) | 0644 |
| `/usr/bin/preppy-gui` | 0755 |
| `/usr/share/preppy-gui/src/` (`main.js`, `mainWindow.js`, `stopWindow.js`, `addWindow.js`, `ui.js`, `daemonClient.js`, `extensionState.js`, `text.js`, `messages.js`, `order.js`, `reorder.js`, `autostart.js`) | 0644 |
| `/usr/share/applications/io.github.bakiatmaca.Preppy.Gui.desktop` | 0644 |
| `/usr/share/icons/hicolor/scalable/apps/io.github.bakiatmaca.Preppy.Gui.svg` | 0644 |
| `/usr/share/icons/hicolor/symbolic/apps/io.github.bakiatmaca.Preppy.Gui-symbolic.svg` | 0644 |

## 5. Install (VM)

### Remove a development setup first

If the VM was used for development, remove that setup first. Otherwise
GNOME Shell keeps loading the development copy of the extension, or keeps
accepting a daemon from outside `/usr`.

```sh
# A user copy of the extension shadows the packaged one (FR-408).
gnome-extensions disable preppy@bakiatmaca.github.io 2>/dev/null
rm -r ~/.local/share/gnome-shell/extensions/preppy@bakiatmaca.github.io

# The development allow-list variable.
rm -f ~/.config/environment.d/preppy.conf
systemctl --user unset-environment PREPPY_DEV_DAEMON

# Stop a development daemon, if one is running.
systemctl --user stop preppyd 2>/dev/null
```

The `unset-environment` step is needed because the systemd user manager reads
`environment.d` only when it starts. Logging out does not restart it while
another session (for example SSH) is open.

### Install the package

First install:

```sh
sudo dnf install ~/rpmbuild/RPMS/x86_64/preppy-0.7.0-1.fc45.x86_64.rpm
```

At the end of the transaction the package prints what is left to do (step 6):

```text
preppy: to finish the installation, as each user:
  log out and log back in (a reboot is not needed), then run
  gnome-extensions enable preppy@bakiatmaca.github.io
  or answer y when ppsave start asks.
GNOME Shell does not know the extension until the next login.
After an upgrade, log out and back in, and run: systemctl --user stop preppyd
```

If the same version and release are already installed (a rebuild of
`0.7.0-1`), `dnf install` does nothing and only says the package is already
installed. Reinstall it instead, or raise `Release:` in the spec before
building:

```sh
sudo dnf reinstall ~/rpmbuild/RPMS/x86_64/preppy-0.7.0-1.fc45.x86_64.rpm
```

On an upgrade or a reinstall, a daemon that is already running keeps using the
old binary until the session ends. Stop it, and the next `preppy` call starts
the new binary:

```sh
systemctl --user stop preppyd
```

The same holds for the GUI: a Preppy that is still running (an open window,
or recording mode waiting for Stop) keeps the old code, and opening Preppy
again only brings that instance back. Quit it first:

```sh
pkill -f preppy-gui/src/main.js
```

## 6. Log in again and enable the extension (VM, as your user)

First **log out and log back in**. A reboot is not needed. GNOME Shell scans
the extension directories only at login, so in the session in which the
package was installed it does not know the extension yet:
`gnome-extensions enable` then fails with
`Extension "preppy@bakiatmaca.github.io" does not exist`.

Then, in the new graphical session's terminal (not over SSH):

```sh
gnome-extensions enable preppy@bakiatmaca.github.io
```

The extension starts at once; you do not need to log out again.

Instead of the command, you can let the CLI do it: run `ppsave start` (or
`pprestore`) in a terminal of the new session. It asks
`The preppy GNOME extension is disabled. Enable it now? [y/N]`; on `y` it
enables the extension, waits until it is active and goes on. In the session
in which the package was installed, it says instead that GNOME Shell has not
loaded the extension yet: log out and back in first.
Without a terminal, or with `pprestore --yes`, it does not ask and prints the
`gnome-extensions enable` command.

After an upgrade or a reinstall the extension stays enabled; only log out and
back in: GNOME Shell keeps running the old extension code until the next
login.

You do not need to enable or start the daemon. It has no `[Install]` section,
so `systemctl --user is-enabled preppyd` prints `static`, which is expected.
The first `preppy`, `ppsave` or `pprestore` call starts it through D-Bus
activation, and it stops when the session ends.

## 7. Verify the installation (VM, after logging in again)

Run in a terminal of the new graphical session:

```sh
# Package and version: both must print the same version.
rpm -q --qf '%{VERSION}\n' preppy
preppy --version
rpm -V preppy && echo "files: OK"          # no output from rpm -V means no changes

# Extension: Path must be under /usr/share, State must be ACTIVE.
gnome-extensions info preppy@bakiatmaca.github.io
ls -d ~/.local/share/gnome-shell/extensions/preppy@bakiatmaca.github.io 2>/dev/null \
    && echo "WARNING: user copy shadows the package"
systemctl --user show-environment | grep PREPPY_DEV_DAEMON \
    && echo "WARNING: development variable still set"

# Daemon: started by D-Bus activation on the first call.
systemctl --user is-active preppyd         # "inactive" before the first call is normal
preppy; echo "preppy exit: $?"             # must be 0
systemctl --user is-active preppyd         # must be "active"
readlink /proc/$(systemctl --user show -p MainPID --value preppyd)/exe   # /usr/libexec/preppyd

# Daemon and extension together: ppsave start asks the extension for the
# window list. Without opening anything, ppsave stop then ends with
# "No new windows" (exit 15) and leaves an existing recording as it is.
ppsave start; echo "ppsave start exit: $?" # must be 0
ppsave stop;  echo "ppsave stop exit: $?"  # 15 is expected here

# No access rejections from the extension in this boot's GNOME Shell log.
journalctl --user -b -o cat /usr/bin/gnome-shell | grep -iE 'preppy.*(denied|reject)'
```

Bare `preppy` checks only the daemon (the version handshake). It does not
show whether the extension works; `ppsave start` does.

For a full test with window placement:

```sh
ppsave start        # then open an application and move or resize its window
ppsave stop         # "Recording written: ~/.local/state/preppy/recording.json (1 window(s))"
                    # close the application
pprestore --yes     # the application opens at the same place and size
```

`ppsave stop <name>` and `pprestore <name>` use a named profile instead of
`default`; see "Profiles" in [README.md](README.md).

### The GUI

Open **Preppy** from the Activities overview (or run `preppy-gui`). It checks
the daemon and the extension, then lists the profiles:

- **Save** closes the window and shows a "Recording" notification with a
  **Stop** button. Open and arrange your applications, press **Stop**, choose
  an existing profile or type a new name. A notification reports the result
  and the application quits.
- Select a profile to see its restore plan; **Restore** runs it. The window
  closes, a notification reports the result and the application quits.
- In the plan, the trash icon of a row removes that window from the profile,
  and **Add applications** records newly opened windows and adds them to the
  profile: press **Stop** in the notification, then **Add**.
- The trash icon of a profile in the list deletes the profile. Every removal
  asks first.

The GUI's own windows are never recorded.

### What the errors mean

| Output (exit code) | Cause | Fix |
|---|---|---|
| `GNOME extension is enabled but not running now (is the screen locked?)` (2) | GNOME Shell turns the extension off while the screen is locked | unlock the screen and run the command again |
| `GNOME extension is not installed or is disabled` (2) | not enabled | step 6: log out and back in, then `gnome-extensions enable …`, or answer `y` to the question of `ppsave start` |
| `Extension version is incompatible` (3) | the session still runs the old extension after an upgrade | log out and back in |
| `GNOME extension rejected preppyd's call: daemon path …` (4) | the daemon was not started from `/usr/libexec/preppyd` (for example an old development daemon) | `systemctl --user stop preppyd`, remove the development setup (step 5), run again |
| `preppyd is not running (…ServiceUnknown)` (9) | the session bus has not seen the new D-Bus service file | `busctl --user call org.freedesktop.DBus /org/freedesktop/DBus org.freedesktop.DBus ReloadConfig`, or log out and back in |
| `Daemon and CLI versions are incompatible` (7) | an old daemon is still running after an upgrade | `systemctl --user stop preppyd`, run again |
| `preppy: warning: the user copy of the extension … shadows …` | a copy under `~/.local/share/gnome-shell/extensions/` | remove the path from the warning, log out and back in |
| `Unit preppyd.service not found` | the user manager has not reloaded its units | `systemctl --user daemon-reload` |

## Uninstall

```sh
gnome-extensions disable preppy@bakiatmaca.github.io
systemctl --user stop preppyd
sudo dnf remove preppy
```

Recordings in `~/.local/state/preppy/` are not removed. Before
uninstalling, `ppsave forget` removes the default profile and `ppsave forget <name>`
a named one; afterwards, delete the directory. Log out and back in to unload the extension from the running GNOME Shell.
