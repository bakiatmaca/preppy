# Preppy

GNOME session restore tool. This repository holds three projects side by side:

| Directory | What it is | Build / test |
|---|---|---|
| [preppy/](preppy/) | Daemon (`preppyd`) and CLI (`preppy`), Go | `make -C preppy check` |
| [preppy-shell-extension/](preppy-shell-extension/) | GNOME Shell extension (GJS, ESM) | `preppy-shell-extension/tools/nested-test.sh` (test VM) |
| [preppy-spikes/](preppy-spikes/) | Disposable exploratory experiments, not product code | see `preppy-spikes/AGENTS.md` |

The projects refer to each other with relative paths (`../preppy`,
`../preppy-shell-extension`), so keep the directory names as they are.

Design: [preppy/docs/design.md](preppy/docs/design.md) ·
Daemon/extension contract: [preppy/docs/protocol.md](preppy/docs/protocol.md) ·
Installation and packaging: [preppy/INSTALL.md](preppy/INSTALL.md)

License: GPL-2.0-or-later (see [COPYING](COPYING)).
