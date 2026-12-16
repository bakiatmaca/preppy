#!/usr/bin/env bash
[ -f "$CLAUDE_PROJECT_DIR/.claude/tests-locked" ] || exit 0
f=$(jq -r '.tool_input.file_path // ""')
if [[ "$f" == *_test.go ]]; then
  echo "Blocked: test files are locked. Make the tests pass without changing them. If a test looks wrong, stop and tell me." >&2
  exit 2
fi
