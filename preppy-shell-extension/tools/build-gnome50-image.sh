#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Build the GNOME 50 test image on the test VM (preppy specs/gnome50-support FR-1305, D-1):
# a Fedora 44 base pinned by digest plus a fixed package list, committed as
# localhost/preppy-gnome50:44. tools/nested-test.sh and tools/integration-test.sh run against it
# with NESTED_IMAGE=localhost/preppy-gnome50:44 (FR-1306).
#
# Usage (on the development machine, not on the VM): tools/build-gnome50-image.sh
# Env:   PREPPY_VM   ssh host (default: preppy-vm)
# Exit:  0 if the image was built and runs GNOME Shell 50, 1 otherwise.
#
# Changes VM state: pulls the base image, replaces the tag (the previous image is removed when
# no container uses it). Packages are installed only inside the build container, never on the
# VM itself. Running it again rebuilds the image from the same base and package list.
#
# gnome-shell requires gnome-control-center, whose search provider gnome-shell 50 looks up on
# its own connection while tests/no-outgoing.sh is monitoring; that scenario does not count
# the lookup (specs/gnome50-support FR-1307, user decision of 2027-01-01).
set -uo pipefail

HOST=${PREPPY_VM:-preppy-vm}
# registry.fedoraproject.org/fedora:44 (multi-arch index, checked 2027-01-01; update by hand)
BASE=registry.fedoraproject.org/fedora:44@sha256:0bcd9520960a6117fc458a2669c4ce40df328334edb48fa8d1b3e98510b2a24c
IMAGE=localhost/preppy-gnome50:44
PACKAGES=(gnome-shell gjs dbus-daemon glib2 procps-ng fuse3 make tar gzip)

echo "== build $IMAGE on $HOST from $BASE"
ssh "$HOST" "bash -s -- $(printf '%q ' "$BASE" "$IMAGE" "${PACKAGES[@]}")" <<'REMOTE'
set -uo pipefail
BASE=$1 IMAGE=$2
shift 2
BUILD=preppy-gnome50-build
fail() { echo "FAIL: $*"; podman rm -f "$BUILD" >/dev/null 2>&1; exit 1; }

podman rm -f "$BUILD" >/dev/null 2>&1   # a leftover of an interrupted run
podman pull -q "$BASE" >/dev/null || fail "podman pull $BASE"
OLD=$(podman image inspect --format '{{.Id}}' "$IMAGE" 2>/dev/null)
podman run -d --name "$BUILD" "$BASE" sleep infinity >/dev/null || fail "start build container"
podman exec "$BUILD" dnf -y -q install --setopt=install_weak_deps=False "$@" ||
    fail "dnf install $*"
podman exec "$BUILD" dnf -q clean all
podman stop -t 0 "$BUILD" >/dev/null
podman commit -q "$BUILD" "$IMAGE" >/dev/null || fail "podman commit $IMAGE"
podman rm "$BUILD" >/dev/null
NEW=$(podman image inspect --format '{{.Id}}' "$IMAGE")
if [ -n "$OLD" ] && [ "$OLD" != "$NEW" ]; then
    podman rmi "$OLD" >/dev/null 2>&1 || echo "note: previous image $OLD is still in use, kept"
fi

version=$(podman run --rm "$IMAGE" gnome-shell --version) || fail "gnome-shell --version"
echo "$IMAGE: $version"
echo "packages: $(podman run --rm "$IMAGE" rpm -q mutter gjs gtk4 libadwaita gnome-control-center | tr '\n' ' ')"
[[ $version =~ ^"GNOME Shell 50." ]] || fail "expected GNOME Shell 50.x, got: $version"
echo "RESULT: PASS"
REMOTE
