# SPDX-License-Identifier: GPL-2.0-or-later
#
# preppy: GNOME session restore (daemon, CLI, GNOME Shell extension and GUI).
# specs/packaging FR-406. Sources: "make dist" in the three projects
# (preppy/, preppy-shell-extension/ and preppy-gui/ of the same repository).

Name:           preppy
Version:        0.7.0
Release:        1%{?dist}
Summary:        Record and restore the applications of a GNOME session

License:        GPL-2.0-or-later
URL:            https://github.com/bakiatmaca/preppy
Source0:        preppy-%{version}.tar.gz
Source1:        preppy-shell-extension-%{version}.tar.gz
Source2:        preppy-gui-%{version}.tar.gz

ExclusiveArch:  %{golang_arches}

BuildRequires:  golang
# %%gobuild links with -linkmode=external
BuildRequires:  gcc
BuildRequires:  go-rpm-macros
BuildRequires:  systemd-rpm-macros
BuildRequires:  make
# %%check: the GUI's .desktop file (specs/gui FR-815)
BuildRequires:  desktop-file-utils

# GNOME 50 (Fedora 44) and GNOME 51 (Fedora 45): specs/gnome50-support FR-1304.
Requires:       gnome-shell >= 50
# The GUI (preppy-gui) is a GJS application on GTK 4 and libadwaita >= 1.5
# (Adw.AlertDialog). gnome-shell >= 50 already requires gjs, gtk4 and
# libadwaita >= 1.5.0 (Fedora 44 and 45); naming the libraries here is an
# rpmlint error (explicit-lib-dependency), also as typelib paths, and Fedora 45
# has no typelib() provides.
Requires:       gjs
Requires:       hicolor-icon-theme

%description
preppy records the applications you open by hand and reopens them after a
cold boot in the same order, on the same monitor and workspace, at the same
position and size. It consists of a daemon (preppyd, started on demand by
D-Bus activation), a command-line client (preppy, ppsave, pprestore), a
GNOME Shell extension that reads and places windows, and a GNOME application
(Preppy) to save and restore layouts without a terminal.

The extension is installed but not enabled. Once per user, log out and
back in, then run:
  gnome-extensions enable preppy@bakiatmaca.github.io

%prep
%setup -q -a 1 -a 2

%build
# %%gobuild expands to several lines with comments and its own quotes, so it
# cannot be passed to make as a quoted value: a wrapper script runs it, with
# make's arguments appended (they go before its closing ";").
# %%gobuild brings its own -ldflags and includes $LDFLAGS: the version goes in
# there (Makefile GOBUILD comment). It defaults GO111MODULE to off; preppy is
# a module built from vendor/.
export GO111MODULE=on
export LDFLAGS="-X github.com/bakiatmaca/preppy/preppy/internal/version.Version=%{version}"
cat > gobuild <<'EOF'
#!/bin/sh
%gobuild "$@"
EOF
chmod +x gobuild
make VERSION=%{version} GOBUILD=./gobuild

%install
make install DESTDIR=%{buildroot} VERSION=%{version} \
    PREFIX=%{_prefix} BINDIR=%{_bindir} LIBEXECDIR=%{_libexecdir} \
    DATADIR=%{_datadir} USERUNITDIR=%{_userunitdir}
make -C preppy-shell-extension-%{version} install DESTDIR=%{buildroot} \
    PREFIX=%{_prefix} DATADIR=%{_datadir}
make -C preppy-gui-%{version} install DESTDIR=%{buildroot} \
    PREFIX=%{_prefix} BINDIR=%{_bindir} DATADIR=%{_datadir}

%check
# The tests start no session bus and no applications.
go test -mod=vendor ./...
desktop-file-validate %{buildroot}%{_datadir}/applications/io.github.bakiatmaca.Preppy.Gui.desktop

%post
# Only a notice: the package does not enable the extension or change user
# settings (specs/packaging FR-404). GNOME Shell on Wayland loads a new or
# updated extension only at login; a running daemon keeps the old binary.
cat >&2 <<'EOF'
preppy: to finish the installation, as each user:
  log out and log back in (a reboot is not needed), then run
  gnome-extensions enable preppy@bakiatmaca.github.io
  or answer y when ppsave start asks.
GNOME Shell does not know the extension until the next login.
After an upgrade, log out and back in, and run: systemctl --user stop preppyd
EOF

%files
%license COPYING
%doc README.md
%{_bindir}/preppy
%{_bindir}/ppsave
%{_bindir}/pprestore
%{_libexecdir}/preppyd
%{_datadir}/dbus-1/services/io.github.bakiatmaca.Preppy.service
%{_userunitdir}/preppyd.service
%{_datadir}/gnome-shell/extensions/preppy@bakiatmaca.github.io/
%{_bindir}/preppy-gui
%{_datadir}/preppy-gui/
%{_datadir}/applications/io.github.bakiatmaca.Preppy.Gui.desktop
%{_datadir}/icons/hicolor/scalable/apps/io.github.bakiatmaca.Preppy.Gui.svg
%{_datadir}/icons/hicolor/symbolic/apps/io.github.bakiatmaca.Preppy.Gui-symbolic.svg

%changelog
* Thu Dec 31 2026 krundev <krundev@example.com> - 0.7.0-1
- Offer a chosen profile at login: the GNOME application sets the profile, a
  notification asks with Load and Cancel (specs/autostart-profile)
- No restore while a recording is open (RecordingActive)
- D-Bus interface 1.9: AutostartGet, AutostartSet

* Fri Dec 25 2026 krundev <krundev@example.com> - 0.6.0-1
- Change the launch order of a profile in the GNOME application, by drag and
  drop or with Alt+Up and Alt+Down (specs/profile-reorder)
- D-Bus interface 1.8: ProfileReorder

* Mon Dec 21 2026 krundev <krundev@example.com> - 0.5.0-1
- Edit profiles in the GNOME application: remove a window from a profile,
  add newly opened applications to it, delete a profile (specs/profile-edit)
- D-Bus interface 1.7: ProfileRemoveWindow, RecordStopAppend, ProfileDelete

* Sat Dec 19 2026 krundev <krundev@example.com> - 0.4.0-2
- Preppy has its final application icon, in color, and a new symbolic icon
- README.md describes the GNOME application and its installation from source

* Fri Dec 18 2026 krundev <krundev@example.com> - 0.4.0-1
- New GNOME application (Preppy, preppy-gui): profile list, restore plan
  with confirmation, recording mode with a notification and a Stop button
  (specs/gui)
- Discard an open recording without writing it: ppsave cancel, and
  "Discard recording" in the GUI
- D-Bus interface 1.6: ListProfiles (1.5), RecordCancel (1.6)
- Windows of the GUI are never recorded and never count as already open

* Fri Dec 18 2026 krundev <krundev@example.com> - 0.3.0-3
- Several Files windows reopen each at its own folders and tabs, in their
  own windows (extension 1.2: gtk_window_object_path; record FR-218,
  restore FR-302a)
- ppsave stop and the restore plan warn about Files windows whose folder is
  unknown

* Fri Dec 18 2026 krundev <krundev@example.com> - 0.3.0-2
- The plan and result list a toolbox window under the shortcut chosen for it

* Fri Dec 18 2026 krundev <krundev@example.com> - 0.3.0-1
- Restore applications that run in toolbox containers in their container,
  through the user's toolbox run shortcut (specs/toolbox-apps)
- Toolbox windows count as already open only when the same application
  runs in the same container
- Recording file format 4; older recordings are not read

* Thu Dec 17 2026 krundev <krundev@example.com> - 0.2.0-1
- Named profiles: ppsave stop <name>, pprestore [<name>], preppy profiles,
  ppsave forget [<name>]
- The only window of the calling terminal no longer counts as already open
- Parse quotes in Exec like GLib

* Tue Dec 15 2026 krundev <krundev@example.com> - 0.1.0-1
- First package
