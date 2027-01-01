# SPDX-License-Identifier: GPL-2.0-or-later
#
# Install target for the preppy GUI (specs/gui FR-815).
#
#   make install DESTDIR=...  install the runtime files system-wide
#   make check-desktop        desktop-file-validate on the .desktop file
#   make dist                 preppy-gui-$(VERSION).tar.gz (specs/packaging FR-405)

VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo 0.0.0-dev)

PREFIX  ?= /usr
BINDIR  ?= $(PREFIX)/bin
DATADIR ?= $(PREFIX)/share
DESTDIR ?=
INSTALL ?= install

APP_ID    := io.github.bakiatmaca.Preppy.Gui
PKGDATADIR := $(DATADIR)/preppy-gui
# Runtime modules; keep in step with src/.
SRC_FILES := src/main.js src/mainWindow.js src/stopWindow.js src/addWindow.js src/ui.js \
             src/daemonClient.js src/extensionState.js src/text.js src/messages.js \
             src/order.js src/reorder.js src/autostart.js

.PHONY: all install uninstall check-desktop dist

all:

install:
	$(INSTALL) -d $(DESTDIR)$(PKGDATADIR)/src $(DESTDIR)$(BINDIR) \
		$(DESTDIR)$(DATADIR)/applications \
		$(DESTDIR)$(DATADIR)/icons/hicolor/scalable/apps \
		$(DESTDIR)$(DATADIR)/icons/hicolor/symbolic/apps
	$(INSTALL) -m 0644 $(SRC_FILES) $(DESTDIR)$(PKGDATADIR)/src/
	sed 's|@PKGDATADIR@|$(PKGDATADIR)|g' bin/preppy-gui.in > $(DESTDIR)$(BINDIR)/preppy-gui
	chmod 0755 $(DESTDIR)$(BINDIR)/preppy-gui
	$(INSTALL) -m 0644 data/$(APP_ID).desktop $(DESTDIR)$(DATADIR)/applications/
	$(INSTALL) -m 0644 data/icons/$(APP_ID).svg $(DESTDIR)$(DATADIR)/icons/hicolor/scalable/apps/
	$(INSTALL) -m 0644 data/icons/$(APP_ID)-symbolic.svg $(DESTDIR)$(DATADIR)/icons/hicolor/symbolic/apps/

uninstall:
	rm -f $(addprefix $(DESTDIR)$(PKGDATADIR)/,$(SRC_FILES)) $(DESTDIR)$(BINDIR)/preppy-gui \
		$(DESTDIR)$(DATADIR)/applications/$(APP_ID).desktop \
		$(DESTDIR)$(DATADIR)/icons/hicolor/scalable/apps/$(APP_ID).svg \
		$(DESTDIR)$(DATADIR)/icons/hicolor/symbolic/apps/$(APP_ID)-symbolic.svg
	-rmdir $(DESTDIR)$(PKGDATADIR)/src $(DESTDIR)$(PKGDATADIR)

check-desktop:
	desktop-file-validate data/$(APP_ID).desktop

# dist archives the tracked files as they are in the working tree; untracked
# files are never packed (security audit P-05; stage a new file to include
# it). The development-only files are left out. Release archives should be
# made from a clean tree.
DIST := preppy-gui-$(VERSION)
DIST_EXCLUDE := ^(tests|tools|logs|\.claude)/|^(\.gitignore|AGENTS\.md|SECURITY_[A-Za-z0-9_]+\.md)$$

dist:
	@# Stop if git cannot list the tracked files ("dubious ownership", no repository): the pipe
	@# below takes the status of tar only and would pack an empty archive.
	@git ls-files --error-unmatch Makefile >/dev/null || { echo "make dist: git cannot list the tracked files" >&2; exit 1; }
	@test -z "$$(git status --porcelain -- .)" || \
		echo "make dist: warning: working tree is not clean; the archive contains uncommitted changes" >&2
	git ls-files -z | grep -zEv '$(DIST_EXCLUDE)' | \
		tar --null -T - --transform 's|^|$(DIST)/|' -czf $(DIST).tar.gz
