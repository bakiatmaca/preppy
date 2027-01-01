# preppy (monorepo)
Four projects in one repository; each has its own AGENTS.md with its commands and rules:
- `preppy/AGENTS.md` — daemon and CLI (Go)
- `preppy-shell-extension/AGENTS.md` — GNOME Shell extension (GJS)
- `preppy-gui/AGENTS.md` — GTK4/libadwaita application (GJS)
- `preppy-spikes/AGENTS.md` — exploratory experiments

## Rules
- Work inside one project directory and follow that project's AGENTS.md.
- Do not rename the project directories: scripts and docs use `../<project>` paths.
- CI: `.github/workflows/ci.yml`, owned by `preppy/` (spec: `preppy/specs/ci-js-tests`). Job `check` runs
  the Go checks in `preppy/`; jobs `extension` and `gui` run each project's `tools/unit-test.sh --local`
  and static checks in Fedora 45 and Fedora 44 containers (a matrix; images pinned by digest, updated by hand).
- Permitted git commands: `status`, `diff`, `log`, `show`. Commits are made by the user.
- Claude Code: the root `.claude/settings.json` holds only the git rules. The Go hooks
  (gofmt/go vet, test lock) live in `preppy/.claude/`; start Claude in `preppy/` for Go work.
