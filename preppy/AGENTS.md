# preppy 
The daemon and CLI of the GNOME session restore tool (Go). 
Design: docs/design.md · Agreement with plugin: docs/protocol.md 

## Commands 
- Compilation: `go build ./...` 
- Test: `go test ./...` 
- Check: `go vet ./...` and `gofmt -l .` (output must be empty) 

## Rules 
- Ask before adding new external dependency. 
- Ask before changing contract in docs/protocol.md (affects preppy-shell-extension). 
- Do not modify docs/design.md; write me your change suggestion.
- First line of each new source file: `// SPDX-License-Identifier: GPL-2.0-or-later` 
- Go with permission: status, diff, log, show. The user assigns the commit. 

## Specs 
- specs/<specification>/requirements.md is binding. If the code and spec conflict, stop and ask. 
- Do not mark a task as completed without passing the task's verification command.

## Test VM 
- `ssh preppy-vm '<command>'` (Fedora 45, GNOME 51). no sudo and no package installation; 
Prompt before operation that will change VM state.
