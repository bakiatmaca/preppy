# SPDX-License-Identifier: GPL-2.0-or-later
#
# preppy: GNOME session restore (daemon, CLI and GNOME Shell extension).
# specs/packaging FR-406. Sources: "make dist" in both projects
# (preppy/ and preppy-shell-extension/ of the same repository).

Name:           preppy
Version:        0.3.0
Release:        3%{?dist}
Summary:        Record and restore the applications of a GNOME session

License:        GPL-2.0-or-later
URL:            https://github.com/bakiatmaca/preppy
Source0:        preppy-%{version}.tar.gz
Source1:        preppy-shell-extension-%{version}.tar.gz

ExclusiveArch:  %{golang_arches}

BuildRequires:  golang
# %%gobuild links with -linkmode=external
BuildRequires:  gcc
BuildRequires:  go-rpm-macros
BuildRequires:  systemd-rpm-macros
BuildRequires:  make

Requires:       gnome-shell >= 51

%description
preppy records the applications you open by hand and reopens them after a
cold boot in the same order, on the same monitor and workspace, at the same
position and size. It consists of a daemon (preppyd, started on demand by
D-Bus activation), a command-line client (preppy, ppsave, pprestore) and a
GNOME Shell extension that reads and places windows.

The extension is installed but not enabled. Once per user, log out and
back in, then run:
  gnome-extensions enable preppy@bakiatmaca.github.io

%prep
%setup -q -a 1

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

%check
# The tests start no session bus and no applications.
go test -mod=vendor ./...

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

%changelog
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
