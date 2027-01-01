# SPDX-License-Identifier: GPL-2.0-or-later
#
# Install and source-archive targets for the preppy GNOME Shell extension
# (preppy specs/packaging FR-401, FR-405).
#
#   make install DESTDIR=...  install the runtime files system-wide
#   make dist                 preppy-shell-extension-$(VERSION).tar.gz
#
# The package installs the extension but does not enable it (FR-404).

VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo 0.0.0-dev)

PREFIX  ?= /usr
DATADIR ?= $(PREFIX)/share
DESTDIR ?=
INSTALL ?= install

UUID := $(shell sed -n 's/^ *"uuid": *"\([^"]*\)".*/\1/p' metadata.json)
# Runtime files only; keep in step with EXT_FILES in tools/nested-test.sh.
EXT_FILES := metadata.json extension.js callerCheck.js placement.js placeWindow.js
EXTDIR := $(DATADIR)/gnome-shell/extensions/$(UUID)

DIST := preppy-shell-extension-$(VERSION)

.PHONY: all install uninstall dist

all:

install:
	@test -n "$(UUID)" || { echo "make: uuid not found in metadata.json" >&2; exit 1; }
	$(INSTALL) -d $(DESTDIR)$(EXTDIR)
	$(INSTALL) -m 0644 $(EXT_FILES) $(DESTDIR)$(EXTDIR)/

uninstall:
	rm -f $(addprefix $(DESTDIR)$(EXTDIR)/,$(EXT_FILES))
	-rmdir $(DESTDIR)$(EXTDIR)

# dist archives the tracked files as they are in the working tree; untracked
# files (local notes, dumps, a copied recording.json) are never packed
# (security audit P-05; stage a new file to include it). The development-only
# files are left out. Release archives should be made from a clean tree.
DIST_EXCLUDE := ^(tests|tools|logs|\.claude)/|^(\.gitignore|AGENTS\.md|SECURITY_[A-Za-z0-9_]+\.md)$$

dist:
	@# Stop if git cannot list the tracked files ("dubious ownership", no repository): the pipe
	@# below takes the status of tar only and would pack an empty archive.
	@git ls-files --error-unmatch Makefile >/dev/null || { echo "make dist: git cannot list the tracked files" >&2; exit 1; }
	@test -z "$$(git status --porcelain -- .)" || \
		echo "make dist: warning: working tree is not clean; the archive contains uncommitted changes" >&2
	git ls-files -z | grep -zEv '$(DIST_EXCLUDE)' | \
		tar --null -T - --transform 's|^|$(DIST)/|' -czf $(DIST).tar.gz
