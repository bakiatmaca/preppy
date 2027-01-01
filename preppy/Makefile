# SPDX-License-Identifier: GPL-2.0-or-later
#
# Build, install and source-archive targets for preppy (specs/packaging).
#
#   make                      build preppy and preppyd
#   make check                build, vet, gofmt and tests
#   make install DESTDIR=...  install (FR-401, FR-402)
#   make dist                 preppy-$(VERSION).tar.gz with vendor/ (FR-405)

VERSION ?= $(shell git describe --tags --always 2>/dev/null || echo 0.0.0-dev)
GO      ?= go

VERSION_LDFLAGS := -X github.com/bakiatmaca/preppy/preppy/internal/version.Version=$(VERSION)

# GOBUILD carries the version. A distribution build command may replace it
# (FR-406: GOBUILD='%{gobuild}'); that command brings its own -ldflags and
# takes the version through its own mechanism (the RPM spec exports LDFLAGS,
# which %gobuild includes). A second -ldflags in the build rule would replace
# the distribution's flags, so the rule adds none.
GOBUILD ?= $(GO) build -trimpath -ldflags '$(VERSION_LDFLAGS)'

PREFIX      ?= /usr
BINDIR      ?= $(PREFIX)/bin
LIBEXECDIR  ?= $(PREFIX)/libexec
DATADIR     ?= $(PREFIX)/share
USERUNITDIR ?= $(PREFIX)/lib/systemd/user
DESTDIR     ?=

INSTALL ?= install

# The source archive carries vendor/; build from it without the network.
ifneq ($(wildcard vendor/modules.txt),)
MODFLAG := -mod=vendor
endif

DBUS_SERVICE := io.github.bakiatmaca.Preppy.service
UNIT         := preppyd.service
SUBST         = sed -e 's|@LIBEXECDIR@|$(LIBEXECDIR)|g'

DIST    := preppy-$(VERSION)
DISTTMP := .dist

.PHONY: all build check vulncheck install uninstall dist clean

all: build

build:
	$(GOBUILD) $(MODFLAG) -o preppy ./cmd/preppy
	$(GOBUILD) $(MODFLAG) -o preppyd ./cmd/preppyd

# install uses the binaries of the last build and builds only missing ones,
# so that "sudo make install" or rpm's %install does not rebuild them with
# other flags.
preppy preppyd:
	$(GOBUILD) $(MODFLAG) -o $@ ./cmd/$@

check:
	$(GO) build $(MODFLAG) ./...
	$(GO) vet $(MODFLAG) ./...
	test -z "$$(gofmt -l cmd internal)"
	$(GO) test $(MODFLAG) ./...

install: preppy preppyd
	$(INSTALL) -d $(DESTDIR)$(BINDIR) $(DESTDIR)$(LIBEXECDIR) \
		$(DESTDIR)$(DATADIR)/dbus-1/services $(DESTDIR)$(USERUNITDIR)
	$(INSTALL) -m 0755 preppyd $(DESTDIR)$(LIBEXECDIR)/preppyd
	$(INSTALL) -m 0755 preppy $(DESTDIR)$(BINDIR)/preppy
	ln -sf preppy $(DESTDIR)$(BINDIR)/ppsave
	ln -sf preppy $(DESTDIR)$(BINDIR)/pprestore
	$(SUBST) data/$(DBUS_SERVICE).in > $(DESTDIR)$(DATADIR)/dbus-1/services/$(DBUS_SERVICE)
	$(SUBST) data/$(UNIT).in > $(DESTDIR)$(USERUNITDIR)/$(UNIT)
	chmod 0644 $(DESTDIR)$(DATADIR)/dbus-1/services/$(DBUS_SERVICE) \
		$(DESTDIR)$(USERUNITDIR)/$(UNIT)

uninstall:
	rm -f $(DESTDIR)$(LIBEXECDIR)/preppyd
	rm -f $(DESTDIR)$(BINDIR)/preppy $(DESTDIR)$(BINDIR)/ppsave $(DESTDIR)$(BINDIR)/pprestore
	rm -f $(DESTDIR)$(DATADIR)/dbus-1/services/$(DBUS_SERVICE)
	rm -f $(DESTDIR)$(USERUNITDIR)/$(UNIT)

# dist archives the tracked files as they are in the working tree; untracked
# files (local notes, dumps, a copied recording.json) are never packed
# (security audit P-05; stage a new file to include it). It adds vendor/ and
# drops the development-only directories (FR-405). Release archives should be
# made from a clean tree.
DIST_EXCLUDE := ^(tools|logs|specs|\.claude)/|^(\.gitignore|AGENTS\.md|SECURITY_[A-Za-z0-9_]+\.md)$$

dist:
	@# Stop if git cannot list the tracked files ("dubious ownership", no repository): the pipe
	@# below takes the status of tar only and would pack an empty archive.
	@git ls-files --error-unmatch Makefile >/dev/null || { echo "make dist: git cannot list the tracked files" >&2; exit 1; }
	@test -z "$$(git status --porcelain -- .)" || \
		echo "make dist: warning: working tree is not clean; the archive contains uncommitted changes" >&2
	rm -rf ./$(DISTTMP)
	mkdir -p ./$(DISTTMP)/$(DIST)
	git ls-files -z | grep -zEv '$(DIST_EXCLUDE)' | \
		xargs -0 tar -cf - | tar -C ./$(DISTTMP)/$(DIST) -xf -
	cd ./$(DISTTMP)/$(DIST) && $(GO) mod vendor
	tar -C ./$(DISTTMP) -czf $(DIST).tar.gz $(DIST)
	rm -rf ./$(DISTTMP)

# vulncheck looks for known vulnerabilities in the code and its modules (security audit
# I-01). CI runs it too (.github/workflows/ci.yml). govulncheck is not a build
# dependency; install it once with
# `go install golang.org/x/vuln/cmd/govulncheck@latest`.
vulncheck:
	@command -v govulncheck >/dev/null || { echo "govulncheck not installed: go install golang.org/x/vuln/cmd/govulncheck@latest" >&2; exit 1; }
	govulncheck ./...

clean:
	rm -f preppy preppyd preppy-*.tar.gz
	rm -rf ./$(DISTTMP)
