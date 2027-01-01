#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# T-041 run 3, scenario for tools/nested-test.sh with EXT_SRC=tests/ext-out-of-date
# EXPECT_STATE=OUT_OF_DATE (started by tools/integration-test.sh): shell-version ["49"] on
# GNOME Shell 50 and 51; preppyd --check-extension -> ExtensionOutOfDate, "update the extension"
# (AC-109g). That its exit code differs from run 1's ExtensionMissing code is checked by
# tools/integration-test.sh from the "integration CODE" lines.
set -uo pipefail
. "$(dirname "$0")/lib.sh"

integ_common out-of-date || exit 1
integ_run_check out-of-date
res=$(integ_field result)
integ_check '[ "$res" = ExtensionOutOfDate ]' "result: $res == ExtensionOutOfDate (AC-109g)"
integ_check 'grep -q "update the extension" <<<"$CHECK_OUT"' "output contains 'update the extension'"
integ_check '[ "$CHECK_RC" -ne 0 ]' "exit code $CHECK_RC != 0"
exit "$INTEG_FAILED"
