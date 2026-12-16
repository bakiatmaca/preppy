#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Scenario for tools/nested-test.sh (T-030): the nested shell answers on the nested bus.
# Usage: SCENARIO=tests/smoke.sh tools/nested-test.sh
set -euo pipefail

out=$(timeout 10 gdbus introspect --session --dest org.gnome.Shell --object-path /org/gnome/Shell)
grep -q 'interface org.gnome.Shell {' <<<"$out" || {
    echo "smoke: org.gnome.Shell interface missing in introspection"; exit 1; }
echo "smoke: introspect /org/gnome/Shell OK"
