// SPDX-License-Identifier: GPL-2.0-or-later

package resolve

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// entry is the [Desktop Entry] group of a .desktop file (Desktop Entry
// Specification 1.5): only the keys Layer 0 uses, unlocalized.
type entry struct {
	ID   string // desktop file id, e.g. "org.gnome.TextEditor.desktop"
	File string // absolute path
	keys map[string]string
}

func (e entry) str(k string) string { return e.keys[k] }
func (e entry) bool(k string) bool  { return e.keys[k] == "true" }
func (e entry) list(k string) []string {
	var out []string
	for _, s := range strings.Split(e.keys[k], ";") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// dataDirs returns the XDG data directories in lookup order: XDG_DATA_HOME
// (default ~/.local/share), then XDG_DATA_DIRS (default
// /usr/local/share:/usr/share), then the Flatpak export directories when the
// session did not list them (design.md D). Relative entries are dropped.
func dataDirs(getenv func(string) string) []string {
	var dirs []string
	seen := map[string]bool{}
	add := func(d string) {
		d = path.Clean(d)
		if path.IsAbs(d) && !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	home := getenv("HOME")
	if h := getenv("XDG_DATA_HOME"); path.IsAbs(h) {
		add(h)
	} else if path.IsAbs(home) {
		add(path.Join(home, ".local/share"))
	}
	sys := getenv("XDG_DATA_DIRS")
	if sys == "" {
		sys = "/usr/local/share:/usr/share"
	}
	for _, d := range strings.Split(sys, ":") {
		add(d)
	}
	if path.IsAbs(home) {
		add(path.Join(home, ".local/share/flatpak/exports/share"))
	}
	add("/var/lib/flatpak/exports/share")
	return dirs
}

// rel turns an absolute path into a path of an fs.FS rooted at "/".
func rel(p string) string {
	if r := strings.TrimPrefix(path.Clean(p), "/"); r != "" {
		return r
	}
	return "."
}

// findDesktop finds the desktop file with the given id: in the first data
// directory that has it, as applications/<id> or, for an id with dashes, in a
// subdirectory (foo-bar.desktop → applications/foo/bar.desktop). ok is false
// if no directory has it. An unreadable or malformed file is an error.
func findDesktop(root fs.FS, dirs []string, id string) (e entry, ok bool, err error) {
	for _, d := range dirs {
		apps := path.Join(d, "applications")
		for _, cand := range candidates(id) {
			p := path.Join(apps, cand)
			if !strings.HasPrefix(p, apps+"/") {
				// A ".." part of the id would leave applications/.
				continue
			}
			data, err := fs.ReadFile(root, rel(p))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return entry{}, false, fmt.Errorf("%s: %w", p, err)
			}
			keys, err := parseDesktop(string(data))
			if err != nil {
				return entry{}, false, fmt.Errorf("%s: %w", p, err)
			}
			return entry{ID: id, File: p, keys: keys}, true, nil
		}
	}
	return entry{}, false, nil
}

// validDesktopID reports whether id can be a desktop file id: it ends in
// ".desktop", has no path separator, no control character, and neither it
// nor any "-" part starts with "." (no "..", no hidden file). The id comes
// from recording.json, which is not trusted: an id such as
// "../../tmp/x.desktop" must not choose the file whose Exec is run.
func validDesktopID(id string) bool {
	if len(id) > 255 || !strings.HasSuffix(id, ".desktop") || id == ".desktop" {
		return false
	}
	for _, r := range id {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return false
		}
	}
	for _, part := range strings.Split(id, "-") {
		if strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// candidates are the relative paths an id can have under applications/:
// each "-" may be a directory separator.
func candidates(id string) []string {
	out := []string{id}
	parts := strings.Split(id, "-")
	if len(parts) == 1 || len(parts) > 8 {
		return out
	}
	// Every combination of "-" or "/" between the parts, "-" only first.
	n := len(parts) - 1
	for mask := 1; mask < 1<<n; mask++ {
		var b strings.Builder
		b.WriteString(parts[0])
		for i := 0; i < n; i++ {
			if mask&(1<<i) != 0 {
				b.WriteByte('/')
			} else {
				b.WriteByte('-')
			}
			b.WriteString(parts[i+1])
		}
		out = append(out, b.String())
	}
	return out
}

// newWindowExec is the key under which parseDesktop keeps the Exec of the
// [Desktop Action new-window] group (":" cannot be in a key name).
const newWindowExec = "new-window:Exec"

// parseDesktop reads the [Desktop Entry] group: unlocalized keys, values
// unescaped (\s \n \t \r \\), and the Exec of [Desktop Action new-window] as
// newWindowExec. Other groups, comments and localized keys (Name[tr]) are
// skipped. A file without the [Desktop Entry] group is an error.
func parseDesktop(data string) (map[string]string, error) {
	keys := map[string]string{}
	in, found, action := false, false, false
	sc := bufio.NewScanner(strings.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case strings.HasPrefix(line, "["):
			in = line == "[Desktop Entry]"
			action = line == "[Desktop Action new-window]"
			found = found || in
			continue
		case !in && !action:
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if strings.Contains(k, "[") {
			continue
		}
		if action {
			if k != "Exec" {
				continue
			}
			k = newWindowExec
		}
		if _, dup := keys[k]; !dup {
			keys[k] = unescape(strings.TrimSpace(v))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, errors.New("no [Desktop Entry] group")
	}
	return keys, nil
}

func unescape(v string) string {
	if !strings.Contains(v, `\`) {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c != '\\' || i+1 == len(v) {
			b.WriteByte(c)
			continue
		}
		i++
		switch v[i] {
		case 's':
			b.WriteByte(' ')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '\\':
			b.WriteByte('\\')
		default:
			// Not a value escape: keep it for the Exec parser (\" \$ …).
			b.WriteByte('\\')
			b.WriteByte(v[i])
		}
	}
	return b.String()
}

// shownIn applies OnlyShowIn / NotShowIn to the session's
// XDG_CURRENT_DESKTOP (colon separated, design.md D: resolve with the session
// environment).
func shownIn(e entry, current string) bool {
	desks := strings.Split(current, ":")
	has := func(list []string) bool {
		for _, a := range list {
			for _, d := range desks {
				if d != "" && strings.EqualFold(a, d) {
					return true
				}
			}
		}
		return false
	}
	if only := e.list("OnlyShowIn"); len(only) > 0 && !has(only) {
		return false
	}
	return !has(e.list("NotShowIn"))
}
