#!/usr/bin/env bash
f=$(jq -r '.tool_input.file_path // ""')
[[ "$f" == *.go ]] || exit 0
gofmt -w "$f"
cd "$CLAUDE_PROJECT_DIR" || exit 0
if ! out=$(go vet ./... 2>&1); then
  echo "go vet failed:" >&2
  echo "$out" >&2
  exit 2
fi
