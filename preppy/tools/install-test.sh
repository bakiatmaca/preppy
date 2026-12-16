#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# install-test.sh — local packaging test (specs/packaging T-407).
#
# Installs preppy (this repository) and the shell extension (../preppy-shell-extension
# or $EXT_REPO) into temporary DESTDIRs only, never into the system, and checks:
#   AC-401   the installed tree, modes and links; nothing else is written
#   AC-401b  PREFIX / LIBEXECDIR override
#   AC-402b  D-Bus service file and user unit point to the installed preppyd;
#            systemd-analyze verify (when available)
#   AC-403   preppy --version / preppyd --version print VERSION
#   AC-405   make dist in both projects; the preppy archive carries vendor/,
#            not tools/ logs/ specs/; it builds and installs offline
# The extension file list must equal EXT_FILES in tools/nested-test.sh.
#
# Usage: tools/install-test.sh            (prints RESULT: PASS|FAIL)
set -uo pipefail

P=$(cd "$(dirname "$0")/.." && pwd)
E=${EXT_REPO:-$(cd "$P/../preppy-shell-extension" && pwd)}
VERSION=0.1.0
UUID=preppy@bakiatmaca.github.io

T=$(mktemp -d -t preppy-install-test.XXXXXX)
cleanup() { chmod -R u+w "$T" 2>/dev/null; rm -rf -- "$T"; }
trap cleanup EXIT

FAILS=0
ok()   { echo "PASS $*"; }
fail() { echo "FAIL $*"; FAILS=$((FAILS + 1)); }
check() { local name=$1; shift; if "$@"; then ok "$name"; else fail "$name"; fi; }
run() { "$@" >>"$T/make.log" 2>&1 || { echo "command failed: $*"; tail -20 "$T/make.log"; exit 1; }; }

# tree DIR — "type mode path [-> target]" for every entry, sorted.
tree() {
    (cd "$1" && find . -mindepth 1 \( -type l -printf 'l %p -> %l\n' \) -o \
        \( -type f -printf 'f %m %p\n' \) -o \( -type d -printf 'd %p\n' \)) | sort
}

expected_tree() { # PREFIX BINDIR LIBEXECDIR DATADIR USERUNITDIR
    local bindir=$2 libexecdir=$3 datadir=$4 unitdir=$5
    local ext=$datadir/gnome-shell/extensions/$UUID f d
    {
        echo "f 755 .$libexecdir/preppyd"
        echo "f 755 .$bindir/preppy"
        echo "l .$bindir/ppsave -> preppy"
        echo "l .$bindir/pprestore -> preppy"
        echo "f 644 .$datadir/dbus-1/services/io.github.bakiatmaca.Preppy.service"
        echo "f 644 .$unitdir/preppyd.service"
        for f in metadata.json extension.js callerCheck.js placement.js placeWindow.js; do
            echo "f 644 .$ext/$f"
        done
        # every parent directory
        for f in "$libexecdir/preppyd" "$bindir/preppy" \
            "$datadir/dbus-1/services/x" "$unitdir/x" "$ext/x"; do
            d=$(dirname "$f")
            while [ "$d" != / ]; do echo "d .$d"; d=$(dirname "$d"); done
        done
    } | sort -u
}

check_services() { # ROOT DATADIR USERUNITDIR LIBEXECDIR
    local svc=$1$2/dbus-1/services/io.github.bakiatmaca.Preppy.service unit=$1$3/preppyd.service
    grep -qx '\[D-BUS Service\]' "$svc" &&
        grep -qx 'Name=io.github.bakiatmaca.Preppy' "$svc" &&
        grep -qx "Exec=$4/preppyd" "$svc" &&
        grep -qx 'SystemdService=preppyd.service' "$svc" &&
        grep -qx 'Type=dbus' "$unit" &&
        grep -qx 'BusName=io.github.bakiatmaca.Preppy' "$unit" &&
        grep -qx "ExecStart=$4/preppyd" "$unit" &&
        ! grep -q '@[A-Z]*@' "$svc" "$unit"
}

echo "== AC-401: default layout"
R1=$T/root1
run make -C "$P" VERSION=$VERSION
run make -C "$P" VERSION=$VERSION install DESTDIR="$R1"
run make -C "$E" install DESTDIR="$R1"
expected_tree /usr /usr/bin /usr/libexec /usr/share /usr/lib/systemd/user >"$T/want1"
tree "$R1" >"$T/got1"
check "AC-401 file tree, permissions, links" diff -u "$T/want1" "$T/got1"

nested=$(sed -n 's/^EXT_FILES=(\(.*\))$/\1/p' "$E/tools/nested-test.sh")
mk=$(sed -n 's/^EXT_FILES := //p' "$E/Makefile")
check "AC-401 extension file list = nested-test.sh EXT_FILES" [ -n "$nested" ] && [ "$nested" = "$mk" ]
for f in $mk; do
    check "AC-401 extension $f same as in the repository" cmp -s "$E/$f" "$R1/usr/share/gnome-shell/extensions/$UUID/$f"
done

echo "== AC-402b: service files"
check "AC-402b content (Exec=/usr/libexec/preppyd)" check_services "$R1" /usr/share /usr/lib/systemd/user /usr/libexec
if command -v systemd-analyze >/dev/null; then
    # verify resolves ExecStart on the real filesystem: point it at the DESTDIR
    # copy. --user needs a runtime dir with a short path (socket paths), and
    # verify exits 0 on parse warnings: any output is a failure.
    V=$T/verify
    mkdir -p "$V"
    sed "s|^ExecStart=.*|ExecStart=$R1/usr/libexec/preppyd|" \
        "$R1/usr/lib/systemd/user/preppyd.service" >"$V/preppyd.service"
    RD=$(mktemp -d /tmp/preppy-rt.XXXXXX)
    out=$(XDG_RUNTIME_DIR=$RD systemd-analyze verify --user "$V/preppyd.service" 2>&1)
    rc=$?
    rm -rf -- "$RD"
    if [ "$rc" -eq 0 ] && [ -z "$out" ]; then
        ok "AC-402b systemd-analyze verify"
    else
        echo "$out"; fail "AC-402b systemd-analyze verify"
    fi
else
    echo "SKIP no systemd-analyze"
fi

echo "== AC-403: version"
check "AC-403 preppy --version" [ "$("$R1/usr/bin/preppy" --version)" = "preppy $VERSION" ]
check "AC-403 preppyd --version" [ "$("$R1/usr/libexec/preppyd" --version)" = "preppyd $VERSION" ]
for l in ppsave pprestore; do
    check "AC-401 $l -> resolves to preppy" [ "$(readlink -f "$R1/usr/bin/$l")" = "$R1/usr/bin/preppy" ]
done

echo "== AC-401b: PREFIX and LIBEXECDIR"
R2=$T/root2
run make -C "$P" VERSION=$VERSION install DESTDIR="$R2" PREFIX=/opt/p LIBEXECDIR=/opt/p/lx
run make -C "$E" install DESTDIR="$R2" PREFIX=/opt/p
expected_tree /opt/p /opt/p/bin /opt/p/lx /opt/p/share /opt/p/lib/systemd/user >"$T/want2"
tree "$R2" >"$T/got2"
check "AC-401b file tree" diff -u "$T/want2" "$T/got2"
check "AC-401b Exec=/opt/p/lx/preppyd" check_services "$R2" /opt/p/share /opt/p/lib/systemd/user /opt/p/lx

echo "== AC-405: make dist and offline build"
run make -C "$P" VERSION=$VERSION dist
run make -C "$E" VERSION=$VERSION dist
mv "$P/preppy-$VERSION.tar.gz" "$E/preppy-shell-extension-$VERSION.tar.gz" "$T/"
tar -tzf "$T/preppy-$VERSION.tar.gz" >"$T/plist"
tar -tzf "$T/preppy-shell-extension-$VERSION.tar.gz" >"$T/elist"
check "AC-405 P archive has a single root directory" [ -z "$(grep -v "^preppy-$VERSION/" "$T/plist")" ]
check "AC-405 P archive contains vendor/modules.txt" grep -qx "preppy-$VERSION/vendor/modules.txt" "$T/plist"
check "AC-405 P archive has no tools/ logs/ specs/ .claude/" \
    bash -c "! grep -Eq '^preppy-$VERSION/(tools|logs|specs|\\.claude)/' '$T/plist'"
for f in Makefile COPYING README.md go.mod go.sum data/preppyd.service.in \
    data/io.github.bakiatmaca.Preppy.service.in; do
    check "AC-405 P archive contains $f" grep -qx "preppy-$VERSION/$f" "$T/plist"
done
check "AC-405 P archive has no compiled binaries" \
    bash -c "! grep -Eqx 'preppy-$VERSION/(preppy|preppyd)' '$T/plist'"
check "AC-405 E archive has a single root directory" [ -z "$(grep -v "^preppy-shell-extension-$VERSION/" "$T/elist")" ]
check "AC-405 E archive has no tests/ tools/ logs/" \
    bash -c "! grep -Eq '^preppy-shell-extension-$VERSION/(tests|tools|logs|\\.claude)/' '$T/elist'"
for f in Makefile COPYING $mk; do
    check "AC-405 E archive contains $f" grep -qx "preppy-shell-extension-$VERSION/$f" "$T/elist"
done

B=$T/build
mkdir -p "$B" "$T/gomodcache" "$T/gocache"
tar -C "$B" -xzf "$T/preppy-$VERSION.tar.gz"
tar -C "$B" -xzf "$T/preppy-shell-extension-$VERSION.tar.gz"
R3=$T/root3
# Offline: no proxy, an empty module cache, no git metadata around the sources.
if env GOPROXY=off GOFLAGS=-mod=vendor GOMODCACHE="$T/gomodcache" GOCACHE="$T/gocache" \
    GOTOOLCHAIN=local GIT_CEILING_DIRECTORIES="$B" \
    make -C "$B/preppy-$VERSION" VERSION=$VERSION >>"$T/make.log" 2>&1 &&
    make -C "$B/preppy-$VERSION" VERSION=$VERSION install DESTDIR="$R3" >>"$T/make.log" 2>&1 &&
    make -C "$B/preppy-shell-extension-$VERSION" install DESTDIR="$R3" >>"$T/make.log" 2>&1; then
    ok "AC-405 offline build and install from the archives"
    tree "$R3" >"$T/got3"
    check "AC-405 tree installed from archive = tree installed from repository" diff -u "$T/got1" "$T/got3"
    check "AC-405 preppy --version built from archive" [ "$("$R3/usr/bin/preppy" --version)" = "preppy $VERSION" ]
else
    tail -20 "$T/make.log"; fail "AC-405 offline build and install from the archives"
fi
check "AC-405 GOMODCACHE stayed empty" [ -z "$(ls -A "$T/gomodcache")" ]

echo
if [ "$FAILS" -eq 0 ]; then echo "RESULT: PASS"; else echo "RESULT: FAIL ($FAILS)"; exit 1; fi
