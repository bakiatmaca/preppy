# Preppy

Session restore tool for GNOME. preppy records the applications you opened by
hand and reopens them after a cold boot in the same order, in the same place
and, where possible, in the same starting state.

This directory holds the daemon (`preppyd`, a systemd user service) and the
command-line client (`preppy`). The GNOME Shell extension and the graphical
application live next to it in the same repository, in
[preppy-shell-extension](../preppy-shell-extension) and
[preppy-gui](../preppy-gui).

Requires GNOME Shell 50 or 51 on Wayland.

## Install

### Fedora package

```sh
sudo dnf install ./preppy-0.7.0-1.fc45.x86_64.rpm
```

The package contains the daemon, the client, the extension and the graphical
application. To build it, run `make dist` in all three projects, put the three archives in
`~/rpmbuild/SOURCES/` and run `rpmbuild -ba packaging/preppy.spec`.
[INSTALL.md](INSTALL.md) gives every step: building in a toolbox, checking
the package, installing, enabling the extension and verifying the
installation.

### From source

Go is needed to build; the source archive made by `make dist` carries its
dependencies in `vendor/` and builds without network access.

```sh
make                      # in this repository
sudo make install
sudo make -C ../preppy-shell-extension install
sudo make -C ../preppy-gui install
```

`PREFIX` (default `/usr`), `BINDIR`, `LIBEXECDIR`, `DATADIR`, `USERUNITDIR`
and `DESTDIR` can be set on the `make install` line; `sudo make uninstall`
removes the files of this project again; run it in the other two projects as
well. Use the same `PREFIX` for all three projects. The graphical application
needs `gjs`, GTK 4 and libadwaita 1.5 or later at run time. The
extension only accepts calls from `/usr/bin/preppyd` or
`/usr/libexec/preppyd`, so with any other `LIBEXECDIR` the daemon cannot talk
to the extension.

Installed files:

| File | Purpose |
|---|---|
| `/usr/bin/preppy`, `ppsave`, `pprestore` | client (the last two are links) |
| `/usr/libexec/preppyd` | daemon |
| `/usr/share/dbus-1/services/io.github.bakiatmaca.Preppy.service` | D-Bus activation |
| `/usr/lib/systemd/user/preppyd.service` | systemd user unit |
| `/usr/share/gnome-shell/extensions/preppy@bakiatmaca.github.io/` | extension |
| `/usr/bin/preppy-gui` | launcher of the graphical application |
| `/usr/share/preppy-gui/` | graphical application |
| `/usr/share/applications/io.github.bakiatmaca.Preppy.Gui.desktop` | its entry in the applications overview |
| `/usr/share/icons/hicolor/scalable/apps/io.github.bakiatmaca.Preppy.Gui.svg` | application icon |
| `/usr/share/icons/hicolor/symbolic/apps/io.github.bakiatmaca.Preppy.Gui-symbolic.svg` | symbolic icon |

## Enable the extension

Installing does not enable the extension: GNOME enables extensions per user.
First log out and log back in: GNOME Shell on Wayland finds new extensions
only at login, so in the session in which you installed, the command below
fails with "does not exist". Then run once, as your user:

```sh
gnome-extensions enable preppy@bakiatmaca.github.io
```

The extension starts at once, without logging out again.

You can also skip the command: after logging back in, run `ppsave start` or
`pprestore` in a terminal. If the extension is
disabled, they ask `Enable it now? [y/N]`; on `y` the extension is enabled
at once, without logging out again. Nothing is enabled without a yes:
without a terminal, or with `pprestore --yes`, they only print the command.

The daemon does not need to be enabled or started. The first `preppy`,
`ppsave` or `pprestore` call starts it through D-Bus activation as the
`preppyd.service` user unit; it stops when you log out. Check it with:

```sh
preppy                            # checks the daemon (exit 0); not the extension
systemctl --user status preppyd
```

### An older copy of the extension in your home directory

If `~/.local/share/gnome-shell/extensions/preppy@bakiatmaca.github.io/`
exists (for example from a development install), GNOME Shell loads that copy
and ignores the one from the package, which may be out of date. `preppy`,
`ppsave start` and `pprestore` warn about it. Remove the copy, then log out
and back in:

```sh
rm -r ~/.local/share/gnome-shell/extensions/preppy@bakiatmaca.github.io
```

## Use

```sh
ppsave start      # start recording, then open your applications
ppsave stop       # write the recording
ppsave cancel     # or: discard the recording without writing it
pprestore         # after a reboot: show the plan, ask, reopen
pprestore --dry-run
```

Windows that were open before `ppsave start` are not recorded. On restore,
an application that already has a window is skipped; the terminal window in
which you run `pprestore` does not count, if it is the only window of that
terminal.

### Graphical application

Open **Preppy** from the applications overview, or run `preppy-gui`, to do
the same without a terminal. It uses the same profiles as the CLI.

- **Save** starts a recording and closes the window. Open and arrange your
  applications, press **Stop** in the "Recording" notification, then choose
  an existing profile or type a new name. "Discard recording" leaves without
  saving.
- Select a profile to see its restore plan; **Restore** runs it.
- To edit a profile, open its plan. The trash icon of a row removes that
  window; removing the last one deletes the profile. **Add applications**
  starts a recording: open the applications, press **Stop** in the
  notification, then **Add**. The windows already in the profile do not
  change.
- To change the launch order, drag a row of the plan by its handle, or select
  it and press **Alt+Up** or **Alt+Down**. The new order is saved at once. It
  changes only when each application starts, not which window has the focus or
  is on top.
- The trash icon next to a profile in the list deletes it.
- **At login:** turn on "Offer to restore a profile" and choose a profile.
  After each login a notification names the profile and the number of its
  windows, with **Load** and **Cancel**; nothing opens before you press
  **Load**. The notification goes away after 3 minutes. If the restore plan
  has a warning (for example a missing monitor) or a window that will be
  skipped, **Load** opens the plan instead, and **Restore** there starts it.
  Deleting the profile, in the application or with `ppsave forget`, turns this
  off.

A notification reports the result and the application quits. If the
extension is disabled, the application asks before enabling it.

### Profiles

Keep several recordings under names and choose one after each boot:

```sh
ppsave stop coding-work      # write the recording to the profile coding-work
preppy profiles              # list: name, date of the file, number of windows
pprestore coding-work        # restore that profile
pprestore                    # with several profiles: shows the list and asks
ppsave forget coding-work    # remove that profile
```

Names are lower-case letters and digits, separated by single dashes. Without
a name, `ppsave stop` writes the profile `default` and replaces it without
asking; an existing named profile is replaced only after a question (`--yes`
skips it). `pprestore --yes` asks nothing: with several profiles it restores
`default`. preppy closes no windows: close them yourself before you restore
another profile in the same session. While a recording is open, nothing is
restored (`pprestore` exits with 13): the windows it opened would be recorded.
`preppy profiles` marks the profile offered at login with `(autostart)`.

### Applications in toolbox containers

A window whose application runs inside a toolbox container is restored in
the same container. preppy starts it with your own shortcut for it: a
`.desktop` file in `~/.local/share/applications/` whose `Exec` runs the
program with `toolbox run` and names the container:

```ini
[Desktop Entry]
Name=Visual Studio Code (dev-vscode)
Type=Application
Exec=toolbox run --container dev-vscode -- code
```

Keep one shortcut per container and application. preppy picks the shortcut
whose container is the window's container and whose program has the name of
the program that ran; if the names differ (`google-chrome` starts
`chrome`), add `StartupWMClass=` with the window's class; if the container has
only one shortcut, that one is used. Without a shortcut, or when the
container was removed, the window is skipped and the plan says why. A stopped
container is started by `toolbox run`. The same application open in several
containers is restored to each container. Documents are not reopened on
this path.

A single-instance application (VS Code) opens a second window of the same
container only through a `new-window` action in the shortcut:

```ini
Actions=new-window;

[Desktop Action new-window]
Exec=toolbox run --container dev-vscode -- code --new-window
```

Only toolbox is supported; distrobox and plain podman containers are not.

### Stored data

The profile `default` is stored in `~/.local/state/preppy/recording.json`
(`$XDG_STATE_HOME/preppy/` when set), the others in `profiles/<name>.json` in
the same directory. Remove them with `ppsave forget [<name>]`. Recordings made
by preppy before version 4 of the file format cannot be restored: record them
again with `ppsave start` and `ppsave stop`.

The profile offered at login is the only setting: `~/.config/preppy/autostart.json`
(`$XDG_CONFIG_HOME` when set). While it is on, preppy also keeps
`~/.config/autostart/io.github.bakiatmaca.Preppy.Autostart.desktop`, which
starts `preppy-gui --autostart` at login. Turning it off removes both; preppy
changes no other file in `~/.config/autostart`.

The recording keeps what restore needs: application ids, window places, the
masked command lines and working directories of the recorded windows, and the
working directories of terminal shells; for a window in a toolbox container
also the container name and the window class. It does not keep window titles, the
commands running in terminals, or the process context of password managers
and private browser windows. Monitor serial numbers are stored as a keyed
hash. Secrets that look like passwords or tokens on a command line are
masked, but the masking is pattern based: check the file before you share it.

## Development

`PREPPY_DEV_DAEMON=<path>` in GNOME Shell's environment (for example in
`~/.config/environment.d/`) lets the extension accept a daemon built outside
`/usr`. It is meant for development only: remove it after installing the
package. Deleting the `environment.d` file takes effect only when the
systemd user manager starts again, which logging out does not do while
another session (for example SSH) keeps it running; also run
`systemctl --user unset-environment PREPPY_DEV_DAEMON`, then log out and
back in. `tools/install-test.sh` checks `make install` and `make dist` in
temporary directories.

## License

preppy is licensed under the GNU General Public License, version 2 or (at your
option) any later version (GPL-2.0-or-later). See [COPYING](COPYING).
