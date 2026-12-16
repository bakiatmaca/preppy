// SPDX-License-Identifier: GPL-2.0-or-later

// Package extdirs finds a user copy of the GNOME Shell extension that hides
// the system copy (specs/packaging FR-408, K-P1).
//
// GNOME Shell 51 scans the user data directory before the system data
// directories and loads only the first copy of a UUID (js/misc/fileUtils.js
// collectFromDatadirs, js/ui/extensionSystem.js "already installed"): when
// both copies exist, the user copy is the one that runs.
package extdirs

import (
	"io/fs"
	"path"
	"strings"
)

// Shadow is a user copy that hides a system copy. Both are absolute paths
// of extension directories.
type Shadow struct {
	User   string
	System string
}

// Find returns the shadowing user copy of the extension uuid, if any. fsys
// is the filesystem rooted at "/"; getenv reads HOME, XDG_DATA_HOME and
// XDG_DATA_DIRS. A directory counts as a copy when it holds metadata.json,
// as GNOME Shell requires. The user directory is $XDG_DATA_HOME, or
// ~/.local/share when that is unset or relative; the system directories are
// $XDG_DATA_DIRS, or /usr/local/share:/usr/share when that is unset or empty
// (the GLib defaults). Relative entries are dropped.
func Find(fsys fs.FS, getenv func(string) string, uuid string) (Shadow, bool) {
	userData := getenv("XDG_DATA_HOME")
	if !path.IsAbs(userData) {
		home := getenv("HOME")
		if !path.IsAbs(home) {
			return Shadow{}, false
		}
		userData = path.Join(home, ".local/share")
	}
	user := extDir(userData, uuid)
	if !isCopy(fsys, user) {
		return Shadow{}, false
	}
	for _, d := range systemDirs(getenv) {
		system := extDir(d, uuid)
		if system != user && isCopy(fsys, system) {
			return Shadow{User: user, System: system}, true
		}
	}
	return Shadow{}, false
}

// System returns the first system copy of the extension uuid (FR-409: the
// extension is on disk even if GNOME Shell has not loaded it yet). The
// system directories are those of Find.
func System(fsys fs.FS, getenv func(string) string, uuid string) (string, bool) {
	for _, d := range systemDirs(getenv) {
		if dir := extDir(d, uuid); isCopy(fsys, dir) {
			return dir, true
		}
	}
	return "", false
}

// systemDirs is $XDG_DATA_DIRS, or /usr/local/share:/usr/share when that is
// unset or empty, without relative entries.
func systemDirs(getenv func(string) string) []string {
	sys := getenv("XDG_DATA_DIRS")
	if sys == "" {
		sys = "/usr/local/share:/usr/share"
	}
	var dirs []string
	for _, d := range strings.Split(sys, ":") {
		if path.IsAbs(d) {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

func extDir(dataDir, uuid string) string {
	return path.Join(dataDir, "gnome-shell/extensions", uuid)
}

func isCopy(fsys fs.FS, dir string) bool {
	st, err := fs.Stat(fsys, strings.TrimPrefix(path.Join(dir, "metadata.json"), "/"))
	return err == nil && st.Mode().IsRegular()
}
