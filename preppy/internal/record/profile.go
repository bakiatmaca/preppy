// SPDX-License-Identifier: GPL-2.0-or-later

package record

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// DefaultProfile is the profile used without a name; its file is
// recording.json (specs/profiles FR-601, FR-602).
const DefaultProfile = "default"

// MaxProfileName is the longest profile name in bytes (FR-601).
const MaxProfileName = 64

// profileDir holds the files of the other profiles, next to recording.json.
const profileDir = "profiles"

var profileRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidProfile reports whether name is a profile name (FR-601). The name
// becomes a file name: everything that takes one from outside checks it.
func ValidProfile(name string) bool {
	return len(name) <= MaxProfileName && profileRE.MatchString(name)
}

// latin are the letters SuggestProfile writes without their marks.
var latin = map[rune]rune{
	'ç': 'c', 'ğ': 'g', 'ı': 'i', 'ö': 'o', 'ş': 's', 'ü': 'u', 'â': 'a', 'î': 'i', 'û': 'u',
}

// SuggestProfile derives a valid name from name ("Coding Work" →
// "coding-work"); "" if there is none.
func SuggestProfile(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range name {
		r = unicode.ToLower(r)
		if l, ok := latin[r]; ok {
			r = l
		}
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return "" // leaving it out would give another word
		default:
			dash = true
		}
	}
	s := b.String()
	if len(s) > MaxProfileName {
		s = strings.TrimRight(s[:MaxProfileName], "-")
	}
	return s
}

// ProfileNameError is the detail of ProfileInvalid for a refused name.
func ProfileNameError(name string) string {
	s := fmt.Sprintf("%.80q (use lower-case letters, digits and single dashes, at most %d characters)", name, MaxProfileName)
	if p := SuggestProfile(name); p != "" {
		s += "; try " + p
	}
	return s
}

// ProfilePath is the file of a profile: Path for DefaultProfile, otherwise
// profiles/<name>.json in the same directory (FR-602). An invalid name is an
// error.
func ProfilePath(getenv func(string) string, name string) (string, error) {
	if !ValidProfile(name) {
		return "", errors.New("invalid profile name " + ProfileNameError(name))
	}
	p, err := Path(getenv)
	if err != nil || name == DefaultProfile {
		return p, err
	}
	return filepath.Join(filepath.Dir(p), profileDir, name+".json"), nil
}

// Profile is one entry of Profiles.
type Profile struct {
	Name, Path string
	// Modified is the modification time of the file.
	Modified time.Time
	// Windows is the number of recorded windows; meaningless if Err is set.
	Windows int
	// Err is why the file is not a readable recording.
	Err error
}

// Profiles lists the profiles (FR-606): DefaultProfile first, then the
// newest first. A recording at LegacyPath is the default one if there is none
// at Path. Files without a valid profile name and anything that is not a
// regular file are left out.
func Profiles(getenv func(string) string) ([]Profile, error) {
	def, err := Path(getenv)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(def), profileDir)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []Profile
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !ValidProfile(name) || name == DefaultProfile {
			continue
		}
		if p, ok := readProfile(name, filepath.Join(dir, e.Name())); ok {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b Profile) int {
		if c := b.Modified.Compare(a.Modified); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	p, ok := readProfile(DefaultProfile, def)
	if !ok {
		if legacy, err := LegacyPath(getenv); err == nil {
			p, ok = readProfile(DefaultProfile, legacy)
		}
	}
	if ok {
		out = slices.Insert(out, 0, p)
	}
	return out, nil
}

func readProfile(name, path string) (Profile, bool) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return Profile{}, false
	}
	p := Profile{Name: name, Path: path, Modified: fi.ModTime()}
	data, err := ReadFile(path)
	if err == nil {
		var l Loaded
		l, err = Load(data)
		p.Windows = len(l.Windows)
	}
	p.Err = err
	return p, true
}

// ForgetProfile removes the file of a profile (FR-607). DefaultProfile is
// Forget, which also removes the file at LegacyPath.
func ForgetProfile(getenv func(string) string, name string) (removed []string, err error) {
	if name == DefaultProfile {
		return Forget(getenv)
	}
	p, err := ProfilePath(getenv, name)
	if err != nil {
		return nil, err
	}
	switch err := os.Remove(p); {
	case err == nil:
		return []string{p}, nil
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	return nil, nil
}
