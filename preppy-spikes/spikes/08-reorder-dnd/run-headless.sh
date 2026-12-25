#!/bin/sh
# SPDX-License-Identifier: GPL-2.0-or-later
# Runs the automatic check in a private bus and a headless mutter (on the VM).
cd "$(dirname "$0")" || exit 1
exec env -u DISPLAY GSK_RENDERER=cairo GTK_A11Y=none GDK_DEBUG=no-portals timeout 55 dbus-run-session -- \
    mutter --headless --wayland --no-x11 --wayland-display=preppy-spike-08 \
    --virtual-monitor 900x600 -- gjs -m app.js --auto
