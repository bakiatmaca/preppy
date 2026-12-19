# Preppy

GNOME session restore tool. This repository holds four projects side by side:

| Directory | What it is | Build / test |
|---|---|---|
| [preppy/](preppy/) | Daemon (`preppyd`) and CLI (`preppy`), Go | `make -C preppy check` |
| [preppy-shell-extension/](preppy-shell-extension/) | GNOME Shell extension (GJS, ESM) | `preppy-shell-extension/tools/nested-test.sh` (test VM) |
| [preppy-gui/](preppy-gui/) | Graphical application (`preppy-gui`), GTK 4/libadwaita (GJS, ESM) | `preppy-gui/tools/unit-test.sh` (test VM) |
| [preppy-spikes/](preppy-spikes/) | Disposable exploratory experiments, not product code | see `preppy-spikes/AGENTS.md` |

The projects refer to each other with relative paths (`../preppy`,
`../preppy-shell-extension`, `../preppy-gui`), so keep the directory names as
they are.

## Graphical application

Preppy (`preppy-gui`) saves and restores window layouts without a terminal.
Like the CLI, it is a client of `preppyd` over D-Bus, and both use the same
profiles.

- **Restore:** select a profile, review its restore plan and press "Restore".
  Nothing is launched before that.
- **Save:** press "Save", open and arrange your applications, then press
  "Stop" in the notification. Save the recording into a new or an existing
  profile, or discard it.

The work runs in the background. A notification shows the result and the
application quits. If the GNOME Shell extension is disabled, Preppy asks
before enabling it. Profiles can only be removed with the CLI
(`ppsave forget <profile>`).

The Fedora package includes the application. After installing, start "Preppy"
from the applications overview or run `preppy-gui`.

## Documentation

Design: [preppy/docs/design.md](preppy/docs/design.md) ·
Daemon/extension contract: [preppy/docs/protocol.md](preppy/docs/protocol.md) ·
CLI usage: [preppy/README.md](preppy/README.md) ·
GUI requirements: [preppy/specs/gui/requirements.md](preppy/specs/gui/requirements.md) ·
Installation and packaging: [preppy/INSTALL.md](preppy/INSTALL.md)

License: GPL-2.0-or-later (see [COPYING](COPYING)).
