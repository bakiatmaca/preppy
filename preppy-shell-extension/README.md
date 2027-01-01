# preppy-shell-extension

GNOME Shell extension for Preppy. It reads the current windows on request and
places windows; it does not subscribe to window events. The Preppy daemon talks
to it over D-Bus.

Targets GNOME Shell 50 and 51.

## Install

The Fedora package of preppy includes this extension. From source:

```sh
sudo make install            # /usr/share/gnome-shell/extensions/<uuid>/
gnome-extensions enable preppy@bakiatmaca.github.io
```

then log out and back in. `PREFIX`, `DATADIR` and `DESTDIR` can be set;
`make dist` makes the source archive. A copy in
`~/.local/share/gnome-shell/extensions/` takes precedence over the system copy;
remove it when you install the package.

## License

GPL-2.0-or-later. See [COPYING](COPYING).
