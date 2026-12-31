// SPDX-License-Identifier: GPL-2.0-or-later

// Package autostart keeps the autostart setting of specs/autostart-profile:
// the profile offered at session start. The setting is a file in
// $XDG_CONFIG_HOME/preppy (FR-1101); while it exists, an XDG autostart entry
// in $XDG_CONFIG_HOME/autostart starts the GUI in autostart mode (FR-1103).
// Off means that neither file exists. The daemon and the CLI use the same
// functions; getenv is os.Getenv outside tests.
package autostart

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/bakiatmaca/preppy/preppy/internal/record"
)

const (
	// FileName is the setting file in $XDG_CONFIG_HOME/preppy.
	FileName = "autostart.json"
	// EntryName is the autostart entry in $XDG_CONFIG_HOME/autostart. It is
	// the only file of that directory this package writes or removes.
	EntryName = "io.github.bakiatmaca.Preppy.Autostart.desktop"
	// GUIBinary is the program the entry starts (TryExec).
	GUIBinary = "preppy-gui"
	// formatVersion is the "version" of the setting file.
	formatVersion = 1
	// maxFileSize: a valid setting is well under 200 bytes.
	maxFileSize = 4 << 10
	// entryTempPattern does not end in .desktop, so that gnome-session never
	// reads a half-written entry (design D-2).
	entryTempPattern = ".preppy-autostart-*.tmp"
)

// Entry is the content of the autostart entry (design D-2). It names no
// profile: the GUI reads the setting.
const Entry = `[Desktop Entry]
Type=Application
Name=Preppy autostart
Comment=Offers to restore a Preppy profile
Exec=preppy-gui --autostart
TryExec=preppy-gui
NoDisplay=true
X-GNOME-Autostart-enabled=true
`

// file is the on-disk form of the setting.
type file struct {
	Version int    `json:"version"`
	Profile string `json:"profile"`
}

// configHome is $XDG_CONFIG_HOME, or $HOME/.config when it is unset, empty or
// relative (XDG Base Directory spec).
func configHome(getenv func(string) string) (string, error) {
	base := getenv("XDG_CONFIG_HOME")
	if filepath.IsAbs(base) {
		return base, nil
	}
	home := getenv("HOME")
	if !filepath.IsAbs(home) {
		return "", errors.New("neither XDG_CONFIG_HOME nor HOME is an absolute path")
	}
	return filepath.Join(home, ".config"), nil
}

// Paths returns the setting file and the autostart entry.
func Paths(getenv func(string) string) (setting, entry string, err error) {
	base, err := configHome(getenv)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(base, "preppy", FileName), filepath.Join(base, "autostart", EntryName), nil
}

// Load returns the profile of the setting; "" means off. A missing file is
// off without a warning. A file that cannot be read as a setting is off too;
// warn says why, and the file is left as it is (FR-1101). err is set only
// when the path cannot be found.
func Load(getenv func(string) string) (profile, warn string, err error) {
	p, _, err := Paths(getenv)
	if err != nil {
		return "", "", err
	}
	data, err := record.ReadFile(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", "", nil
	case err != nil:
		return "", unreadable(p, err.Error()), nil
	case len(data) > maxFileSize:
		return "", unreadable(p, fmt.Sprintf("larger than %d bytes", maxFileSize)), nil
	}
	var f file
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return "", unreadable(p, err.Error()), nil
	}
	if f.Version != formatVersion {
		return "", unreadable(p, fmt.Sprintf("unknown version %d", f.Version)), nil
	}
	if !record.ValidProfile(f.Profile) {
		return "", unreadable(p, "invalid profile name "+record.ProfileNameError(f.Profile)), nil
	}
	return f.Profile, "", nil
}

func unreadable(path, why string) string {
	return fmt.Sprintf("Autostart is off: could not read %s: %s", path, why)
}

// Set turns autostart on for profile, or off for "" (Clear). The setting is
// written first, then the entry: a failure in between leaves a setting
// without an entry (no offer at login), never an entry without a setting.
// It does not check that the profile exists (Exists); the daemon does.
func Set(getenv func(string) string, profile string) error {
	if profile == "" {
		return Clear(getenv)
	}
	if !record.ValidProfile(profile) {
		return errors.New("invalid profile name " + record.ProfileNameError(profile))
	}
	setting, entry, err := Paths(getenv)
	if err != nil {
		return err
	}
	data, err := json.Marshal(file{Version: formatVersion, Profile: profile})
	if err != nil {
		return err
	}
	if err := record.Write(setting, append(data, '\n')); err != nil {
		return err
	}
	return record.WriteShared(entry, []byte(Entry), entryTempPattern)
}

// Clear turns autostart off: the entry is removed first, then the setting.
// Files that do not exist are not an error.
func Clear(getenv func(string) string) error {
	setting, entry, err := Paths(getenv)
	if err != nil {
		return err
	}
	for _, p := range []string{entry, setting} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// ClearFor turns autostart off if its profile is profile (FR-1104: the
// profile was removed). An unreadable setting is not changed (FR-1101).
func ClearFor(getenv func(string) string, profile string) (cleared bool, err error) {
	current, _, err := Load(getenv)
	if err != nil || current == "" || current != profile {
		return false, err
	}
	return true, Clear(getenv)
}

// Exists reports whether profile has a file (record.ProfilePath; for
// "default" also the old place, record.LegacyPath). Only a file that is known
// to be missing counts as missing: a file that cannot be checked, or that is
// not a recording, exists (FR-1105 keeps the setting for it).
func Exists(getenv func(string) string, profile string) (bool, error) {
	p, err := record.ProfilePath(getenv, profile)
	if err != nil {
		return false, err
	}
	paths := []string{p}
	if profile == record.DefaultProfile {
		legacy, err := record.LegacyPath(getenv)
		if err != nil {
			return false, err
		}
		paths = append(paths, legacy)
	}
	for _, p := range paths {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			return true, nil
		}
	}
	return false, nil
}

// CheckProfile turns autostart off if the file of its profile does not
// exist, and returns that profile (FR-1105, protocol §3.5 "cleared").
func CheckProfile(getenv func(string) string) (cleared string, err error) {
	current, _, err := Load(getenv)
	if err != nil || current == "" {
		return "", err
	}
	ok, err := Exists(getenv, current)
	if err != nil || ok {
		return "", err
	}
	return current, Clear(getenv)
}

// CheckGUI turns autostart off if it is on and lookPath cannot find the GUI
// (FR-1112: the GUI was removed). lookPath is exec.LookPath in the daemon.
func CheckGUI(getenv func(string) string, lookPath func(string) (string, error)) (cleared bool, err error) {
	current, _, err := Load(getenv)
	if err != nil || current == "" {
		return false, err
	}
	if _, err := lookPath(GUIBinary); err == nil {
		return false, nil
	}
	return true, Clear(getenv)
}
