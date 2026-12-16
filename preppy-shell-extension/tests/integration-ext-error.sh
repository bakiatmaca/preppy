#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# T-041 run 2, scenario for tools/nested-test.sh with EXT_SRC=tests/ext-error
# EXPECT_STATE=ERROR (started by tools/integration-test.sh): the variant's enable() throws
# PREPPY-TEST-ERROR; preppyd --check-extension -> ExtensionError with that text (AC-109f).
set -uo pipefail
. "$(dirname "$0")/lib.sh"

integ_common ext-error || exit 1
integ_run_check ext-error
res=$(integ_field result)
integ_check '[ "$res" = ExtensionError ]' "result: $res == ExtensionError (AC-109f)"
integ_check 'grep -q PREPPY-TEST-ERROR <<<"$CHECK_OUT"' "output contains PREPPY-TEST-ERROR"
integ_check '[ "$CHECK_RC" -ne 0 ]' "exit code $CHECK_RC != 0"
exit "$INTEG_FAILED"
